package jmespath

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"testing"
)

func requireLimit(t *testing.T, err, kind error) {
	t.Helper()
	if !errors.Is(err, kind) || !errors.Is(err, ErrLimitExceeded) {
		t.Fatalf("got %v, want %v matching ErrLimitExceeded", err, kind)
	}
}

func TestCompileLimits(t *testing.T) {
	_, err := Compile(strings.Repeat("x", 65537))
	requireLimit(t, err, ErrExpressionTooLong)
	_, err = Tokenize("a.b", WithMaxTokens(3))
	requireLimit(t, err, ErrTokenLimitExceeded)
	if _, err := Tokenize("a.b", WithMaxTokens(4)); err != nil {
		t.Fatal(err)
	}
	for name, query := range map[string]string{
		"parentheses":            strings.Repeat("(", 90) + "@" + strings.Repeat(")", 90),
		"not":                    strings.Repeat("!", 90) + "@",
		"filter":                 strings.Repeat("[?", 90) + "@" + strings.Repeat("]", 90),
		"let body":               strings.Repeat("let $a = @ in ", 90) + "$a",
		"let binding":            strings.Repeat("let $a = ", 90) + "@" + strings.Repeat(" in $a", 90),
		"JSON literal":           "`" + strings.Repeat("[", 90) + "0" + strings.Repeat("]", 90) + "`",
		"left associative chain": strings.Repeat("a.", 90) + "b",
		"projected hash":         strings.Repeat("* . {x:", 90) + "@" + strings.Repeat("}", 90),
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Compile(query)
			requireLimit(t, err, ErrDepthLimitExceeded)
		})
	}
	_, err = Compile("field.\n. " + strings.Repeat("private", 500))
	var structured *Error
	if !errors.Is(err, ErrSyntax) || !errors.As(err, &structured) ||
		structured.Position != 7 || strings.Contains(err.Error(), "private") {
		t.Fatalf("unexpected syntax error: %#v", err)
	}
}

func TestLimitConfiguration(t *testing.T) {
	if limits := DefaultLimits(); limits != (Limits{
		MaxExpressionBytes: 65536,
		MaxTokens:          4096,
		MaxDepth:           64,
		MaxSteps:           100000,
		MaxOutputElements:  65536,
		MaxOutputBytes:     4 << 20,
		MaxInputBytes:      16 << 20,
		MaxInputElements:   65536,
		MaxCacheEntries:    1024,
		MaxCacheBytes:      4 << 20,
	}) {
		t.Fatalf("unexpected defaults: %#v", limits)
	}
	for _, opt := range []Option{
		WithLimits(Limits{}), WithMaxDepth(0), WithMaxSteps(-1), WithMaxExpressionBytes(0),
		WithMaxTokens(-1), WithMaxInputBytes(0), WithMaxInputElements(0), WithMaxOutputElements(0),
		WithMaxOutputBytes(-1), WithCacheSize(-1), WithMaxCacheBytes(-1), WithFunction("bad-name", nil),
		WithScope(map[string]any{"$bad": 1}), nil,
	} {
		if _, err := NewRuntime(opt); !errors.Is(err, ErrInvalidValue) {
			t.Fatalf("unexpected option validation error: %v", err)
		}
	}
	compiled, err := Compile("((@))")
	if err != nil {
		t.Fatal(err)
	}
	_, err = compiled.Search(1, WithMaxDepth(2))
	requireLimit(t, err, ErrDepthLimitExceeded)
}

