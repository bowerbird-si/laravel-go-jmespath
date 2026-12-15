package jmespath

import (
	"context"
	"io"
)

// Version is the version of this module.
const Version = "0.1.0"

var defaultRuntime = &Runtime{config: configuration{limits: func() Limits {
	l := DefaultLimits()
	l.MaxCacheEntries = 0
	return l
}()}}

// Search evaluates a query such as "items[*].name" against Go data.
// PHP equivalent: JmesPath\search().
func Search(expression string, data any, opts ...Option) (any, error) {
	return SearchContext(context.Background(), expression, data, opts...)
}

// SearchContext evaluates a query with cancellation from ctx.
// PHP equivalent: JmesPath\search().
func SearchContext(ctx context.Context, expression string, data any, opts ...Option) (any, error) {
	return defaultRuntime.SearchContext(ctx, expression, data, opts...)
}

// SearchJSON searches a bounded JSON document. PHP equivalent:
// JmesPath\search() on a decoded JSON document.
func SearchJSON(expression string, data []byte, opts ...Option) (any, error) {
	return SearchJSONContext(context.Background(), expression, data, opts...)
}

// SearchJSONContext searches a bounded JSON document with cancellation from ctx.
func SearchJSONContext(ctx context.Context, expression string, data []byte, opts ...Option) (any, error) {
	return defaultRuntime.SearchJSONContext(ctx, expression, data, opts...)
}

// Debug writes query diagnostics to w, then returns the result.
// PHP equivalent: JmesPath\DebugRuntime.
func Debug(w io.Writer, expression string, data any, opts ...Option) (any, error) {
	return defaultRuntime.Debug(w, expression, data, opts...)
}
