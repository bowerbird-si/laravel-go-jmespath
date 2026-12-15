package jmespath

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"reflect"
	"strings"
	"testing"
)

func TestVersion(t *testing.T) {
	if Version == "" {
		t.Fatal("Version is empty")
	}
}

func TestBuiltinEdgeCases(t *testing.T) {
	tests := []struct {
		query string
		want  any
		kind  error
	}{
		{query: "abs(`-9223372036854775808`)", want: uint64(1) << 63},
		{query: "avg(`[]`)"},
		{query: "ceil(`-1.25`)", want: -1},
		{query: "contains(`[1.0,\"2\"]`, `1`)", want: true},
		{query: "contains(`[\"2\"]`, `2`)", want: false},
		{query: "contains('abc', `2`)", want: false},
		{query: "contains('', '')", want: true},
		{query: "ends_with('aé🦉', 'é🦉')", want: true},
		{query: "floor(`-1.25`)", want: -2},
		{query: "join(',', `[]`)", want: ""},
		{query: "keys(`{\"z\":1,\"a\":2}`)", want: []string{"a", "z"}},
		{query: "keys(`[]`)", kind: ErrInvalidType},
		{query: "length('aé🦉')", want: 3},
		{query: "map(&a, `[{}, {\"a\": 1}]`)", want: []any{nil, 1}},
		{query: "map(&a, `null`)", kind: ErrInvalidType},
		{query: "max(`[]`)"},
		{query: "max(`[\"1\", \"10\", \"2\"]`)", want: "2"},
		{query: "max_by(`[]`, &a)"},
		{query: "merge(`{\"x\":1,\"0\":\"zero\"}`, `{\"x\":2}`)", want: map[string]any{"0": "zero", "x": 2}},
		{query: "merge(`[]`)", kind: ErrInvalidType},
		{query: "merge()", kind: ErrInvalidArity},
		{query: "min(`[]`)"},
		{query: "min(`[\"é\", \"z\"]`)", want: "z"},
		{query: "min_by(`[]`, &a)"},
		{query: "not_null(`null`, `false`, `1`)", want: false},
		{query: "not_null()", kind: ErrInvalidArity},
		{query: "reverse('aé🦉')", want: "🦉éa"},
		{query: "sort(`[9, 2, 1]`)", want: []int{1, 2, 9}},
		{query: "sort(`[\"2\", \"é\", \"10\"]`)", want: []string{"10", "2", "é"}},
		{query: "starts_with('aé🦉', 'aé')", want: true},
		{query: "sum(`[]`)", want: 0},
		{query: "sum(`[9007199254740993, 1]`)", want: int64(9007199254740994)},
		{query: "to_array(`null`)", want: []any{nil}},
		{query: "to_number(`true`)"},
		{query: "to_string(`{\"z\":{\"a\":\"<&>\"},\"a\":[1,null]}`)", want: `{"a":[1,null],"z":{"a":"<&>"}}`},
		{query: "type(`{}`)", want: "object"},
		{query: "values(`{\"z\":1,\"a\":2}`)", want: []int{2, 1}},
		{query: "values(`[]`)", kind: ErrInvalidType},
	}
	for _, tc := range tests {
		t.Run(tc.query, func(t *testing.T) {
			got, err := Search(tc.query, nil)
			if tc.kind != nil {
				if !errors.Is(err, tc.kind) {
					t.Fatalf("got %v, want %v", err, tc.kind)
				}
			} else if err != nil || !Equal(got, tc.want) {
				t.Fatalf("got %#v, %v, want %#v", got, err, tc.want)
			}
		})
	}
}

func TestSingleElementTypeValidation(t *testing.T) {
	for _, query := range []string{
		"avg(@)", "sum(@)", "join(' ', @)", "max(@)", "min(@)",
		"sort(@)", "sort_by(@, &@)", "max_by(@, &@)", "min_by(@, &@)",
	} {
		t.Run(query, func(t *testing.T) {
			if _, err := Search(query, []bool{false}); !errors.Is(err, ErrInvalidType) {
				t.Fatal(err)
			}
		})
	}
}

func TestOrderingEvaluatesEachKeyOnce(t *testing.T) {
	data := []map[string]any{
		{"id": "first", "score": float64(1)},
		{"id": "second", "score": int64(1)},
		{"id": "third", "score": float64(0.1)},
	}
	for _, test := range []struct {
		query string
		want  any
	}{
		{"sort_by(@, &score(@))[*].id", []string{"third", "first", "second"}},
		{"max_by(@, &score(@)).id", "first"},
		{"min_by(@, &score(@)).id", "third"},
		{"min_by(@, &score(@)).id", "first"},
	} {
		input := data
		if winner, ok := test.want.(string); ok && winner == "first" && strings.HasPrefix(test.query, "min_") {
			input = data[:2]
		}
		called := 0
		result, err := Search(test.query, input, WithFunction("score", func(args []any) (any, error) {
			called++
			return args[0].(map[string]any)["score"], nil
		}))
		if err != nil || !Equal(result, test.want) || called != len(input) {
			t.Fatalf("%s: got %#v, %d calls, %v", test.query, result, called, err)
		}
	}
}