func TestSliceLimitsAndExtremeIndices(t *testing.T) {
	for _, tc := range []struct {
		query string
		want  any
	}{
		{"[-9223372036854775808:9223372036854775807]", []int{1, 2, 3}},
		{"[9223372036854775807:-9223372036854775808:-1]", []int{3, 2, 1}},
		{"[::-9223372036854775808]", []int{3}},
		{"[::9223372036854775807]", []int{1}},
		{"[-9223372036854775808]", nil},
		{"[9223372036854775807]", nil},
	} {
		got, err := Search(tc.query, []int{1, 2, 3})
		if err != nil || !Equal(got, tc.want) {
			t.Errorf("%s: %v, %v", tc.query, got, err)
		}
	}
	zero, negative := 0, -2
	if _, err := Slice([]int{1}, nil, nil, &zero); !errors.Is(err, ErrInvalidValue) {
		t.Fatal(err)
	}
	if got, err := Slice("á🦉bc", nil, nil, &negative); got != "c🦉" || err != nil {
		t.Fatalf("rune slice: %v, %v", got, err)
	}
	if _, err := Slice(map[string]int{"a": 1}, nil, nil, nil); !errors.Is(err, ErrInvalidType) {
		t.Fatalf("expected ErrInvalidType for Slice on object, got %v", err)
	}
	if got, err := Search("s[::-1]", map[string]string{"s": "á🦉b"}); got != nil || err != nil {
		t.Fatalf("string expression slice should return nil, got %v, %v", got, err)
	}
	_, err := Search("[:]", make([]int, 10000), WithMaxOutputElements(10))
	requireLimit(t, err, ErrOutputLimitExceeded)
	_, err = Search("reverse(@)", strings.Repeat("é", 100), WithMaxOutputBytes(10))
	requireLimit(t, err, ErrOutputLimitExceeded)
}

func TestEvaluationLimits(t *testing.T) {
	for _, tc := range []struct {
		query string
		data  any
		opt   Option
		kind  error
	}{
		{"[*]", make([]int, 300), WithMaxSteps(10), ErrStepLimitExceeded},
		{"[a,b,c]", true, WithMaxOutputElements(2), ErrOutputLimitExceeded},
		{"join('-', @)", []string{"abc", "def", "ghi"}, WithMaxOutputBytes(8), ErrOutputLimitExceeded},
		{"to_string(@)", map[string]string{"x": strings.Repeat("x", 100)}, WithMaxOutputBytes(30), ErrOutputLimitExceeded},
		{"reverse(@)", "é🦉ñ", WithMaxOutputBytes(4), ErrOutputLimitExceeded},
		{"@", []int{1, 2, 3}, WithMaxOutputElements(2), ErrOutputLimitExceeded},
		{"@", "\n\n\n", WithMaxOutputBytes(5), ErrOutputLimitExceeded},
		{"sort(@)", []int{9, 8, 7, 6, 5, 4, 3, 2}, WithMaxSteps(19), ErrStepLimitExceeded},
		{"map(&@, @)", make([]int, 200), WithMaxSteps(240), ErrStepLimitExceeded},
	} {
		t.Run(tc.query, func(t *testing.T) {
			_, err := Search(tc.query, tc.data, tc.opt)
			requireLimit(t, err, tc.kind)
		})
	}
}

func TestLetDAGAmplification(t *testing.T) {
	var source strings.Builder
	source.WriteString("let $x0 = @ in ")
	for i := 1; i <= 20; i++ {
		fmt.Fprintf(&source, "let $x%d = [$x%d,$x%d] in ", i, i-1, i-1)
	}
	for _, tc := range []struct {
		body string
		opt  Option
		kind error
	}{
		{"to_string($x20)", WithMaxOutputBytes(1024), ErrOutputLimitExceeded},
		{"$x20 == $x20", WithMaxSteps(1000), ErrStepLimitExceeded},
		{"$x20[]", WithMaxOutputElements(100), ErrOutputLimitExceeded},
		{"[$x20, $x20]", WithMaxOutputElements(100), ErrOutputLimitExceeded},
	} {
		_, err := Search(source.String()+tc.body, int64(1), tc.opt)
		requireLimit(t, err, tc.kind)
	}
}

func TestCyclicAndNonFiniteData(t *testing.T) {
	obj := make(map[string]any)
	obj["self"] = obj
	list := make([]any, 1)
	list[0] = list
	for _, v := range []any{obj, list} {
		for _, query := range []string{"@", "to_string(@)", "@ == @"} {
			_, err := Search(query, v, WithMaxDepth(12))
			requireLimit(t, err, ErrDepthLimitExceeded)
		}
		if Equal(v, v) {
			t.Fatal("cycle compared equal")
		}
	}
	for _, v := range []any{math.NaN(), math.Inf(1), math.Inf(-1), float32(math.Inf(1)), json.Number("1e400")} {
		if _, err := TypeOf(v); !errors.Is(err, ErrInvalidType) {
			t.Errorf("TypeOf(%v): %v", v, err)
		}
		if got, err := Search("to_number(@)", v); got != nil || err != nil {
			t.Errorf("to_number(%v): %v, %v", v, got, err)
		}
		if _, err := Search("sort(@)", []any{v}); !errors.Is(err, ErrInvalidType) {
			t.Errorf("sort(%v): %v", v, err)
		}
	}
	for _, v := range []any{struct{}{}, make(chan int), func() {}, map[int]string{}} {
		if _, err := TypeOf(v); !errors.Is(err, ErrInvalidType) {
			t.Errorf("TypeOf(%T): %v", v, err)
		}
	}
}

func TestContextCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	calls := 0
	_, err := SearchContext(ctx, "[*].tick(@)", make([]int, 2000),
		WithFunction("tick", func(args []any) (any, error) {
			calls++
			if calls == 10 {
				cancel()
			}
			return args[0], nil
		}))
	if calls < 10 || calls >= 266 || !errors.Is(err, context.Canceled) {
		t.Fatalf("calls=%d, err=%v", calls, err)
	}
	if _, err := SearchJSONContext(ctx, "@", []byte("null")); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	compiled, err := Compile("@")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := compiled.SearchContext(ctx, nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestCustomReferenceSharesBudget(t *testing.T) {
	opt := WithFunction("repeat", func(args []any) (any, error) {
		ref := args[0].(*ExpRef)
		for range 200 {
			if _, err := ref.Evaluate(args[1]); err != nil {
				return nil, err
			}
		}
		return nil, nil
	})
	_, err := Search("repeat(&@, @)", true, opt, WithMaxSteps(40))
	requireLimit(t, err, ErrStepLimitExceeded)
}

func TestSearchJSONLimitsAndSyntax(t *testing.T) {
	_, err := SearchJSON("@", []byte(`"toolong"`), WithMaxInputBytes(3))
	requireLimit(t, err, ErrInputTooLarge)
	_, err = SearchJSON("length(@)", []byte(`[[[[]]]]`), WithMaxDepth(3))
	requireLimit(t, err, ErrDepthLimitExceeded)
	for _, raw := range []string{`{"x":"[[[["}[]`, `{"a":1,}`, `[1,2`, "null\v", "[\"\xff\"]"} {
		if _, err := SearchJSON("@", []byte(raw)); !errors.Is(err, ErrSyntax) {
			t.Errorf("%q: %v", raw, err)
		}
	}
	if _, err := SearchJSON("@", []byte("1e400")); !errors.Is(err, ErrInvalidValue) {
		t.Fatal(err)
	}
	got, err := SearchJSON("x", []byte(`{"x":"[[[["}`), WithMaxDepth(1))
	if got != "[[[[" || err != nil {
		t.Fatalf("string delimiters: %v, %v", got, err)
	}
	// Shallow wide document just over MaxInputElements fails even when selecting a scalar.
	_, err = SearchJSON("[0]", []byte(`[1,2,3,4,5,6]`), WithMaxInputElements(5))
	requireLimit(t, err, ErrInputTooLarge)
	// Overlength expression is rejected before decoding JSON.
	_, err = SearchJSON(strings.Repeat("a", 20), []byte(`{"invalid":`), WithMaxExpressionBytes(10))
	requireLimit(t, err, ErrExpressionTooLong)
	// Unpaired UTF-16 surrogates are rejected consistently across identifiers, backtick literals, and SearchJSON.
	for _, expr := range []string{
		`"\uD800"`,
		"`\"\\uD800\"`",
		"`{\"\\uD800\":\"bad\"}`",
		"`\"\\uDC00\"`",
	} {
		if _, err := Compile(expr); !errors.Is(err, ErrSyntax) {
			t.Errorf("Compile(%s) = %v, want ErrSyntax", expr, err)
		}
	}
	for _, raw := range []string{`{"\uD800":1}`, `{"a":"\uD800"}`, `["\uDC00"]`} {
		if _, err := SearchJSON("@", []byte(raw)); !errors.Is(err, ErrSyntax) {
			t.Errorf("SearchJSON(%s) = %v, want ErrSyntax", raw, err)
		}
	}
	// Valid surrogate pair still decodes cleanly in all three contexts.
	if got, err := SearchJSON(`"\uD83D\uDE00"`, []byte(`{"\uD83D\uDE00":"\uD83D\uDE00"}`)); err != nil || got != "😀" {
		t.Fatalf("valid surrogate pair: got %#v, %v", got, err)
	}
	// Cancellation during streaming JSON decoding stops work cleanly.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	bigArray := "[" + strings.Repeat("1,", 1000) + "1]"
	if _, err := SearchJSONContext(ctx, "[0]", []byte(bigArray)); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled during JSON decode, got %v", err)
	}
	// Mid-decode cancellation using a context that cancels after initial entry check.
	midCtx := &countdownContext{Context: context.Background(), remaining: 2}
	if _, err := decodeJSON(midCtx, []byte(bigArray), 16, 10000); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected mid-decode context.Canceled, got %v", err)
	}
}

