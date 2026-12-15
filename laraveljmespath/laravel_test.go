package laraveljmespath_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"github.com/bowerbird-si/laravel-go-jmespath"
	"github.com/bowerbird-si/laravel-go-jmespath/laraveljmespath"
)

type queryForm struct {
	Query string `json:"query"`
}

func (f *queryForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Query, rule.Required, laraveljmespath.Rule()),
	)
}

func TestPackageRegistersServiceAndHelpers(t *testing.T) {
	t.Parallel()

	pkg := laraveljmespath.New(func(cfg *laraveljmespath.Config) {
		cfg.Limits.MaxDepth = 24
		cfg.Limits.MaxCacheEntries = 64
		cfg.Functions = map[string]jmespath.CustomFunc{
			"upper": func(args []any) (any, error) {
				if len(args) != 1 {
					return nil, &jmespath.Error{Kind: jmespath.ErrInvalidArity, Message: "upper expects 1 argument", Position: -1}
				}
				s, ok := args[0].(string)
				if !ok {
					return nil, &jmespath.Error{Kind: jmespath.ErrInvalidType, Message: "upper expects string", Position: -1}
				}
				return strings.ToUpper(s), nil
			},
		}
		cfg.Scope = map[string]any{"env": "prod"}
	})

	// Reuse the same Package across two independent applications (and zero value).
	app1 := laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{pkg},
	})
	app2 := laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{&laraveljmespath.Package{}},
	})

	ctx1 := app1.Context()
	cfg := laraveljmespath.ConfigFrom(ctx1)
	if cfg.Limits.MaxDepth != 24 || cfg.Limits.MaxCacheEntries != 64 {
		t.Fatalf("unexpected ConfigFrom: %+v", cfg)
	}
	// Mutating returned Config maps must not affect the installed Service.
	cfg.Scope["env"] = "tampered"
	cfg.Functions["leaked"] = func([]any) (any, error) { return "bad", nil }

	got, err := laraveljmespath.Search(ctx1, "upper($env)", nil)
	if err != nil || got != "PROD" {
		t.Fatalf("Search(upper($env)) = (%#v, %v), want (PROD, nil)", got, err)
	}
	if _, err := laraveljmespath.Search(ctx1, "leaked()", nil); !errors.Is(err, jmespath.ErrUnknownFunction) {
		t.Fatalf("expected ErrUnknownFunction for mutated map entry, got %v", err)
	}

	gotJSON, err := laraveljmespath.SearchJSON(ctx1, "items[?active].name", []byte(`{"items":[{"name":"a","active":true},{"name":"b","active":false}]}`))
	if err != nil || !jmespath.Equal(gotJSON, []any{"a"}) {
		t.Fatalf("SearchJSON = (%#v, %v), want ([a], nil)", gotJSON, err)
	}

	expr, err := laraveljmespath.Compile(ctx1, "foo.bar")
	if err != nil || expr.Source() != "foo.bar" {
		t.Fatalf("Compile = (%v, %v)", expr, err)
	}
	if laraveljmespath.RuntimeFrom(ctx1).CacheLen() == 0 {
		t.Error("expected Runtime cache to hold compiled expressions")
	}

	var dbg bytes.Buffer
	dbgRes, err := laraveljmespath.From(ctx1).Debug(&dbg, "a.b", map[string]any{"a": map[string]any{"b": 7}})
	if err != nil || !jmespath.Equal(dbgRes, 7) || !strings.Contains(dbg.String(), "Tokens") {
		t.Fatalf("Debug = (%#v, %v), out=%q", dbgRes, err, dbg.String())
	}

	// IsValid must not pollute the runtime cache.
	beforeCache := laraveljmespath.RuntimeFrom(ctx1).CacheLen()
	if !laraveljmespath.IsValid(ctx1, "unique_probe_expr_123") {
		t.Error("expected IsValid to accept valid expression")
	}
	if laraveljmespath.IsValid(ctx1, "foo[") {
		t.Error("expected IsValid to reject invalid syntax")
	}
	if afterCache := laraveljmespath.RuntimeFrom(ctx1).CacheLen(); afterCache != beforeCache {
		t.Errorf("IsValid mutated cache length from %d to %d", beforeCache, afterCache)
	}

	// Zero-value Package in app2 must not see app1's custom function or scope.
	ctx2 := app2.Context()
	if _, err := laraveljmespath.Search(ctx2, "upper('a')", nil); !errors.Is(err, jmespath.ErrUnknownFunction) {
		t.Fatalf("app2 unexpectedly saw app1 custom function: %v", err)
	}
	if _, err := laraveljmespath.Search(ctx2, "$env", nil); !errors.Is(err, jmespath.ErrUndefinedVariable) {
		t.Fatalf("app2 unexpectedly saw app1 scope: %v", err)
	}
}

