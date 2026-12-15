# Cookbook

End-to-end recipes for validating user-supplied JMESPath filters in HTTP APIs, pre-compiling webhook rules, binding lexical variables, adding custom functions, and inspecting queries with `Debug`.

All recipes below are backed by compiled and executed tests in [`cookbook_test.go`](../cookbook_test.go) and [`laraveljmespath/cookbook_test.go`](../laraveljmespath/cookbook_test.go).

## Recipe 1: Validate and execute user-supplied API queries

**Goal:** Accept a JMESPath expression in an HTTP JSON request, validate its syntax and depth before execution, and return either the extracted JSON data or a safe error status without leaking internal details.

**Setup:** Register `laraveljmespath.New(...)` with tightened limits for untrusted callers.

**Complete code:**

```go
type reportQueryForm struct {
	Query string `json:"query"`
}

func (f *reportQueryForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Query, rule.Required, laraveljmespath.Rule()),
	)
}

func registerReportRoute(route *routing.Router, payload []byte) {
	route.Post("/reports/query", func(r *web.Request) *web.Response {
		var form reportQueryForm
		if err := r.ValidateInto(&form); err != nil {
			return web.Fail(err)
		}
		result, err := laraveljmespath.SearchJSON(r, form.Query, payload)
		if err != nil {
			if errors.Is(err, jmespath.ErrLimitExceeded) {
				return web.Abort(http.StatusRequestEntityTooLarge)
			}
			return web.Abort(http.StatusBadRequest)
		}
		return web.JSON(map[string]any{"data": result})
	})
}
```

**How it works and pitfalls:** `laraveljmespath.Rule()` validates syntax and compile limits without inserting untrusted queries into the application runtime's cache. Note that the subsequent `laraveljmespath.SearchJSON` call executes on the application runtime and can admit valid in-budget queries into its bounded LRU cache; if a service executes exclusively one-off untrusted user queries, set `cfg.Limits.MaxCacheEntries = 0` (or `JMESPATH_CACHE_SIZE=0`). Passing `r` as the context lets client disconnects cancel JSON decoding and query evaluation.

## Recipe 2: Pre-compile webhook routing rules and run concurrently

**Goal:** Compile a fixed set of JMESPath predicates once at startup and share the immutable compiled expressions safely across concurrent goroutines.

**Setup:** Import `github.com/bowerbird-si/laravel-go-jmespath` (stdlib only).

**Complete code:**

```go
type routingRule struct {
	Name string
	Expr *jmespath.Expression
}

func compileRules(specs map[string]string) ([]routingRule, error) {
	rules := make([]routingRule, 0, len(specs))
	for name, query := range specs {
		expr, err := jmespath.Compile(query)
		if err != nil {
			return nil, fmt.Errorf("rule %s: %w", name, err)
		}
		rules = append(rules, routingRule{Name: name, Expr: expr})
	}
	return rules, nil
}

func matchRule(ctx context.Context, rule routingRule, event map[string]any) (bool, error) {
	val, err := rule.Expr.SearchContext(ctx, event)
	if err != nil {
		return false, err
	}
	return jmespath.IsTruthy(val), nil
}
```

**How it works and pitfalls:** `*jmespath.Expression` is immutable after compilation and safe for concurrent calls to `Search` and `SearchContext`. Use `jmespath.IsTruthy` instead of a Go type assertion to `bool` so expressions returning non-empty slices, maps, or numbers match JMESPath filter semantics.

## Recipe 3: Cross-reference parent and child fields with JEP-18 `let`

**Goal:** Combine an outer field with each element of a nested array without reshaping the input document first.

**Complete code:**

```go
payload := []byte(`{
	"tenant": "acme",
	"orders": [
		{"id": "ord-1", "total": 120},
		{"id": "ord-2", "total": 45}
	]
}`)

result, err := jmespath.SearchJSON(
	`let $tenant = tenant in orders[?total >= ` + "`100`" + `].{tenant: $tenant, id: id}`,
	payload,
)
// Result: [{"id":"ord-1","tenant":"acme"}]
```

**How it works and pitfalls:** Bindings in a `let` clause evaluate against the outer scope before entering the body, so sibling bindings in one `let` cannot reference each other. If you also pass `jmespath.WithScope(...)`, inner `let` bindings shadow outer variables cleanly and restore them after the `let` body exits.

## Recipe 4: Register a custom function and inspect queries with `Debug`

**Goal:** Add a domain-specific function to a `Runtime` and print tokens, AST, input, result, and timing while developing complex queries.

**Complete code:**

```go
rt, err := jmespath.NewRuntime(
	jmespath.WithFunction("cents_to_eur", func(args []any) (any, error) {
		if len(args) != 1 {
			return nil, &jmespath.Error{Kind: jmespath.ErrInvalidArity, Message: "cents_to_eur expects 1 argument", Position: -1}
		}
		n, ok := args[0].(int64)
		if !ok {
			return nil, &jmespath.Error{Kind: jmespath.ErrInvalidType, Message: "cents_to_eur expects integer cents", Position: -1}
		}
		return float64(n) / 100.0, nil
	}),
)
if err != nil {
	return err
}

var trace bytes.Buffer
result, err := rt.Debug(&trace, "cents_to_eur(amount)", map[string]any{"amount": int64(2550)})
// result == 25.5
```

**How it works and pitfalls:** Custom function names must be valid JMESPath identifiers (`[A-Za-z_][A-Za-z0-9_]*`). Return `*jmespath.Error` with `ErrInvalidArity` or `ErrInvalidType` so callers can match errors consistently with built-in functions. Avoid writing `Debug` output containing sensitive document payloads to production logs.
