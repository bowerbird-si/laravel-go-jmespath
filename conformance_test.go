package jmespath_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bowerbird-si/laravel-go-jmespath"
)

type phpFixtureFile struct {
	Group string           `json:"group"`
	Cases []phpFixtureCase `json:"cases"`
}

type phpFixtureCase struct {
	ID         string          `json:"id"`
	Fn         string          `json:"fn"`
	Expression string          `json:"expression"`
	Data       json.RawMessage `json:"data"`
	Value      json.RawMessage `json:"value"`
	A          json.RawMessage `json:"a"`
	B          json.RawMessage `json:"b"`
	Start      *int            `json:"start"`
	Stop       *int            `json:"stop"`
	Step       *int            `json:"step"`
	Out        phpFixtureOut   `json:"out"`
}

type phpFixtureOut struct {
	OK           bool              `json:"ok"`
	Result       json.RawMessage   `json:"result"`
	Type         string            `json:"type"`
	Tokens       []phpFixtureToken `json:"tokens"`
	Sections     []string          `json:"sections"`
	ErrorKind    string            `json:"error_kind"`
	ErrorMessage string            `json:"error_message"`
}

type phpFixtureToken struct {
	Type  string          `json:"type"`
	Value json.RawMessage `json:"value"`
	Pos   int             `json:"pos"`
}

func loadPHPFixtureFile(t *testing.T, name string) phpFixtureFile {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "conformance", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	var file phpFixtureFile
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatalf("unmarshal fixture %s: %v", name, err)
	}
	return file
}

func decodeRawJSON(t *testing.T, raw json.RawMessage) any {
	t.Helper()
	if len(raw) == 0 {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		t.Fatalf("decode json %s: %v", string(raw), err)
	}
	return normalizeDecodedNumber(v)
}

func normalizeDecodedNumber(v any) any {
	switch x := v.(type) {
	case json.Number:
		if i, err := x.Int64(); err == nil {
			return i
		}
		if f, err := x.Float64(); err == nil {
			return f
		}
		return x
	case []any:
		for i, elem := range x {
			x[i] = normalizeDecodedNumber(elem)
		}
		return x
	case map[string]any:
		for k, val := range x {
			x[k] = normalizeDecodedNumber(val)
		}
		return x
	default:
		return v
	}
}

func runPHPFixtureGroup(t *testing.T, filename string) int {
	t.Helper()
	file := loadPHPFixtureFile(t, filename)
	rt, err := jmespath.NewRuntime()
	if err != nil {
		t.Fatalf("new runtime: %v", err)
	}
	for _, tc := range file.Cases {
		t.Run(tc.ID, func(t *testing.T) {
			runPHPFixtureCase(t, rt, tc)
		})
	}
	return len(file.Cases)
}

func runPHPFixtureCase(t *testing.T, rt *jmespath.Runtime, tc phpFixtureCase) {
	t.Helper()
	switch tc.Fn {
	case "search":
		data := decodeRawJSON(t, tc.Data)
		got, err := jmespath.Search(tc.Expression, data)
		rtGot, rtErr := rt.Search(tc.Expression, data)
		if (err == nil) != (rtErr == nil) {
			t.Fatalf("Search err=%v vs Runtime.Search err=%v", err, rtErr)
		}
		if err == nil && !jmespath.Equal(got, rtGot) {
			t.Fatalf("Search result %#v != Runtime.Search result %#v", got, rtGot)
		}
		assertPHPOutcome(t, tc, got, err)

	case "tokenize":
		tokens, err := jmespath.Tokenize(tc.Expression)
		if !tc.Out.OK {
			if err == nil {
				t.Fatalf("expected error, got %d tokens", len(tokens))
			}
			return
		}
		if err != nil {
			t.Fatalf("Tokenize(%q) unexpected error: %v", tc.Expression, err)
		}
		if len(tokens) != len(tc.Out.Tokens) {
			t.Fatalf("Tokenize(%q) len = %d, want %d\ngot:  %#v\nwant: %#v", tc.Expression, len(tokens), len(tc.Out.Tokens), tokens, tc.Out.Tokens)
		}
		for i, wantTok := range tc.Out.Tokens {
			gotTok := tokens[i]
			if string(gotTok.Type) != wantTok.Type {
				t.Errorf("token[%d].Type = %q, want %q", i, gotTok.Type, wantTok.Type)
			}
			wantVal := decodeRawJSON(t, wantTok.Value)
			if !jmespath.Equal(gotTok.Value, wantVal) {
				t.Errorf("token[%d].Value = %#v, want %#v", i, gotTok.Value, wantVal)
			}
			// Go reports the 0-based start byte offset of every token; PHP's
			// Lexer::matchOr() reports the second character offset for
			// two-character operators (==, !=, <=, >=, &&, ||).
			expectedPos := wantTok.Pos
			if s, ok := wantVal.(string); ok && len(s) == 2 &&
				(s == "==" || s == "!=" || s == "<=" || s == ">=" || s == "&&" || s == "||") {
				expectedPos = wantTok.Pos - 1
			}
			if gotTok.Position != expectedPos {
				t.Errorf("token[%d] (%s) Position = %d, want %d (PHP pos=%d)", i, gotTok.Type, gotTok.Position, expectedPos, wantTok.Pos)
			}
		}

	case "type":
		val := decodeRawJSON(t, tc.Value)
		got, err := jmespath.TypeOf(val)
		if err != nil {
			t.Fatalf("TypeOf unexpected error: %v", err)
		}
		if got != tc.Out.Type {
			t.Fatalf("TypeOf(%#v) = %q, want %q", val, got, tc.Out.Type)
		}

	case "is_truthy":
		val := decodeRawJSON(t, tc.Value)
		got := jmespath.IsTruthy(val)
		want := decodeRawJSON(t, tc.Out.Result)
		if got != want {
			t.Fatalf("IsTruthy(%#v) = %v, want %v", val, got, want)
		}

	case "is_equal":
		a := decodeRawJSON(t, tc.A)
		b := decodeRawJSON(t, tc.B)
		got := jmespath.Equal(a, b)
		want := decodeRawJSON(t, tc.Out.Result)
		if got != want {
			t.Fatalf("Equal(%#v, %#v) = %v, want %v", a, b, got, want)
		}

	case "slice":
		val := decodeRawJSON(t, tc.Value)
		got, err := jmespath.Slice(val, tc.Start, tc.Stop, tc.Step)
		assertPHPOutcome(t, tc, got, err)

	case "debug":
		data := decodeRawJSON(t, tc.Data)
		var buf bytes.Buffer
		got, err := jmespath.Debug(&buf, tc.Expression, data)
		assertPHPOutcome(t, tc, got, err)
		out := buf.String()
		for _, section := range tc.Out.Sections {
			if !strings.Contains(out, section) {
				t.Errorf("Debug output missing section %q:\n%s", section, out)
			}
		}

	default:
		t.Fatalf("unsupported fixture fn %q", tc.Fn)
	}
}

