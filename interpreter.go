package jmespath

import (
	"context"
	"sync"
)

type lexicalScope struct {
	names  map[string]any
	parent *lexicalScope
}

type evaluator struct {
	budget    *budget
	functions map[string]CustomFunc
	scope     *lexicalScope
}

type boundEval struct {
	mu     sync.Mutex
	active bool
	ev     evaluator
}

// ExpRef is a compiled expression reference such as &name, with captured
// lexical variables. PHP equivalent: the callable produced by
// JmesPath\TreeInterpreter for an expref node.
//
// An ExpRef returned by Search is immutable and safe to reuse across
// evaluations or goroutines. When passed into another evaluation (or into a
// CustomFunc), it runs under the active evaluation's context and limits while
// preserving its captured lexical scope.
type ExpRef struct {
	node      ASTNode
	scope     *lexicalScope
	limits    Limits
	functions map[string]CustomFunc
	bound     *boundEval
}

// Evaluate applies the reference to data using its captured variables. When
// invoked synchronously inside a CustomFunc, it shares the active evaluation's
// context and remaining budget; otherwise it uses a fresh budget with its
// configured limits.
func (r *ExpRef) Evaluate(data any) (any, error) {
	return r.EvaluateContext(context.Background(), data)
}

// EvaluateContext applies the reference to data with cancellation from ctx.
// When invoked synchronously inside a CustomFunc, it shares the active
// evaluation's context and remaining budget while also honoring ctx
// cancellation during traversal.
func (r *ExpRef) EvaluateContext(ctx context.Context, data any) (any, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if r == nil || r.node.Type == "" {
		return nil, fail(ErrInvalidValue, "uninitialized expression reference")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if g := r.bound; g != nil {
		g.mu.Lock()
		if g.active {
			prevCallCtx := g.ev.budget.callCtx
			g.ev.budget.callCtx = ctx
			value, err := g.ev.evalRef(r, data)
			g.ev.budget.callCtx = prevCallCtx
			g.mu.Unlock()
			if err == nil {
				err = ctx.Err()
			}
			return value, err
		}
		g.mu.Unlock()
	}
	ev := evaluator{
		budget:    newBudget(ctx, r.limits),
		functions: r.functions,
		scope:     r.scope,
	}
	value, err := ev.visit(r.node, data)
	if err != nil {
		return nil, err
	}
	if err := validateOutput(value, ev.budget); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return value, nil
}

func (e evaluator) evalRef(ref *ExpRef, data any) (any, error) {
	if ref == nil || ref.node.Type == "" {
		return nil, fail(ErrInvalidValue, "uninitialized expression reference")
	}
	if err := e.budget.ctx.Err(); err != nil {
		return nil, err
	}
	if e.budget.callCtx != nil {
		if err := e.budget.callCtx.Err(); err != nil {
			return nil, err
		}
	}
	child := evaluator{
		budget:    e.budget,
		functions: e.functions,
		scope:     ref.scope,
	}
	return child.visit(ref.node, data)
}

func evaluate(ctx context.Context, e *Expression, data any, c configuration) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	ev := evaluator{
		budget:    newBudget(ctx, c.limits),
		functions: c.functions,
		scope:     &lexicalScope{names: c.scope},
	}
	value, err := ev.visit(e.root, data)
	if err != nil {
		return nil, err
	}
	if err := validateOutput(value, ev.budget); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return value, nil
}