func TestPackageReadsEnvAndFailsClosed(t *testing.T) {
	t.Parallel()

	app := laraveltest.New(t, laravel.Options{
		Env: config.NewEnv(map[string]string{
			"APP_ENV":                       "testing",
			"APP_KEY":                       "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
			"JMESPATH_MAX_EXPRESSION_BYTES": "128",
			"JMESPATH_MAX_TOKENS":           "64",
			"JMESPATH_MAX_DEPTH":            "12",
			"JMESPATH_MAX_STEPS":            "500",
			"JMESPATH_MAX_OUTPUT_ELEMENTS":  "100",
			"JMESPATH_MAX_OUTPUT_BYTES":     "2048",
			"JMESPATH_MAX_INPUT_BYTES":      "4096",
			"JMESPATH_MAX_INPUT_ELEMENTS":   "256",
			"JMESPATH_CACHE_SIZE":           "0",
			"JMESPATH_CACHE_BYTES":          "8192",
			"JMESPATH_VALIDATION_MESSAGE":   ":attribute is invalid.",
		}),
		Packages: []laravel.Package{laraveljmespath.New()},
	})

	cfg := laraveljmespath.ConfigFrom(app.Context())
	if cfg.Limits.MaxExpressionBytes != 128 ||
		cfg.Limits.MaxTokens != 64 ||
		cfg.Limits.MaxDepth != 12 ||
		cfg.Limits.MaxSteps != 500 ||
		cfg.Limits.MaxOutputElements != 100 ||
		cfg.Limits.MaxOutputBytes != 2048 ||
		cfg.Limits.MaxInputBytes != 4096 ||
		cfg.Limits.MaxInputElements != 256 ||
		cfg.Limits.MaxCacheEntries != 0 ||
		cfg.Limits.MaxCacheBytes != 8192 ||
		cfg.Message != ":attribute is invalid." {
		t.Fatalf("unexpected env config: %+v", cfg)
	}
	if strings.Contains(cfg.String(), "secret") {
		t.Fatalf("unexpected String(): %s", cfg.String())
	}

	// Register(nil) fails closed.
	if err := (&laraveljmespath.Package{}).Register(nil); err == nil {
		t.Fatal("expected Register(nil) to fail")
	}

	// Invalid env vars fail closed during app construction.
	if _, err := laravel.New(laravel.Options{
		Env: config.NewEnv(map[string]string{
			"APP_ENV":            "testing",
			"APP_KEY":            "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
			"JMESPATH_MAX_DEPTH": "not-an-int",
		}),
		Packages: []laravel.Package{laraveljmespath.New()},
	}); err == nil {
		t.Fatal("expected invalid JMESPATH_MAX_DEPTH to fail startup")
	}
	if _, err := laravel.New(laravel.Options{
		Env: config.NewEnv(map[string]string{
			"APP_ENV":             "testing",
			"APP_KEY":             "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
			"JMESPATH_CACHE_SIZE": "-1",
		}),
		Packages: []laravel.Package{laraveljmespath.New()},
	}); err == nil {
		t.Fatal("expected negative JMESPATH_CACHE_SIZE to fail startup")
	}

	// Invalid Go config fails closed.
	if _, err := laravel.New(laravel.Options{
		Config: laraveltest.Config(),
		Packages: []laravel.Package{laraveljmespath.New(func(cfg *laraveljmespath.Config) {
			cfg.Message = "   "
		})},
	}); err == nil {
		t.Fatal("expected blank validation message to fail startup")
	}
	if _, err := laravel.New(laravel.Options{
		Config: laraveltest.Config(),
		Packages: []laravel.Package{laraveljmespath.New(func(cfg *laraveljmespath.Config) {
			cfg.Functions = map[string]jmespath.CustomFunc{"123bad": func([]any) (any, error) { return nil, nil }}
		})},
	}); err == nil {
		t.Fatal("expected invalid custom function name to fail startup")
	}
}