func assertPHPOutcome(t *testing.T, tc phpFixtureCase, got any, err error) {
	t.Helper()
	if !tc.Out.OK {
		if err == nil {
			t.Fatalf("expression %q: expected %s error (%s), got result %#v", tc.Expression, tc.Out.ErrorKind, tc.Out.ErrorMessage, got)
		}
		switch tc.Out.ErrorKind {
		case "syntax":
			if !errors.Is(err, jmespath.ErrSyntax) {
				t.Fatalf("expression %q: expected ErrSyntax, got %v", tc.Expression, err)
			}
		case "runtime":
			if errors.Is(err, jmespath.ErrSyntax) {
				t.Fatalf("expression %q: expected runtime error, got syntax error %v", tc.Expression, err)
			}
			msg := tc.Out.ErrorMessage
			switch {
			case strings.Contains(msg, "Undefined variable"):
				if !errors.Is(err, jmespath.ErrUndefinedVariable) {
					t.Fatalf("expression %q: expected ErrUndefinedVariable, got %v", tc.Expression, err)
				}
			case strings.Contains(msg, "Call to undefined function"):
				if !errors.Is(err, jmespath.ErrUnknownFunction) {
					t.Fatalf("expression %q: expected ErrUnknownFunction, got %v", tc.Expression, err)
				}
			case strings.Contains(msg, "expects ") && strings.Contains(msg, "arguments"):
				if !errors.Is(err, jmespath.ErrInvalidArity) {
					t.Fatalf("expression %q: expected ErrInvalidArity, got %v", tc.Expression, err)
				}
			case strings.Contains(msg, "step cannot be 0"):
				if !errors.Is(err, jmespath.ErrInvalidValue) {
					t.Fatalf("expression %q: expected ErrInvalidValue, got %v", tc.Expression, err)
				}
			case strings.Contains(msg, "must be one of") || strings.Contains(msg, "type error") || strings.Contains(msg, "type mismatch"):
				if !errors.Is(err, jmespath.ErrInvalidType) {
					t.Fatalf("expression %q: expected ErrInvalidType, got %v", tc.Expression, err)
				}
			}
		default:
			t.Fatalf("unknown error_kind %q", tc.Out.ErrorKind)
		}
		return
	}
	if err != nil {
		t.Fatalf("expression %q: unexpected error: %v", tc.Expression, err)
	}
	want := decodeRawJSON(t, tc.Out.Result)
	if !jmespath.Equal(got, want) {
		t.Fatalf("expression %q:\ngot:  %#v\nwant: %#v", tc.Expression, got, want)
	}
}

func TestPHPParityExpressions(t *testing.T) {
	runPHPFixtureGroup(t, "expressions.json")
}

func TestPHPParityFunctions(t *testing.T) {
	runPHPFixtureGroup(t, "functions.json")
}

func TestPHPParityLet(t *testing.T) {
	runPHPFixtureGroup(t, "let.json")
}

func TestPHPParityLexerParser(t *testing.T) {
	runPHPFixtureGroup(t, "lexer_parser.json")
}

func TestPHPParityUtils(t *testing.T) {
	runPHPFixtureGroup(t, "utils.json")
}

func TestPHPParityFixtureCount(t *testing.T) {
	total := 0
	for _, name := range []string{
		"expressions.json",
		"functions.json",
		"let.json",
		"lexer_parser.json",
		"utils.json",
	} {
		total += len(loadPHPFixtureFile(t, name).Cases)
	}
	if total != 223 {
		t.Fatalf("loaded %d PHP parity fixtures, want 223", total)
	}
}

func TestEmptyContainerDistinctionDivergence(t *testing.T) {
	// Unlike PHP associative arrays where [] and {} are indistinguishable, Go
	// distinguishes empty slices ([]any{}) from empty maps (map[string]any{})
	// in line with the official JMESPath specification.
	if jmespath.Equal([]any{}, map[string]any{}) {
		t.Fatal("expected Equal([]any{}, map[string]any{}) to be false")
	}
	if got, err := jmespath.Search("*||*|*|*", []any{}); err != nil || got != nil {
		t.Fatalf("expected *||*|*|* on [] to return nil, got %#v, %v", got, err)
	}
	if _, err := jmespath.Search("values(`[]`)", nil); !errors.Is(err, jmespath.ErrInvalidType) {
		t.Fatalf("expected values(`[]`) to fail with ErrInvalidType, got %v", err)
	}
	if _, err := jmespath.Search("merge(`[]`, `[]`)", nil); !errors.Is(err, jmespath.ErrInvalidType) {
		t.Fatalf("expected merge(`[]`, `[]`) to fail with ErrInvalidType, got %v", err)
	}
	if got, err := jmespath.Search("merge(`{}`, `{}`)", nil); err != nil || !jmespath.Equal(got, map[string]any{}) {
		t.Fatalf("expected merge(`{}`, `{}`) to return {}, got %#v, %v", got, err)
	}
}

func TestCompileASTAndParserContract(t *testing.T) {
	expr, err := jmespath.Compile("let $a = foo.bar in length($a)")
	if err != nil {
		t.Fatalf("Compile failed: %v", err)
	}
	if expr.Source() != "let $a = foo.bar in length($a)" {
		t.Fatalf("Source() = %q", expr.Source())
	}
	ast := expr.AST()
	if ast.Type != "let" || len(ast.Children) != 2 {
		t.Fatalf("unexpected let AST root: %+v", ast)
	}
	if ast.Children[0].Type != "bindings" || len(ast.Children[0].Children) != 1 || ast.Children[0].Children[0].Value != "a" {
		t.Fatalf("unexpected let bindings AST: %+v", ast.Children[0])
	}
	if ast.Children[1].Type != "function" || ast.Children[1].Value != "length" {
		t.Fatalf("unexpected let body AST: %+v", ast.Children[1])
	}

	// Unlike PHP's Parser::led_lparen() loop, Go rejects trailing commas in
	// function calls per the JMESPath grammar.
	if _, err := jmespath.Compile("length(@,)"); !errors.Is(err, jmespath.ErrSyntax) {
		t.Fatalf("expected ErrSyntax for trailing comma in function call, got %v", err)
	}
}

func TestDocumentedPHPDivergences(t *testing.T) {
	// Unlike PHP 2.11.0 (which accepts indexed arrays in values() and merge()),
	// Go enforces the JMESPath specification requiring JSON objects.
	if _, err := jmespath.Search("values(`[1, 2]`)", nil); !errors.Is(err, jmespath.ErrInvalidType) {
		t.Fatalf("values([1,2]): got %v, want ErrInvalidType", err)
	}
	if _, err := jmespath.Search("merge(`[1]`, `[2]`)", nil); !errors.Is(err, jmespath.ErrInvalidType) {
		t.Fatalf("merge([1],[2]): got %v, want ErrInvalidType", err)
	}

	// Go's to_string emits RFC 8259 UTF-8 JSON without PHP's default \uXXXX and \/ escaping.
	gotStr, err := jmespath.Search("to_string(`[\"é/x\"]`)", nil)
	if err != nil || gotStr != `["é/x"]` {
		t.Fatalf("to_string([\"é/x\"]) = (%#v, %v), want ([\"é/x\"], nil)", gotStr, err)
	}

	// Go's sum accumulates exact integers before float conversion, avoiding
	// PHP's precision loss on int64 boundary overflow.
	gotSum, err := jmespath.Search("sum(@)", []int64{9223372036854775807, 1, -9223372036854775807})
	if err != nil || !jmespath.Equal(gotSum, int64(1)) {
		t.Fatalf("sum int64 boundary = (%#v, %v), want (1, nil)", gotSum, err)
	}
}
