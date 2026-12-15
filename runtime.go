package jmespath

import (
	"container/list"
	"context"
	"sync"
)

type cacheEntry struct {
	key  string
	expr *Expression
	size int
}

// Runtime compiles, caches, and evaluates queries. It can be shared across
// goroutines. PHP equivalent: JmesPath\AstRuntime.
type Runtime struct {
	config     configuration
	mu         sync.Mutex
	cache      map[string]*list.Element
	lru        *list.List
	cacheBytes int
}

// NewRuntime creates a runtime, for example NewRuntime(WithCacheSize(32)).
// PHP equivalent: new JmesPath\AstRuntime().
func NewRuntime(opts ...Option) (*Runtime, error) {
	c, err := configure(configuration{limits: DefaultLimits()}, opts)
	if err != nil {
		return nil, err
	}
	return &Runtime{config: c}, nil
}

// Limits returns a copy of the runtime's configured resource bounds.
func (r *Runtime) Limits() Limits { return r.config.limits }

// CacheLen returns the number of compiled queries currently cached.
func (r *Runtime) CacheLen() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.cache)
}

// CacheBytes returns the estimated retained byte size of currently cached queries.
func (r *Runtime) CacheBytes() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.cacheBytes
}

// ClearCache drops all cached queries.
func (r *Runtime) ClearCache() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.cache = nil
	r.lru = nil
	r.cacheBytes = 0
}

