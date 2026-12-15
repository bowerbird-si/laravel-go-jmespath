package jmespath_test

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/bowerbird-si/laravel-go-jmespath"
)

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

func TestCookbookWebhookRules(t *testing.T) {
	rules, err := compileRules(map[string]string{
		"high-value": "event == 'order.paid' && amount >= `100`",
	})
	if err != nil {
		t.Fatal(err)
	}
	ok, err := matchRule(context.Background(), rules[0], map[string]any{
		"event":  "order.paid",
		"amount": 250,
	})
	if err != nil || !ok {
		t.Fatalf("matchRule = (%v, %v), want (true, nil)", ok, err)
	}
}

func TestCookbookLetCrossReference(t *testing.T) {
	payload := []byte(`{
		"tenant": "acme",
		"orders": [
			{"id": "ord-1", "total": 120},
			{"id": "ord-2", "total": 45}
		]
	}`)

	result, err := jmespath.SearchJSON(
		`let $tenant = tenant in orders[?total >= `+"`100`"+`].{tenant: $tenant, id: id}`,
		payload,
	)
	if err != nil {
		t.Fatal(err)
	}
	want := []any{map[string]any{"tenant": "acme", "id": "ord-1"}}
	if !jmespath.Equal(result, want) {
		t.Fatalf("got %#v, want %#v", result, want)
	}
}

func TestCookbookCustomFunctionAndDebug(t *testing.T) {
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
		t.Fatal(err)
	}

	var trace bytes.Buffer
	result, err := rt.Debug(&trace, "cents_to_eur(amount)", map[string]any{"amount": int64(2550)})
	if err != nil || !jmespath.Equal(result, 25.5) {
		t.Fatalf("got (%#v, %v), want (25.5, nil)", result, err)
	}
	if !strings.Contains(trace.String(), "Result") {
		t.Fatalf("missing Result section in trace:\n%s", trace.String())
	}
}
