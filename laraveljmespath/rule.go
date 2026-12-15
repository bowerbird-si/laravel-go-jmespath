package laraveljmespath

import (
	"context"
	"reflect"
	"strings"

	"go.laravel.com/validation"

	"github.com/bowerbird-si/laravel-go-jmespath"
)

// ValidationRule validates that a string (or defined string type) field
// contains a syntactically valid JMESPath expression within the configured
// resource limits.
//
// Attach it to form fields in your form's Rules method:
//
//	type FilterForm struct {
//		Query string `json:"query"`
//	}
//
//	func (f *FilterForm) Rules() validation.Rules {
//		return validation.For(f,
//			rule.Field(&f.Query, rule.Required, laraveljmespath.Rule()),
//		)
//	}
type ValidationRule struct {
	message string
	runtime *jmespath.Runtime
}

// Rule returns a [ValidationRule] that validates JMESPath expressions against
// the application's registered [Package] service. Use [ValidationRule.WithRuntime]
// to validate against an explicit [*jmespath.Runtime] outside a registered [Package].
func Rule() ValidationRule {
	return ValidationRule{}
}

// Message overrides the validation failure message template for this field.
// Supports :attribute (for example ":attribute is not a valid query.").
func (r ValidationRule) Message(message string) ValidationRule {
	r.message = message
	return r
}

// WithRuntime validates expressions against rt instead of resolving the
// application's [*Service] from ctx.
func (r ValidationRule) WithRuntime(rt *jmespath.Runtime) ValidationRule {
	r.runtime = rt
	return r
}

// Validate checks that field carries a valid JMESPath expression string (or
// defined string type). Missing, nil, or blank string values are skipped unless
// paired with rule.Required; non-string values fail validation. Validation
// failures use only the configured message template without echoing untrusted
// input or internal limits.
func (r ValidationRule) Validate(ctx context.Context, field validation.Field) error {
	if !field.Present || field.Value == nil {
		return nil
	}

	msg := r.message
	var rt *jmespath.Runtime
	if r.runtime != nil {
		rt = r.runtime
		if msg == "" {
			msg = DefaultValidationMessage
		}
	} else {
		svc := From(ctx)
		rt = svc.runtime
		if msg == "" {
			msg = svc.message
		}
	}

	text, isNil, ok := extractStringValue(field.Value)
	if isNil {
		return nil
	}
	if !ok {
		return field.Fail(msg)
	}
	if len(text) > rt.Limits().MaxExpressionBytes {
		return field.Fail(msg)
	}
	if strings.TrimSpace(text) == "" {
		return nil
	}
	if _, err := jmespath.Compile(text, jmespath.WithLimits(rt.Limits())); err != nil {
		return field.Fail(msg)
	}
	return nil
}

const maxPointerIndirections = 16

func extractStringValue(v any) (text string, isNil bool, ok bool) {
	if v == nil {
		return "", true, false
	}
	if s, isStr := v.(string); isStr {
		return s, false, true
	}
	rv := reflect.ValueOf(v)
	for hops := 0; rv.Kind() == reflect.Pointer; hops++ {
		if hops >= maxPointerIndirections {
			return "", false, false
		}
		if rv.IsNil() {
			return "", true, false
		}
		rv = rv.Elem()
	}
	if rv.Kind() == reflect.String {
		return rv.String(), false, true
	}
	return "", false, false
}