// Compile returns a reusable expression from the cache or compiles it.
// PHP equivalent: the parsing stage of JmesPath\AstRuntime.
func (r *Runtime) Compile(expression string) (*Expression, error) {
	capacity := r.config.limits.MaxCacheEntries
	maxBytes := r.config.limits.MaxCacheBytes
	if capacity == 0 || maxBytes == 0 {
		return compile(expression, r.config)
	}
	if len(expression) > r.config.limits.MaxExpressionBytes {
		return nil, fail(ErrExpressionTooLong, "query is too long")
	}
	r.mu.Lock()
	if elem, ok := r.cache[expression]; ok {
		r.lru.MoveToFront(elem)
		cached := elem.Value.(*cacheEntry).expr
		r.mu.Unlock()
		return cached, nil
	}
	r.mu.Unlock()

	compiled, err := compile(expression, r.config)
	if err != nil {
		return nil, err
	}
	size := expressionSize(compiled)
	entryCap := maxBytes
	if maxBytes >= 1024 {
		entryCap = max(256, maxBytes/4)
	}
	if size > entryCap || size > maxBytes {
		// Oversized expressions (such as queries containing large JSON literals)
		// are returned for immediate use without evicting hot cached entries.
		return compiled, nil
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if elem, ok := r.cache[expression]; ok {
		r.lru.MoveToFront(elem)
		return elem.Value.(*cacheEntry).expr, nil
	}
	if r.cache == nil {
		r.cache = make(map[string]*list.Element)
		r.lru = list.New()
	}
	for (len(r.cache) >= capacity || r.cacheBytes+size > maxBytes) && r.lru.Len() > 0 {
		oldest := r.lru.Back()
		ent := oldest.Value.(*cacheEntry)
		r.lru.Remove(oldest)
		delete(r.cache, ent.key)
		r.cacheBytes -= ent.size
	}
	if len(r.cache) >= capacity || r.cacheBytes+size > maxBytes {
		return compiled, nil
	}
	entry := &cacheEntry{key: compiled.source, expr: compiled, size: size}
	elem := r.lru.PushFront(entry)
	r.cache[compiled.source] = elem
	r.cacheBytes += size
	return compiled, nil
}

func expressionSize(e *Expression) int {
	return len(e.source) + astSize(e.root)
}

func astSize(node ASTNode) int {
	size := 64 + len(node.Type) + len(node.From) + literalSize(node.Value)
	for _, child := range node.Children {
		size += astSize(child)
	}
	return size
}

func literalSize(v any) int {
	switch x := v.(type) {
	case nil:
		return 0
	case string:
		return 16 + len(x)
	case []any:
		size := 24 + 16*len(x)
		for _, elem := range x {
			size += literalSize(elem)
		}
		return size
	case map[string]any:
		size := 48 + 32*len(x)
		for k, val := range x {
			size += len(k) + literalSize(val)
		}
		return size
	default:
		return 16
	}
}

func (r *Runtime) compileWith(source string, c configuration) (*Expression, error) {
	base, requested := r.config.limits, c.limits
	if requested.MaxDepth == base.MaxDepth && requested.MaxTokens == base.MaxTokens &&
		requested.MaxExpressionBytes == base.MaxExpressionBytes &&
		requested.MaxInputElements == base.MaxInputElements &&
		requested.MaxCacheEntries == base.MaxCacheEntries &&
		requested.MaxCacheBytes == base.MaxCacheBytes {
		return r.Compile(source)
	}
	return compile(source, c)
}

// Search evaluates a query such as "items[*].name" against Go data.
// PHP equivalent: invoking JmesPath\AstRuntime with an expression and data.
func (r *Runtime) Search(expression string, data any, opts ...EvalOption) (any, error) {
	return r.SearchContext(context.Background(), expression, data, opts...)
}

// SearchContext evaluates a query with cancellation from ctx.
func (r *Runtime) SearchContext(ctx context.Context, expression string, data any, opts ...EvalOption) (any, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c, err := configure(r.config, opts)
	if err != nil {
		return nil, err
	}
	e, err := r.compileWith(expression, c)
	if err != nil {
		return nil, err
	}
	return evaluate(ctx, e, data, c)
}

// SearchJSON decodes a bounded JSON document and runs the query. For example,
// SearchJSON("color", []byte(`{"color":"blue"}`)) returns "blue".
func (r *Runtime) SearchJSON(expression string, data []byte, opts ...EvalOption) (any, error) {
	return r.SearchJSONContext(context.Background(), expression, data, opts...)
}

// SearchJSONContext compiles the query, decodes a bounded JSON document, and
// evaluates the query with cancellation from ctx.
func (r *Runtime) SearchJSONContext(ctx context.Context, expression string, data []byte, opts ...EvalOption) (any, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c, err := configure(r.config, opts)
	if err != nil {
		return nil, err
	}
	if len(data) > c.limits.MaxInputBytes {
		return nil, fail(ErrInputTooLarge, "JSON document is too large")
	}
	e, err := r.compileWith(expression, c)
	if err != nil {
		return nil, err
	}
	value, err := decodeJSON(ctx, data, c.limits.MaxDepth, c.limits.MaxInputElements)
	if err != nil {
		return nil, err
	}
	return evaluate(ctx, e, value, c)
}

// Search evaluates the compiled query against data using its configured options.
// PHP equivalent: JmesPath\TreeInterpreter::visit().
func (e *Expression) Search(data any, opts ...EvalOption) (any, error) {
	return e.SearchContext(context.Background(), data, opts...)
}

// SearchContext evaluates the compiled query with cancellation from ctx.
func (e *Expression) SearchContext(ctx context.Context, data any, opts ...EvalOption) (any, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if e == nil || e.root.Type == "" {
		return nil, fail(ErrInvalidValue, "uninitialized expression")
	}
	c, err := configure(e.config, opts)
	if err != nil {
		return nil, err
	}
	base := e.config.limits
	if c.limits.MaxDepth < base.MaxDepth || c.limits.MaxTokens < base.MaxTokens ||
		c.limits.MaxExpressionBytes < base.MaxExpressionBytes ||
		c.limits.MaxInputElements < base.MaxInputElements {
		e, err = compile(e.source, c)
		if err != nil {
			return nil, err
		}
	}
	return evaluate(ctx, e, data, c)
}
