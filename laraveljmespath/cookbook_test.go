package laraveljmespath_test

import (
	"errors"
	"net/http"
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

func TestCookbookReportQueryRoute(t *testing.T) {
	t.Parallel()

	payload := []byte(`{"regions":[{"name":"eu","revenue":420},{"name":"us","revenue":910}]}`)
	app := laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{
			laraveljmespath.New(func(cfg *laraveljmespath.Config) {
				cfg.Limits.MaxSteps = 500
				cfg.Limits.MaxDepth = 16
			}),
		},
		Routes: laravel.Routes{
			API: func(route *routing.Router, _ *config.Config) {
				registerReportRoute(route, payload)
			},
		},
	})

	res := app.PostJSON("/api/reports/query", map[string]any{
		"query": "regions[?revenue >= `500`].name",
	})
	res.AssertStatus(http.StatusOK)
	res.AssertJSONPath("data.0", "us")
}
