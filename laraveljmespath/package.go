package laraveljmespath

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"

	laravel "go.laravel.com"

	"github.com/bowerbird-si/laravel-go-jmespath"
)

// Package installs the JMESPath [*Service] into a Laravel for Go application.
// Its zero value installs [DefaultConfig] overlaid with JMESPATH_* environment
// variables. Register builds fresh immutable state per application, so one
// Package value can be shared across parallel tests.
type Package struct {
	configure []func(cfg *Config)
}

// New returns a [*Package] with optional configuration callbacks applied in
// order after JMESPATH_* environment variables are read:
//
//	laravel.Options{
//		Packages: []laravel.Package{
//			laraveljmespath.New(func(cfg *laraveljmespath.Config) {
//				cfg.Limits.MaxDepth = 32
//				cfg.Limits.MaxCacheEntries = 256
//			}),
//		},
//	}
func New(configure ...func(cfg *Config)) *Package {
	return &Package{configure: slices.Clone(configure)}
}

// Register validates configuration and installs [*Service] into app. Returning
// an error prevents the application from starting with malformed environment
// variables, invalid limits, or invalid custom function/scope entries.
func (p *Package) Register(app *laravel.Registrar) error {
	if app == nil {
		return errors.New("laraveljmespath: registrar is nil")
	}

	cfg := DefaultConfig()
	cfg.readFrom(app.Env())
	if err := app.Env().Err(); err != nil {
		return fmt.Errorf("laraveljmespath: %w", err)
	}
	if p != nil {
		for _, change := range p.configure {
			if change != nil {
				change(&cfg)
			}
		}
	}

	rt, err := cfg.buildRuntime()
	if err != nil {
		return fmt.Errorf("laraveljmespath: %w", err)
	}

	svc := &Service{
		runtime: rt,
		message: cfg.Message,
		config:  cfg.Clone(),
	}
	app.Services(svc)
	return nil
}

// Service compiles, validates, and evaluates JMESPath queries using the
// application's configured [*jmespath.Runtime].
type Service struct {
	runtime *jmespath.Runtime
	message string
	config  Config
}

// Runtime returns the application's concurrency-safe [*jmespath.Runtime].
func (s *Service) Runtime() *jmespath.Runtime {
	return s.runtime
}

// Config returns a copy of the validated [Config] installed for this application.
func (s *Service) Config() Config {
	return s.config.Clone()
}

// Compile parses and compiles expression using the application's runtime cache
// and resource limits.
//
// PHP equivalent: JmesPath\Parser::parse() cached in JmesPath\AstRuntime.
func (s *Service) Compile(expression string) (*jmespath.Expression, error) {
	return s.runtime.Compile(expression)
}

// IsValid reports whether expression compiles within the application's syntax
// and resource limits without modifying the runtime's compiled-expression cache.
func (s *Service) IsValid(expression string) bool {
	_, err := jmespath.Compile(expression, jmespath.WithLimits(s.runtime.Limits()))
	return err == nil
}

// Search evaluates expression against data with cancellation from ctx using the
// application's runtime.
//
// PHP equivalent: JmesPath\search($expression, $data).
func (s *Service) Search(ctx context.Context, expression string, data any, opts ...jmespath.EvalOption) (any, error) {
	return s.runtime.SearchContext(ctx, expression, data, opts...)
}

// SearchJSON decodes a bounded JSON document and evaluates expression with
// cancellation from ctx using the application's runtime.
func (s *Service) SearchJSON(ctx context.Context, expression string, data []byte, opts ...jmespath.EvalOption) (any, error) {
	return s.runtime.SearchJSONContext(ctx, expression, data, opts...)
}

// Debug writes query diagnostics to w and returns the evaluated result using
// the application's runtime.
//
// PHP equivalent: JmesPath\DebugRuntime.
func (s *Service) Debug(w io.Writer, expression string, data any, opts ...jmespath.EvalOption) (any, error) {
	return s.runtime.Debug(w, expression, data, opts...)
}

// From returns the application's registered [*Service]. Like [laravel.ServicesOf],
// it panics when ctx does not carry an application that registered [Package].
func From(ctx context.Context) *Service {
	return laravel.ServicesOf[*Service](ctx)
}

// ConfigFrom returns a copy of the application's validated [Config].
func ConfigFrom(ctx context.Context) Config {
	return From(ctx).Config()
}

// RuntimeFrom returns the application's concurrency-safe [*jmespath.Runtime].
func RuntimeFrom(ctx context.Context) *jmespath.Runtime {
	return From(ctx).Runtime()
}

// Compile parses and compiles expression using the application's [*Service].
func Compile(ctx context.Context, expression string) (*jmespath.Expression, error) {
	return From(ctx).Compile(expression)
}

// IsValid reports whether expression compiles within the application's [*Service].
func IsValid(ctx context.Context, expression string) bool {
	return From(ctx).IsValid(expression)
}

// Search evaluates expression against data using the application's [*Service].
//
// PHP equivalent: JmesPath\search($expression, $data).
func Search(ctx context.Context, expression string, data any, opts ...jmespath.EvalOption) (any, error) {
	return From(ctx).Search(ctx, expression, data, opts...)
}

// SearchJSON decodes JSON and evaluates expression using the application's [*Service].
func SearchJSON(ctx context.Context, expression string, data []byte, opts ...jmespath.EvalOption) (any, error) {
	return From(ctx).SearchJSON(ctx, expression, data, opts...)
}