func TestJSONNumbers(t *testing.T) {
	tests := []struct {
		text string
		want any
	}{
		{"-0", int64(0)}, {"0", int64(0)}, {"1.0", float64(1)}, {"1E+2", float64(100)},
		{"-9223372036854775808", int64(math.MinInt64)}, {"9223372036854775807", int64(math.MaxInt64)},
		{"9223372036854775808", float64(0x1p63)}, {"-1.25e-2", float64(-0.0125)},
		{"1e10000", nil}, {"0x1p3", nil}, {"1_0", nil}, {"01", nil}, {"-00", nil},
		{".1", nil}, {"1.", nil}, {" 1", nil}, {"1\n", nil}, {"+1", nil}, {"1e", nil}, {"NaN", nil},
	}
	for _, tc := range tests {
		got, err := Search("to_number(@)", tc.text)
		if got != tc.want || err != nil {
			t.Errorf("%q: got %T(%v), %v, want %T(%v)", tc.text, got, got, err, tc.want, tc.want)
		}
	}
	got, err := SearchJSON("n", []byte(`{"n":9007199254740993}`))
	if got != int64(9007199254740993) || err != nil {
		t.Fatalf("precision: %v, %v", got, err)
	}
}

func TestTypedData(t *testing.T) {
	type key string
	type label string
	input := map[key]label{"z": "last", "a": "first"}
	tests := []struct {
		query string
		want  any
	}{
		{"a", "first"},
		{"*", []string{"first", "last"}},
		{"keys(@)", []string{"a", "z"}},
		{"values(@)", []string{"first", "last"}},
		{"to_string(@)", `{"a":"first","z":"last"}`},
		{"merge(@, `{\"a\":\"new\"}`)", map[string]string{"a": "new", "z": "last"}},
	}
	for _, tc := range tests {
		got, err := Search(tc.query, input)
		if err != nil || !Equal(got, tc.want) || input["a"] != "first" {
			t.Fatalf("%s: got %v, %v, input %v", tc.query, got, err, input)
		}
	}
	for _, pair := range [][2]any{
		{int64(1), float64(1)}, {json.Number("9007199254740993"), int64(9007199254740993)},
		{map[string]int{"x": 1, "y": 2}, map[string]any{"y": 2.0, "x": uint(1)}},
		{[]int(nil), []any{}}, {map[string]int(nil), map[string]any{}},
	} {
		if !Equal(pair[0], pair[1]) || !Equal(pair[1], pair[0]) {
			t.Fatalf("expected equality for %#v", pair)
		}
	}
	for _, pair := range [][2]any{
		{int64(9007199254740993), float64(9007199254740992)},
		{int64(math.MaxInt64), float64(0x1p63)}, {uint64(math.MaxUint64), float64(0x1p64)},
		{[]any{}, map[string]any{}}, {"1", 1}, {map[string]any{"a": nil}, map[string]any{"b": nil}},
	} {
		if Equal(pair[0], pair[1]) || Equal(pair[1], pair[0]) {
			t.Fatalf("expected inequality for %#v", pair)
		}
	}
	for _, v := range []any{0, 0.0, "0", true, []int{0}, map[string]int{"a": 0}} {
		if !IsTruthy(v) {
			t.Errorf("expected truthy value %#v", v)
		}
	}
	for _, v := range []any{nil, false, "", []string{}, map[key]int{}} {
		if IsTruthy(v) {
			t.Errorf("expected falsey value %#v", v)
		}
	}
}

