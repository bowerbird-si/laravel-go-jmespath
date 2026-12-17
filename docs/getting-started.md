# Getting started

Install `laravel-go-jmespath`, evaluate your first JMESPath query against JSON data, and wire the `laraveljmespath` package into a Laravel for Go application.

## Prerequisites

- Go 1.27 or newer.
- Laravel for Go (`go.laravel.com` v0.4.0) if you use the `laraveljmespath` adapter (64-bit targets; the root `jmespath` package uses only the Go standard library and also builds on 32-bit `GOARCH=386`, whereas `go.laravel.com` v0.4.0's pagination package requires 64-bit `int`).

## Install

```shellscript
go get github.com/bowerbird-si/laravel-go-jmespath
```

## Evaluate a query with the core package

Use `jmespath.Search` for one-off queries or `jmespath.Compile` / `jmespath.NewRuntime` when reusing expressions across requests:

```go
package main

import (
	"fmt"
	"log"

	"github.com/bowerbird-si/laravel-go-jmespath"
)

func main() {
	data := map[string]any{
		"foo": map[string]any{
			"bar": map[string]any{"baz": 1},
			"bam": map[string]any{"baz": 2},
			"boo": map[string]any{"baz": 3},
		},
	}

	result, err := jmespath.Search("sort(foo.*.baz)", data)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(result)
	// Output: [1 2 3]
}
```

To search raw JSON bytes directly while enforcing input size and nesting limits, use `jmespath.SearchJSON`:

```go
payload := []byte(`{"items":[{"name":"alpha","active":true},{"name":"beta","active":false}]}`)
result, err := jmespath.SearchJSON("items[?active].name", payload)
```

## Wire into Laravel for Go

Register `laraveljmespath.New()` in `laravel.Options.Packages` to install an application-scoped `*laraveljmespath.Service`, validate incoming query fields with `laraveljmespath.Rule()`, and evaluate queries with request cancellation:

```go
package main

import (
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"github.com/bowerbird-si/laravel-go-jmespath/laraveljmespath"
)

type searchRequest struct {
	Query string `json:"query"`
}

func (f *searchRequest) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Query, rule.Required, laraveljmespath.Rule()),
	)
}

func appOptions() laravel.Options {
	return laravel.Options{
		Packages: []laravel.Package{
			laraveljmespath.New(func(cfg *laraveljmespath.Config) {
				cfg.Limits.MaxDepth = 32
				cfg.Limits.MaxSteps = 50000
			}),
		},
		Routes: laravel.Routes{
			API: func(route *routing.Router, _ *config.Config) {
				route.Post("/search", func(r *web.Request) *web.Response {
					var form searchRequest
					if err := r.ValidateInto(&form); err != nil {
						return web.Fail(err)
					}
					payload := []byte(`{"items":[{"name":"alpha","active":true}]}`)
					result, err := laraveljmespath.SearchJSON(r, form.Query, payload)
					if err != nil {
						return web.Abort(400)
					}
					return web.JSON(map[string]any{"result": result})
				})
			},
		},
	}
}
```

The same examples are compiled and tested in [`example_test.go`](../example_test.go) and [`laraveljmespath/example_test.go`](../laraveljmespath/example_test.go).

## Next

- [Expressions and functions](expressions-and-functions.md) for JMESPath syntax, `let` bindings, and the 26 built-ins.
- [Configuration](configuration.md) for `Limits`, `Runtime` caching, custom functions, and `JMESPATH_*` environment variables.
- [Security](security.md) before evaluating user-supplied queries.