func (e evaluator) visit(node ASTNode, data any) (any, error) {
	b := e.budget
	b.activeDepth++
	defer func() { b.activeDepth-- }()
	if err := b.depth(b.activeDepth); err != nil {
		return nil, err
	}
	if err := b.work(1); err != nil {
		return nil, err
	}

	switch node.Type {
	case nodeField:
		if obj, ok := objectValue(data); ok {
			key := node.Value.(string)
			if err := b.scan(len(key)); err != nil {
				return nil, err
			}
			v, _ := obj.get(key)
			return v, nil
		}
		return nil, nil
	case NodeType(TokenCurrent):
		return data, nil
	case NodeType(TokenLiteral):
		return e.copyLiteral(node.Value, 1)
	case NodeType(TokenVariable):
		name := node.Value.(string)
		for scope := e.scope; scope != nil; scope = scope.parent {
			if err := b.scan(len(name)); err != nil {
				return nil, err
			}
			if v, ok := scope.names[name]; ok {
				return v, nil
			}
		}
		return nil, fail(ErrUndefinedVariable, "variable is outside the current scope")
	case NodeType(TokenExpRef):
		return &ExpRef{
			node:      node.Children[0],
			scope:     e.scope,
			limits:    e.budget.limits,
			functions: e.functions,
		}, nil
	case nodeSubexpr, NodeType(TokenPipe), NodeType(TokenOr), NodeType(TokenAnd), nodeCondition:
		left, err := e.visit(node.Children[0], data)
		if err != nil {
			return nil, err
		}
		switch node.Type {
		case NodeType(TokenOr):
			if IsTruthy(left) {
				return left, nil
			}
		case NodeType(TokenAnd):
			if !IsTruthy(left) {
				return left, nil
			}
		case nodeCondition:
			if !IsTruthy(left) {
				return nil, nil
			}
		default:
			data = left
		}
		return e.visit(node.Children[1], data)
	case NodeType(TokenNot):
		v, err := e.visit(node.Children[0], data)
		return !IsTruthy(v), err
	case NodeType(TokenComparator):
		return e.compare(node, data)
	case nodeIndex:
		if a, ok := arrayValue(data); ok {
			idx := node.Value.(int64)
			if idx < 0 {
				idx += int64(a.len())
			}
			if idx >= 0 && idx < int64(a.len()) {
				return a.at(int(idx)), nil
			}
		}
		return nil, nil
	case nodeSlice:
		bounds := node.Value.(sliceBounds)
		if bounds.present[2] && bounds.values[2] == 0 {
			if _, ok := stringValue(data); ok {
				return nil, fail(ErrInvalidValue, "slice step cannot be zero")
			}
		}
		if _, ok := arrayValue(data); !ok {
			return nil, nil
		}
		return sliceValue(data, bounds, b)
	case nodeProjection:
		return e.project(node, data)
	case NodeType(TokenFlatten):
		return e.flatten(node.Children[0], data)
	case nodeList:
		if data == nil {
			return nil, nil
		}
		if err := b.allocate(len(node.Children)); err != nil {
			return nil, err
		}
		return e.arguments(node.Children, data)
	case nodeHash:
		if data == nil {
			return nil, nil
		}
		if err := b.allocate(len(node.Children)); err != nil {
			return nil, err
		}
		return e.bindings(node.Children, data)
	case nodeLet:
		names, err := e.bindings(node.Children[0].Children, data)
		if err != nil {
			return nil, err
		}
		e.scope = &lexicalScope{names: names, parent: e.scope}
		return e.visit(node.Children[1], data)
	case nodeFunction:
		args, err := e.arguments(node.Children, data)
		if err != nil {
			return nil, err
		}
		return e.call(node.Value.(string), args)
	default:
		return nil, fail(ErrInvalidValue, "unrecognized AST node")
	}
}

func (e evaluator) copyLiteral(value any, depth int) (any, error) {
	if err := e.budget.depth(depth); err != nil {
		return nil, err
	}
	if err := e.budget.work(1); err != nil {
		return nil, err
	}
	switch v := value.(type) {
	case []any:
		if err := e.budget.allocate(len(v)); err != nil {
			return nil, err
		}
		a := make([]any, len(v))
		for i, child := range v {
			copied, err := e.copyLiteral(child, depth+1)
			if err != nil {
				return nil, err
			}
			a[i] = copied
		}
		return a, nil
	case map[string]any:
		if err := e.budget.allocate(len(v)); err != nil {
			return nil, err
		}
		obj := make(map[string]any, len(v))
		for key, child := range v {
			if err := e.budget.scan(len(key)); err != nil {
				return nil, err
			}
			copied, err := e.copyLiteral(child, depth+1)
			if err != nil {
				return nil, err
			}
			obj[key] = copied
		}
		return obj, nil
	default:
		return v, nil
	}
}

