package jmespath

import (
	"context"
	"sync"
)

// Runtime compiles, caches, and evaluates queries. It can be shared across
// goroutines. PHP equivalent: JmesPath\AstRuntime.
type Runtime struct {
	config configuration
	mu     sync.RWMutex
	cache  map[string]*Expression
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
	r.mu.RLock()
	defer r.mu.RUnlock()
	return len(r.cache)
}

// ClearCache drops all cached queries.
func (r *Runtime) ClearCache() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.cache = nil
}

// Compile returns a reusable expression from the cache or compiles it.
// PHP equivalent: the parsing stage of JmesPath\AstRuntime.
func (r *Runtime) Compile(expression string) (*Expression, error) {
	capacity := r.config.limits.MaxCacheEntries
	if capacity == 0 {
		return compile(expression, r.config)
	}
	if len(expression) > r.config.limits.MaxExpressionBytes {
		return nil, fail(ErrExpressionTooLong, "query is too long")
	}
	r.mu.RLock()
	cached := r.cache[expression]
	r.mu.RUnlock()
	if cached != nil {
		return cached, nil
	}
	compiled, err := compile(expression, r.config)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if cached = r.cache[expression]; cached != nil {
		return cached, nil
	}
	if r.cache == nil || len(r.cache) >= capacity {
		r.cache = make(map[string]*Expression)
	}
	r.cache[compiled.source] = compiled
	return compiled, nil
}

func (r *Runtime) compileWith(source string, c configuration) (*Expression, error) {
	base, requested := r.config.limits, c.limits
	if requested.MaxDepth == base.MaxDepth && requested.MaxTokens == base.MaxTokens &&
		requested.MaxExpressionBytes == base.MaxExpressionBytes &&
		requested.MaxCacheEntries == base.MaxCacheEntries {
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

// SearchJSONContext decodes JSON and evaluates a query with cancellation from ctx.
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
	value, err := decodeJSON(ctx, data, c.limits.MaxDepth)
	if err != nil {
		return nil, err
	}
	e, err := r.compileWith(expression, c)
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
		c.limits.MaxExpressionBytes < base.MaxExpressionBytes {
		e, err = compile(e.source, c)
		if err != nil {
			return nil, err
		}
	}
	return evaluate(ctx, e, data, c)
}
