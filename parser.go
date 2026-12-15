package jmespath

import "strings"

// NodeType identifies a parsed expression operation, such as "field" or "projection".
// PHP equivalent: the type field in an AST returned by JmesPath\Parser::parse().
type NodeType string

// ASTNode is a detached view of a parsed operation, such as a field with its name
// in Value. PHP equivalent: a node returned by JmesPath\Parser::parse().
type ASTNode struct {
	// Type identifies the operation.
	Type NodeType `json:"type"`
	// Value carries the operation's name, operand, or literal.
	Value any `json:"value,omitempty"`
	// From is the collection type required by a projection.
	From string `json:"from,omitempty"`
	// Children are the operands in source order.
	Children []ASTNode `json:"children,omitempty"`
}

const (
	nodeField      NodeType = "field"
	nodeProjection NodeType = "projection"
	nodeSubexpr    NodeType = "subexpression"
	nodeCondition  NodeType = "condition"
	nodeIndex      NodeType = "index"
	nodeSlice      NodeType = "slice"
	nodeList       NodeType = "multi_select_list"
	nodeHash       NodeType = "multi_select_hash"
	nodePair       NodeType = "key_val_pair"
	nodeFunction   NodeType = "function"
	nodeLet        NodeType = "let"
	nodeBindings   NodeType = "bindings"
	nodeBinding    NodeType = "variable_binding"
)

var currentNode = ASTNode{Type: NodeType(TokenCurrent)}

type sliceBounds struct {
	values  [3]int64
	present [3]bool
}

// Expression is an immutable compiled query that can be shared across goroutines.
// PHP equivalent: the parsed expression cached by JmesPath\AstRuntime.
type Expression struct {
	source string
	root   ASTNode
	config configuration
}

// Source returns the query text passed to Compile, such as "items[*]".
func (e *Expression) Source() string { return e.source }

// AST returns a deep copy of the parsed tree, including literal collections.
// PHP equivalent: the array returned by JmesPath\Parser::parse().
func (e *Expression) AST() ASTNode { return cloneNode(e.root) }

func cloneNode(n ASTNode) ASTNode {
	switch value := n.Value.(type) {
	case sliceBounds:
		bounds := make([]any, 3)
		for i, present := range value.present {
			if present {
				bounds[i] = value.values[i]
			}
		}
		n.Value = bounds
	default:
		n.Value = cloneLiteral(n.Value)
	}
	if len(n.Children) > 0 {
		children := make([]ASTNode, len(n.Children))
		for i, child := range n.Children {
			children[i] = cloneNode(child)
		}
		n.Children = children
	}
	return n
}

// Compile parses a query such as "items[*].name" for repeated evaluation.
// PHP equivalent: JmesPath\Parser::parse().
func Compile(expression string, opts ...CompileOption) (*Expression, error) {
	c, err := configure(configuration{limits: DefaultLimits()}, opts)
	if err != nil {
		return nil, err
	}
	return compile(expression, c)
}

func compile(source string, c configuration) (*Expression, error) {
	if len(source) > c.limits.MaxExpressionBytes {
		return nil, fail(ErrExpressionTooLong, "query is too long")
	}
	source = strings.Clone(source)
	tokens, err := tokenize(source, c.limits)
	if err != nil {
		return nil, err
	}
	p := parser{tokens: tokens, maxDepth: c.limits.MaxDepth}
	root := p.expr(0)
	if p.err == nil && p.peek().Type != TokenEOF {
		p.invalid("expected end of query")
	}
	if p.err != nil {
		return nil, p.err
	}
	if !withinASTDepth(root, c.limits.MaxDepth) {
		return nil, fail(ErrDepthLimitExceeded, "AST nesting limit exceeded")
	}
	return &Expression{source: source, root: root, config: c}, nil
}

func withinASTDepth(n ASTNode, remaining int) bool {
	if remaining == 0 {
		return false
	}
	for _, child := range n.Children {
		if !withinASTDepth(child, remaining-1) {
			return false
		}
	}
	return true
}

type parser struct {
	tokens          []Token
	pos             int
	depth, maxDepth int
	err             error
}

func (p *parser) peek() Token { return p.tokens[p.pos] }

func (p *parser) take() Token {
	t := p.peek()
	if t.Type != TokenEOF {
		p.pos++
	}
	return t
}