type countdownContext struct {
	context.Context
	remaining int
}

func (c *countdownContext) Err() error {
	if c.remaining > 0 {
		c.remaining--
		return nil
	}
	return context.Canceled
}

func TestForeignExpRefRebindsBudgetAndIsConcurrencySafe(t *testing.T) {
	// Capture an ExpRef in an outer call with generous limits and a lexical scope.
	val, err := Search("let $tag = 'ok' in &[name, $tag]", nil, WithMaxSteps(10000))
	if err != nil {
		t.Fatal(err)
	}
	ref, ok := val.(*ExpRef)
	if !ok {
		t.Fatalf("expected *ExpRef, got %T", val)
	}

	items := make([]map[string]any, 40)
	for i := range items {
		items[i] = map[string]any{"name": "item"}
	}

	// Passing the foreign ref into a second evaluation with tighter limits must
	// enforce the second call's limits inside the reference body (not only in
	// map's initial array-length charge).
	heavyRefVal, err := Search("&[name, name, name, name, name, name, name, name]", nil, WithMaxSteps(10000))
	if err != nil {
		t.Fatal(err)
	}
	heavyRef := heavyRefVal.(*ExpRef)
	_, err = Search("map($f, @)", items[:2], WithScope(map[string]any{"f": heavyRef}), WithMaxSteps(18))
	requireLimit(t, err, ErrStepLimitExceeded)

	// CustomFunc receiving nested *ExpRef values (inside arrays or objects) must
	// execute them under the active evaluation's budget, not the foreign ref's.
	invokeNested := func(args []any) (any, error) {
		box := args[0].(map[string]any)
		list := box["fns"].([]any)
		fn := list[0].(*ExpRef)
		return fn.Evaluate(items[0])
	}
	_, err = Search("run({fns: [$f]})", map[string]any{},
		WithScope(map[string]any{"f": heavyRef}),
		WithFunction("run", invokeNested),
		WithMaxSteps(20),
	)
	requireLimit(t, err, ErrStepLimitExceeded)

	// A CustomFunc copying *ref by value and returning the copy must not retain
	// an active mutable budget after the callback returns.
	var escaped *ExpRef
	leakCopy := func(args []any) (any, error) {
		orig := args[0].(*ExpRef)
		cp := *orig
		escaped = &cp
		return orig.Evaluate(items[0])
	}
	if _, err := Search("leak(&name)", nil, WithFunction("leak", leakCopy)); err != nil {
		t.Fatalf("leak callback failed: %v", err)
	}
	var escapeWG sync.WaitGroup
	for range 8 {
		escapeWG.Go(func() {
			for range 20 {
				got, err := escaped.Evaluate(items[0])
				if err != nil || got != "item" {
					t.Errorf("escaped copy Evaluate: %#v, %v", got, err)
					return
				}
			}
		})
	}
	escapeWG.Wait()

	// Bound EvaluateContext must honor a shorter-lived callback context during
	// traversal even while the outer evaluation context remains active.
	bigItems := make([]int, 600)
	runWithShortCtx := func(args []any) (any, error) {
		fn := args[0].(*ExpRef)
		shortCtx := &countdownContext{Context: context.Background(), remaining: 1}
		return fn.EvaluateContext(shortCtx, bigItems)
	}
	if _, err := Search("short(&[*])", nil, WithFunction("short", runWithShortCtx)); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled from shorter callback ctx, got %v", err)
	}

	// Passing the foreign ref into a canceled second call must respect the second context.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := SearchContext(ctx, "map($f, @)", items[:1], WithScope(map[string]any{"f": ref})); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled on second call, got %v", err)
	}

	// Sharing the same foreign ref concurrently across goroutines must be race-free.
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 20 {
				got, err := Search("map($f, @)", items[:2], WithScope(map[string]any{"f": ref}))
				if err != nil || !Equal(got, []any{[]any{"item", "ok"}, []any{"item", "ok"}}) {
					t.Errorf("concurrent foreign ref: %#v, %v", got, err)
					return
				}
				direct, err := ref.Evaluate(items[0])
				if err != nil || !Equal(direct, []any{"item", "ok"}) {
					t.Errorf("concurrent standalone ref.Evaluate: %#v, %v", direct, err)
					return
				}
			}
		})
	}
	wg.Wait()
}

