package jmespath

import "maps"

// Option configures a runtime, compilation, or evaluation. For example,
// WithMaxDepth(32) can be passed to Search or Compile.
type Option func(*configuration) error

// CompileOption is an alias for Option for callers storing compilation options.
type CompileOption = Option

// EvalOption is an alias for Option for callers storing evaluation options.
type EvalOption = Option

type configuration struct {
	limits    Limits
	functions map[string]CustomFunc
	scope     map[string]any
}

func configure(base configuration, opts []Option) (configuration, error) {
	if len(opts) != 0 {
		base.functions = maps.Clone(base.functions)
		base.scope = maps.Clone(base.scope)
	}
	for _, opt := range opts {
		if opt == nil {
			return configuration{}, fail(ErrInvalidValue, "nil option")
		}
		if err := opt(&base); err != nil {
			return configuration{}, err
		}
	}
	return base, base.limits.Validate()
}

// WithLimits replaces the resource limits with a validated set.
func WithLimits(l Limits) Option {
	return func(c *configuration) error {
		if err := l.Validate(); err != nil {
			return err
		}
		c.limits = l
		return nil
	}
}

func changeLimits(set func(*Limits)) Option {
	return func(c *configuration) error {
		set(&c.limits)
		return nil
	}
}

// WithMaxDepth sets the maximum nesting depth.
func WithMaxDepth(n int) Option { return changeLimits(func(l *Limits) { l.MaxDepth = n }) }

// WithMaxSteps sets the evaluation work budget.
func WithMaxSteps(n int) Option { return changeLimits(func(l *Limits) { l.MaxSteps = n }) }

// WithMaxOutputElements sets the aggregate collection element budget.
func WithMaxOutputElements(n int) Option {
	return changeLimits(func(l *Limits) { l.MaxOutputElements = n })
}

// WithMaxOutputBytes sets the aggregate generated and final output byte limits.
func WithMaxOutputBytes(n int) Option {
	return changeLimits(func(l *Limits) { l.MaxOutputBytes = n })
}

// WithMaxExpressionBytes sets the query length limit in bytes.
func WithMaxExpressionBytes(n int) Option {
	return changeLimits(func(l *Limits) { l.MaxExpressionBytes = n })
}

// WithMaxTokens sets the lexer token limit, including EOF.
func WithMaxTokens(n int) Option { return changeLimits(func(l *Limits) { l.MaxTokens = n }) }

// WithMaxInputBytes sets the SearchJSON document size limit.
func WithMaxInputBytes(n int) Option { return changeLimits(func(l *Limits) { l.MaxInputBytes = n }) }

// WithMaxInputElements sets the maximum number of JSON values and object entries decoded by SearchJSON and JSON literals.
func WithMaxInputElements(n int) Option {
	return changeLimits(func(l *Limits) { l.MaxInputElements = n })
}

// WithCacheSize sets the runtime cache capacity. WithCacheSize(0) disables it.
func WithCacheSize(n int) Option { return changeLimits(func(l *Limits) { l.MaxCacheEntries = n }) }

// WithMaxCacheBytes sets the runtime cache retained-byte budget. WithMaxCacheBytes(0) disables caching.
func WithMaxCacheBytes(n int) Option { return changeLimits(func(l *Limits) { l.MaxCacheBytes = n }) }

// CustomFunc receives evaluated arguments and returns a JMESPath value or error.
// PHP equivalent: a callable registered with JmesPath\FnDispatcher.
type CustomFunc func(args []any) (any, error)

// WithFunction registers a function such as WithFunction("double", double).
// PHP equivalent: JmesPath\TreeInterpreter::__construct().
func WithFunction(name string, fn CustomFunc) Option {
	return func(c *configuration) error {
		if !validIdentifier(name) || fn == nil {
			return fail(ErrInvalidValue, "invalid custom function name or implementation")
		}
		if c.functions == nil {
			c.functions = make(map[string]CustomFunc)
		}
		c.functions[name] = fn
		return nil
	}
}

// WithScope binds variable names without '$', as in WithScope(map[string]any{"x": 1}).
// PHP equivalent: JmesPath\TreeInterpreter::withScope().
func WithScope(scope map[string]any) Option {
	snapshot := maps.Clone(scope)
	return func(c *configuration) error {
		for name := range snapshot {
			if !validIdentifier(name) {
				return fail(ErrInvalidValue, "invalid scope variable name")
			}
		}
		if c.scope == nil {
			c.scope = make(map[string]any, len(snapshot))
		}
		maps.Copy(c.scope, snapshot)
		return nil
	}
}
