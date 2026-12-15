package laraveljmespath_test

import (
	"fmt"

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

func ExampleNew() {
	opts := laravel.Options{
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
	fmt.Println(len(opts.Packages))
	// Output: 1
}