func TestRuntimeCacheConcurrent(t *testing.T) {
	r, err := NewRuntime(WithCacheSize(2))
	if err != nil {
		t.Fatal(err)
	}
	first, err := r.Compile("@")
	if err != nil {
		t.Fatal(err)
	}
	if second, err := r.Compile("@"); err != nil || first != second {
		t.Fatal("expected cache hit")
	}
	if _, err := r.Compile("length(@)"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Compile("["); !errors.Is(err, ErrSyntax) || r.CacheLen() != 2 {
		t.Fatalf("invalid expression changed cache: %v", err)
	}
	if _, err := r.Compile("type(@)"); err != nil {
		t.Fatal(err)
	}
	// LRU eviction drops only the least-recently-used entry (@), retaining length(@) and type(@).
	if r.CacheLen() != 2 {
		t.Fatalf("expected LRU cache len 2, got: %d", r.CacheLen())
	}
	// One-shot package-level Search does not accumulate entries in defaultRuntime.
	if _, err := Search("foo.bar", map[string]any{"foo": map[string]any{"bar": 1}}); err != nil {
		t.Fatal(err)
	}
	if defaultRuntime.CacheLen() != 0 {
		t.Fatalf("defaultRuntime unexpectedly cached one-shot query: %d", defaultRuntime.CacheLen())
	}
	// Small byte budget prevents large JSON-literal queries from displacing hot entries.
	bounded, err := NewRuntime(WithCacheSize(16), WithMaxCacheBytes(1200))
	if err != nil {
		t.Fatal(err)
	}
	hot1, err := bounded.Compile("a")
	if err != nil {
		t.Fatal(err)
	}
	hot2, err := bounded.Compile("b")
	if err != nil {
		t.Fatal(err)
	}
	bigLit := "`" + `"` + strings.Repeat("x", 600) + `"` + "`"
	if _, err := bounded.Compile(bigLit); err != nil {
		t.Fatal(err)
	}
	if bounded.CacheBytes() > 1200 {
		t.Fatalf("cache bytes %d exceeded budget 1200", bounded.CacheBytes())
	}
	if got1, err := bounded.Compile("a"); err != nil || got1 != hot1 {
		t.Fatal("oversized literal evicted hot entry a")
	}
	if got2, err := bounded.Compile("b"); err != nil || got2 != hot2 {
		t.Fatal("oversized literal evicted hot entry b")
	}
	if _, err := r.Search("type(@)", nil, WithMaxTokens(2)); !errors.Is(err, ErrTokenLimitExceeded) {
		t.Fatalf("cached expression bypassed per-call limit: %v", err)
	}

	var wg sync.WaitGroup
	for i := range 12 {
		wg.Go(func() {
			for j := range 40 {
				if j%11 == 0 {
					r.ClearCache()
				}
				source := fmt.Sprintf("let $x = `%d` in $x", i+j)
				got, err := r.Search(source, nil)
				if err != nil || got != int64(i+j) || r.CacheLen() > 2 {
					t.Errorf("concurrent evaluation: %v, %v", got, err)
					return
				}
			}
		})
	}
	wg.Wait()
	disabled, err := NewRuntime(WithCacheSize(0))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := disabled.Compile("@"); err != nil || disabled.CacheLen() != 0 {
		t.Fatalf("disabled cache: %d, %v", disabled.CacheLen(), err)
	}
}