func TestLexerAndAST(t *testing.T) {
	tokens, err := Tokenize(`let $_x = items[0007], $b = items[-0] in length($b)`)
	if err != nil {
		t.Fatal(err)
	}
	var indices []any
	for _, token := range tokens {
		if token.Type == TokenNumber {
			indices = append(indices, token.Value)
		}
	}
	if !reflect.DeepEqual(indices, []any{int64(7), int64(0)}) || tokens[1].Value != "_x" ||
		tokens[len(tokens)-1].Type != TokenEOF {
		t.Fatal(tokens)
	}
	for _, source := range []string{`a[-]`, `a[9223372036854775808]`, `a[-9223372036854775809]`,
		`x."\u"`, `x."\uD800"`, `x."\uDC00"`, "x.\"\n\"", "x.`1e400`", "`1e400`", "a.let $x = @ in $x", "a(1)", "a(@ @)"} {
		if _, err := Compile(source); !errors.Is(err, ErrSyntax) {
			t.Errorf("%q: %v", source, err)
		}
	}
	got, err := Search(`"\uD83E\uDD89"`, map[string]string{"🦉": "owl"})
	if err != nil || got != "owl" {
		t.Fatalf("quoted identifier: %v, %v", got, err)
	}
	tokens, err = Tokenize("'a\\q\\\\b\\'c' `legacy` `[\"a\\`b\"]`")
	if err != nil || tokens[0].Value != `a\q\\b'c` || tokens[1].Value != "legacy" ||
		!Equal(tokens[2].Value, []string{"a`b"}) {
		t.Fatalf("literals: %v, %v", tokens, err)
	}
	expr, err := Compile("`{\"a\":[1]}`")
	if err != nil {
		t.Fatal(err)
	}
	ast := expr.AST()
	ast.Value.(map[string]any)["a"].([]any)[0] = 2
	first, err := expr.Search(nil)
	if err != nil {
		t.Fatal(err)
	}
	first.(map[string]any)["a"].([]any)[0] = 3
	second, err := expr.Search(nil)
	if err != nil || !Equal(second, map[string]any{"a": []int{1}}) {
		t.Fatalf("cached literal was changed: %v, %v", second, err)
	}
}

func TestCustomExpressionReferences(t *testing.T) {
	apply := WithFunction("apply", func(args []any) (any, error) {
		return args[0].(*ExpRef).Evaluate(args[1])
	})
	query := "let $x = 'outer' in let $f = &$x in let $x = 'inner' in apply($f, @)"
	got, err := Search(query, nil, apply)
	if err != nil || got != "outer" {
		t.Fatalf("captured scope: %v, %v", got, err)
	}
	got, err = Search("let $x = 'new', $y = $x in [$x, $y]", true,
		WithScope(map[string]any{"x": "old"}))
	if err != nil || !Equal(got, []string{"new", "old"}) {
		t.Fatalf("binding scope: %v, %v", got, err)
	}
	if _, err := Search("let $a = @, $b = $a in $b", nil); !errors.Is(err, ErrUndefinedVariable) {
		t.Fatal(err)
	}
	got, err = Search("&name", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := got.(*ExpRef).Evaluate(map[string]string{"name": "item"}); err != nil || got != "item" {
		t.Fatalf("returned reference: %v, %v", got, err)
	}
}

func TestDebug(t *testing.T) {
	var out bytes.Buffer
	got, err := Debug(&out, "foo", map[string]int{"foo": 2})
	if err != nil || got != 2 {
		t.Fatalf("result %v, %v", got, err)
	}
	for _, text := range []string{
		"Expression\n==========\n\nfoo", "Tokens\n======", `identifier     "foo"`,
		"AST\n========", `"type": "field"`, "Data\n====\n\n{\"foo\":2}",
		"Result\n======\n\n2", "Time\n====", " ms\n",
	} {
		if !strings.Contains(out.String(), text) {
			t.Errorf("missing %q in debug output:\n%s", text, &out)
		}
	}
	if _, err := Debug(brokenWriter{}, "@", nil); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatal(err)
	}
}

func TestNegativeFloatToStringAndNilContext(t *testing.T) {
	got, err := Search("to_string(`-0.5`)", nil)
	if err != nil || got != "-0.5" {
		t.Fatalf("to_string(-0.5) = %#v, %v", got, err)
	}
	got, err = Search("to_string(`-12.75`)", nil)
	if err != nil || got != "-12.75" {
		t.Fatalf("to_string(-12.75) = %#v, %v", got, err)
	}
	// Passing a nil context falls back to context.Background without panicking.
	//nolint:staticcheck
	var nilCtx context.Context
	got, err = SearchContext(nilCtx, "a", map[string]any{"a": 1})
	if err != nil || got != 1 {
		t.Fatalf("SearchContext(nil) = %#v, %v", got, err)
	}
	got, err = SearchJSONContext(nilCtx, "a", []byte(`{"a":2}`))
	if err != nil || !Equal(got, 2) {
		t.Fatalf("SearchJSONContext(nil) = %#v, %v", got, err)
	}
	expr, err := Compile("a")
	if err != nil {
		t.Fatal(err)
	}
	got, err = expr.SearchContext(nilCtx, map[string]any{"a": 3})
	if err != nil || got != 3 {
		t.Fatalf("Expression.SearchContext(nil) = %#v, %v", got, err)
	}
}

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }
