package laraveljmespath

import (
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"strings"

	"go.laravel.com/config"

	"github.com/bowerbird-si/laravel-go-jmespath"
)

// DefaultValidationMessage is the default failure message template used by [Rule].
const DefaultValidationMessage = ":attribute must be a valid JMESPath expression."

// Config configures the [Package] service registered into a Laravel for Go
// application. [New] reads JMESPATH_* environment variables first, then applies
// any Go configuration callbacks in order.
type Config struct {
	// Limits bounds expression length, tokens, nesting depth, evaluation steps,
	// output elements/bytes, JSON input bytes, and compiled expression cache size.
	Limits jmespath.Limits

	// Functions registers custom JMESPath functions on the application's
	// [*jmespath.Runtime] during [Package.Register]. Keys must be valid
	// JMESPath identifiers and values must be non-nil.
	Functions map[string]jmespath.CustomFunc

	// Scope registers default lexical variable bindings (without leading '$')
	// on the application's [*jmespath.Runtime]. Keys must be valid JMESPath
	// identifiers.
	Scope map[string]any

	// Message overrides the validation failure message template used by [Rule]
	// (JMESPATH_VALIDATION_MESSAGE, default ":attribute must be a valid JMESPath expression.").
	Message string
}

// DefaultConfig returns a [Config] populated with safe resource bounds and the
// default validation message.
func DefaultConfig() Config {
	return Config{
		Limits:  jmespath.DefaultLimits(),
		Message: DefaultValidationMessage,
	}
}

// Clone returns a shallow copy of c with freshly cloned Functions and Scope maps.
func (c Config) Clone() Config {
	if c.Functions != nil {
		c.Functions = maps.Clone(c.Functions)
	}
	if c.Scope != nil {
		c.Scope = maps.Clone(c.Scope)
	}
	return c
}

// Validate checks every field of c and rejects invalid limits, custom function
// registrations, scope variable names, or an empty validation message.
func (c Config) Validate() error {
	_, err := c.buildRuntime()
	return err
}

func (c Config) buildRuntime() (*jmespath.Runtime, error) {
	if err := c.Limits.Validate(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(c.Message) == "" {
		return nil, &jmespath.Error{
			Kind:     jmespath.ErrInvalidValue,
			Message:  "validation message must not be empty",
			Position: -1,
		}
	}

	opts := make([]jmespath.Option, 0, 1+len(c.Functions)+1)
	opts = append(opts, jmespath.WithLimits(c.Limits))

	if len(c.Functions) > 0 {
		names := slices.Sorted(maps.Keys(c.Functions))
		for _, name := range names {
			opts = append(opts, jmespath.WithFunction(name, c.Functions[name]))
		}
	}
	if len(c.Scope) > 0 {
		opts = append(opts, jmespath.WithScope(c.Scope))
	}

	return jmespath.NewRuntime(opts...)
}

// String formats non-sensitive configuration fields for diagnostics without
// exposing scope values.
func (c Config) String() string {
	return fmt.Sprintf(
		"laraveljmespath.Config{MaxExpressionBytes:%d, MaxTokens:%d, MaxDepth:%d, MaxSteps:%d, MaxOutputElements:%d, MaxOutputBytes:%d, MaxInputBytes:%d, MaxInputElements:%d, MaxCacheEntries:%d, MaxCacheBytes:%d, Functions:%d, ScopeKeys:%d}",
		c.Limits.MaxExpressionBytes,
		c.Limits.MaxTokens,
		c.Limits.MaxDepth,
		c.Limits.MaxSteps,
		c.Limits.MaxOutputElements,
		c.Limits.MaxOutputBytes,
		c.Limits.MaxInputBytes,
		c.Limits.MaxInputElements,
		c.Limits.MaxCacheEntries,
		c.Limits.MaxCacheBytes,
		len(c.Functions),
		len(c.Scope),
	)
}

// GoString formats non-sensitive configuration fields.
func (c Config) GoString() string { return c.String() }

// LogValue formats non-sensitive configuration fields for log/slog.
func (c Config) LogValue() slog.Value { return slog.StringValue(c.String()) }

// readFrom loads JMESPATH_* variables from env, recording parse errors on env so
// application startup fails closed on malformed environment values.
func (c *Config) readFrom(env *config.Env) {
	if env == nil {
		return
	}
	c.Limits.MaxExpressionBytes = env.Value("JMESPATH_MAX_EXPRESSION_BYTES", c.Limits.MaxExpressionBytes, parsePositiveInt)
	c.Limits.MaxTokens = env.Value("JMESPATH_MAX_TOKENS", c.Limits.MaxTokens, parsePositiveInt)
	c.Limits.MaxDepth = env.Value("JMESPATH_MAX_DEPTH", c.Limits.MaxDepth, parsePositiveInt)
	c.Limits.MaxSteps = env.Value("JMESPATH_MAX_STEPS", c.Limits.MaxSteps, parsePositiveInt)
	c.Limits.MaxOutputElements = env.Value("JMESPATH_MAX_OUTPUT_ELEMENTS", c.Limits.MaxOutputElements, parsePositiveInt)
	c.Limits.MaxOutputBytes = env.Value("JMESPATH_MAX_OUTPUT_BYTES", c.Limits.MaxOutputBytes, parsePositiveInt)
	c.Limits.MaxInputBytes = env.Value("JMESPATH_MAX_INPUT_BYTES", c.Limits.MaxInputBytes, parsePositiveInt)
	c.Limits.MaxInputElements = env.Value("JMESPATH_MAX_INPUT_ELEMENTS", c.Limits.MaxInputElements, parsePositiveInt)
	c.Limits.MaxCacheEntries = env.Value("JMESPATH_CACHE_SIZE", c.Limits.MaxCacheEntries, parseNonNegativeInt)
	c.Limits.MaxCacheBytes = env.Value("JMESPATH_CACHE_BYTES", c.Limits.MaxCacheBytes, parseNonNegativeInt)
	if msg, ok := env.Lookup("JMESPATH_VALIDATION_MESSAGE"); ok {
		c.Message = msg
	}
}

func parsePositiveInt(raw string) (int, error) {
	v, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || v <= 0 {
		return 0, errors.New("isn't a positive integer")
	}
	return v, nil
}

func parseNonNegativeInt(raw string) (int, error) {
	v, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || v < 0 {
		return 0, errors.New("isn't a non-negative integer")
	}
	return v, nil
}