func (p *parser) accept(t TokenType) bool {
	if p.err != nil || p.peek().Type != t {
		return false
	}
	p.take()
	return true
}

func (p *parser) expect(t TokenType) {
	if !p.accept(t) {
		p.invalid("expected " + string(t))
	}
}

func (p *parser) invalid(message string) {
	if p.err == nil {
		p.err = syntax(p.peek().Position, message)
	}
}

func bindingPower(t TokenType) int {
	switch t {
	case TokenPipe:
		return 1
	case TokenOr:
		return 2
	case TokenAnd:
		return 3
	case TokenComparator:
		return 5
	case TokenFlatten:
		return 9
	case TokenStar:
		return 20
	case TokenFilter:
		return 21
	case TokenDot:
		return 40
	case TokenNot:
		return 45
	case TokenLBrace:
		return 50
	case TokenLBracket:
		return 55
	case TokenLParen:
		return 60
	default:
		return 0
	}
}

// All paths to recursive productions reenter expr before descending again.
// A separate structural check also covers left-associative infix chains.
func (p *parser) expr(rbp int) ASTNode {
	if p.err != nil {
		return ASTNode{}
	}
	if p.depth >= p.maxDepth {
		p.err = fail(ErrDepthLimitExceeded, "parser nesting limit exceeded")
		return ASTNode{}
	}
	p.depth++
	defer func() { p.depth-- }()

	left := p.prefix(p.take())
	for p.err == nil && bindingPower(p.peek().Type) > rbp {
		left = p.infix(p.take(), left)
	}
	return left
}

func (p *parser) prefix(t Token) ASTNode {
	switch t.Type {
	case TokenIdentifier:
		if t.Value == "let" && p.peek().Type == TokenVariable {
			return p.let()
		}
		return ASTNode{Type: nodeField, Value: t.Value}
	case TokenQuotedIdentifier:
		if p.peek().Type == TokenLParen {
			p.invalid("function names cannot be quoted")
		}
		return ASTNode{Type: nodeField, Value: t.Value}
	case TokenVariable, TokenLiteral:
		return ASTNode{Type: NodeType(t.Type), Value: t.Value}
	case TokenCurrent:
		return currentNode
	case TokenExpRef, TokenNot:
		return ASTNode{Type: NodeType(t.Type), Children: []ASTNode{p.expr(bindingPower(t.Type))}}
	case TokenLParen:
		n := p.expr(0)
		p.expect(TokenRParen)
		return n
	case TokenLBrace:
		return p.hash()
	case TokenLBracket:
		switch p.peek().Type {
		case TokenNumber, TokenColon:
			return p.indexOrSlice()
		case TokenStar:
			if p.tokens[p.pos+1].Type == TokenRBracket {
				return p.arrayWildcard(currentNode)
			}
		}
		return ASTNode{Type: nodeList, Children: p.arguments(TokenRBracket, false)}
	case TokenStar:
		return p.project("object", currentNode, p.projectionRHS(bindingPower(TokenStar)))
	case TokenFilter, TokenFlatten:
		return p.infix(t, currentNode)
	default:
		p.err = syntax(t.Position, "expected an expression")
		return ASTNode{}
	}
}

func (p *parser) infix(t Token, left ASTNode) ASTNode {
	bp := bindingPower(t.Type)
	switch t.Type {
	case TokenPipe, TokenOr, TokenAnd, TokenComparator:
		return ASTNode{Type: NodeType(t.Type), Value: t.Value, Children: []ASTNode{left, p.expr(bp)}}
	case TokenDot:
		if p.accept(TokenStar) {
			return p.project("object", left, p.projectionRHS(bindingPower(TokenStar)))
		}
		return ASTNode{Type: nodeSubexpr, Children: []ASTNode{left, p.dot(bp)}}
	case TokenLBracket:
		if p.peek().Type == TokenStar {
			return p.arrayWildcard(left)
		}
		if p.peek().Type != TokenNumber && p.peek().Type != TokenColon {
			p.invalid("expected an index, slice, or wildcard")
			return ASTNode{}
		}
		return ASTNode{Type: nodeSubexpr, Children: []ASTNode{left, p.indexOrSlice()}}
	case TokenFlatten:
		flatten := ASTNode{Type: NodeType(TokenFlatten), Children: []ASTNode{left}}
		return p.project("array", flatten, p.projectionRHS(bp))
	case TokenFilter:
		cond := p.expr(0)
		p.expect(TokenRBracket)
		rhs := ASTNode{Type: nodeCondition, Children: []ASTNode{cond, p.projectionRHS(bp)}}
		return p.project("array", left, rhs)
	case TokenLParen:
		if left.Type != nodeField {
			p.err = syntax(t.Position, "invalid function name")
			return ASTNode{}
		}
		return ASTNode{Type: nodeFunction, Value: left.Value, Children: p.arguments(TokenRParen, true)}
	default:
		p.err = syntax(t.Position, "unexpected operator")
		return ASTNode{}
	}
}