func (e evaluator) compare(node ASTNode, data any) (any, error) {
	args, err := e.arguments(node.Children, data)
	if err != nil {
		return nil, err
	}
	left, right := args[0], args[1]
	op := node.Value.(string)
	if op == "==" || op == "!=" {
		equal, err := equalBudgeted(left, right, e.budget, 1)
		return equal == (op == "=="), err
	}
	lt, err := typeBudgeted(left, e.budget)
	if err != nil {
		return nil, err
	}
	rt, err := typeBudgeted(right, e.budget)
	if err != nil {
		return nil, err
	}
	if lt != "number" || rt != "number" {
		return nil, nil
	}
	order := compareNumbers(asNumber(left), asNumber(right))
	switch op {
	case ">":
		return order > 0, nil
	case ">=":
		return order >= 0, nil
	case "<":
		return order < 0, nil
	default:
		return order <= 0, nil
	}
}

func (e evaluator) arguments(nodes []ASTNode, data any) ([]any, error) {
	if err := e.budget.work(len(nodes)); err != nil {
		return nil, err
	}
	args := make([]any, len(nodes))
	for i, child := range nodes {
		v, err := e.visit(child, data)
		if err != nil {
			return nil, err
		}
		args[i] = v
	}
	return args, nil
}

func (e evaluator) bindings(nodes []ASTNode, data any) (map[string]any, error) {
	if err := e.budget.work(len(nodes)); err != nil {
		return nil, err
	}
	names := make(map[string]any, len(nodes))
	for _, binding := range nodes {
		v, err := e.visit(binding.Children[0], data)
		if err != nil {
			return nil, err
		}
		name := binding.Value.(string)
		if err := e.budget.scan(len(name)); err != nil {
			return nil, err
		}
		names[name] = v
	}
	return names, nil
}

func (e evaluator) project(node ASTNode, data any) (any, error) {
	left, err := e.visit(node.Children[0], data)
	if err != nil {
		return nil, err
	}
	out := make([]any, 0)
	project := func(v any) error {
		result, err := e.visit(node.Children[1], v)
		if err != nil {
			return err
		}
		if result != nil {
			if err := e.budget.allocate(1); err != nil {
				return err
			}
			out = append(out, result)
		}
		return nil
	}

	if node.From == "object" {
		obj, ok := objectValue(left)
		if !ok {
			return nil, nil
		}
		keys, err := obj.sortedKeys(e.budget)
		if err != nil {
			return nil, err
		}
		for _, key := range keys {
			if err := e.budget.scan(len(key)); err != nil {
				return nil, err
			}
			v, _ := obj.get(key)
			if err := project(v); err != nil {
				return nil, err
			}
		}
	} else {
		a, ok := arrayValue(left)
		if !ok {
			return nil, nil
		}
		for i := 0; i < a.len(); i++ {
			if err := project(a.at(i)); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

func (e evaluator) flatten(child ASTNode, data any) (any, error) {
	v, err := e.visit(child, data)
	if err != nil {
		return nil, err
	}
	a, ok := arrayValue(v)
	if !ok {
		return nil, nil
	}
	b := e.budget
	out := make([]any, 0)
	for i := 0; i < a.len(); i++ {
		if err := b.work(1); err != nil {
			return nil, err
		}
		item := a.at(i)
		if nested, ok := arrayValue(item); ok {
			if err := b.work(nested.len()); err != nil {
				return nil, err
			}
			if err := b.allocate(nested.len()); err != nil {
				return nil, err
			}
			for j := 0; j < nested.len(); j++ {
				out = append(out, nested.at(j))
			}
		} else {
			if err := b.allocate(1); err != nil {
				return nil, err
			}
			out = append(out, item)
		}
	}
	return out, nil
}