func TestHTTPValidationRuleAndQueryExecution(t *testing.T) {
	t.Parallel()

	payload := []byte(`{"users":[{"name":"Ada","role":"admin"},{"name":"Grace","role":"user"}]}`)

	app := laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{
			laraveljmespath.New(func(cfg *laraveljmespath.Config) {
				cfg.Limits.MaxDepth = 8
			}),
		},
		Routes: laravel.Routes{
			API: func(route *routing.Router, _ *config.Config) {
				route.Post("/query", func(r *web.Request) *web.Response {
					var form queryForm
					if err := r.ValidateInto(&form); err != nil {
						return web.Fail(err)
					}
					result, err := laraveljmespath.SearchJSON(r, form.Query, payload)
					if err != nil {
						return web.Abort(http.StatusBadRequest)
					}
					return web.JSON(map[string]any{"result": result})
				})
			},
		},
	})

	// Valid query succeeds and returns expected projection.
	res := app.PostJSON("/api/query", map[string]any{"query": "users[?role == 'admin'].name"})
	res.AssertStatus(http.StatusOK)
	var body struct {
		Result []string `json:"result"`
	}
	if err := json.Unmarshal([]byte(res.Body), &body); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if len(body.Result) != 1 || body.Result[0] != "Ada" {
		t.Fatalf("unexpected query result: %+v", body.Result)
	}

	// Invalid syntax fails validation with 422 without echoing raw query.
	bad := app.PostJSON("/api/query", map[string]any{"query": "users[?role =="})
	bad.AssertStatus(http.StatusUnprocessableEntity)
	if strings.Contains(bad.Body, "users[?role ==") {
		t.Fatalf("validation response leaked raw untrusted query: %s", bad.Body)
	}

	// Query exceeding MaxDepth also fails validation with 422.
	deep := app.PostJSON("/api/query", map[string]any{"query": strings.Repeat("(", 20) + "a" + strings.Repeat(")", 20)})
	deep.AssertStatus(http.StatusUnprocessableEntity)
}

func TestValidationRuleEdgeCases(t *testing.T) {
	t.Parallel()

	rt, err := jmespath.NewRuntime(jmespath.WithMaxDepth(4), jmespath.WithMaxExpressionBytes(16))
	if err != nil {
		t.Fatal(err)
	}

	type customString string
	r := laraveljmespath.Rule().WithRuntime(rt).Message(":attribute bad query")

	if err := r.Validate(context.Background(), validation.Field{Path: "q", Present: false}); err != nil {
		t.Errorf("absent field failed: %v", err)
	}
	if err := r.Validate(context.Background(), validation.Field{Path: "q", Present: true, Value: nil}); err != nil {
		t.Errorf("nil field failed: %v", err)
	}
	if err := r.Validate(context.Background(), validation.Field{Path: "q", Present: true, Value: "   "}); err != nil {
		t.Errorf("in-limit optional blank field failed: %v", err)
	}
	if err := r.Validate(context.Background(), validation.Field{Path: "q", Present: true, Value: strings.Repeat(" ", 17)}); err == nil {
		t.Error("over-limit all-whitespace field unexpectedly passed")
	}
	// Cyclic Go pointer chain must fail cleanly without hanging.
	type selfPtr *selfPtr
	var cyclic selfPtr
	cyclic = &cyclic
	if err := r.Validate(context.Background(), validation.Field{Path: "q", Present: true, Value: cyclic}); err == nil {
		t.Error("cyclic pointer value unexpectedly passed")
	}
	var nilPtr *string
	if err := r.Validate(context.Background(), validation.Field{Path: "q", Present: true, Value: nilPtr}); err != nil {
		t.Errorf("nil pointer failed: %v", err)
	}
	if err := r.Validate(context.Background(), validation.Field{Path: "q", Present: true, Value: customString("foo.bar")}); err != nil {
		t.Errorf("valid defined string failed: %v", err)
	}
	if err := r.Validate(context.Background(), validation.Field{Path: "q", Present: true, Value: 42}); err == nil {
		t.Error("non-string value unexpectedly passed")
	}
	if err := r.Validate(context.Background(), validation.Field{Path: "q", Present: true, Value: "foo["}); err == nil {
		t.Error("invalid syntax unexpectedly passed")
	}
	if rt.CacheLen() != 0 {
		t.Errorf("validation rule polluted runtime cache: len=%d", rt.CacheLen())
	}
}