func (p *parser) arguments(end TokenType, emptyAllowed bool) []ASTNode {
	if emptyAllowed && p.accept(end) {
		return nil
	}
	var args []ASTNode
	for p.err == nil {
		args = append(args, p.expr(0))
		if p.accept(end) {
			break
		}
		p.expect(TokenComma)
	}
	return args
}

func (p *parser) hash() ASTNode {
	var pairs []ASTNode
	for p.err == nil {
		key := p.take()
		if key.Type != TokenIdentifier && key.Type != TokenQuotedIdentifier {
			p.err = syntax(key.Position, "expected an object key")
			break
		}
		p.expect(TokenColon)
		pairs = append(pairs, ASTNode{Type: nodePair, Value: key.Value, Children: []ASTNode{p.expr(0)}})
		if p.accept(TokenRBrace) {
			break
		}
		p.expect(TokenComma)
	}
	return ASTNode{Type: nodeHash, Children: pairs}
}

func (p *parser) let() ASTNode {
	var bindings []ASTNode
	for p.err == nil {
		name := p.peek().Value
		p.expect(TokenVariable)
		p.expect(TokenAssign)
		bindings = append(bindings, ASTNode{Type: nodeBinding, Value: name, Children: []ASTNode{p.expr(0)}})
		if !p.accept(TokenComma) {
			break
		}
	}
	if t := p.peek(); t.Type != TokenIdentifier || t.Value != "in" {
		p.invalid("expected in after let bindings")
	} else {
		p.take()
	}
	return ASTNode{Type: nodeLet, Children: []ASTNode{{Type: nodeBindings, Children: bindings}, p.expr(0)}}
}

func (p *parser) dot(bp int) ASTNode {
	switch p.peek().Type {
	case TokenLBracket:
		p.take()
		return ASTNode{Type: nodeList, Children: p.arguments(TokenRBracket, false)}
	case TokenLBrace:
		p.take()
		return p.hash()
	case TokenIdentifier:
		if p.peek().Value == "let" && p.tokens[p.pos+1].Type == TokenVariable {
			p.invalid("let expression cannot follow a dot")
		}
	case TokenQuotedIdentifier, TokenStar, TokenFilter:
	default:
		p.invalid("expected a field, wildcard, or multi-select after dot")
	}
	return p.expr(bp)
}

func (p *parser) project(from string, left, right ASTNode) ASTNode {
	return ASTNode{Type: nodeProjection, From: from, Children: []ASTNode{left, right}}
}

func (p *parser) projectionRHS(bp int) ASTNode {
	t := p.peek().Type
	switch {
	case p.err != nil || bindingPower(t) < 10:
		return currentNode
	case p.accept(TokenDot):
		return p.dot(bp)
	case t == TokenLBracket || t == TokenFilter:
		return p.expr(bp)
	default:
		p.invalid("unexpected token after projection")
		return ASTNode{}
	}
}

func (p *parser) arrayWildcard(left ASTNode) ASTNode {
	p.expect(TokenStar)
	p.expect(TokenRBracket)
	return p.project("array", left, p.projectionRHS(bindingPower(TokenStar)))
}

func (p *parser) indexOrSlice() ASTNode {
	var bounds sliceBounds
	part := 0
	for p.err == nil {
		if p.peek().Type == TokenNumber {
			bounds.values[part] = p.take().Value.(int64)
			bounds.present[part] = true
		}
		if !p.accept(TokenColon) {
			break
		}
		part++
		if part > 2 {
			p.invalid("slice permits at most two colons")
		}
	}
	p.expect(TokenRBracket)
	if part == 0 {
		return ASTNode{Type: nodeIndex, Value: bounds.values[0]}
	}
	n := ASTNode{Type: nodeSlice, Value: bounds}
	return p.project("array", n, p.projectionRHS(bindingPower(TokenStar)))
}
