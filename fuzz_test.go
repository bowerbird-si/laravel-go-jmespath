package jmespath

import (
	"errors"
	"strings"
	"testing"
)

const fuzzMaxExpression = 256

func FuzzCompile(f *testing.F) {
	for _, seed := range []string{"", "@", "foo[?value > `5`].name", "let $x = @ in &($x | [::-1])",
		"`{\"x\":[1,2]}`", "`1e400`", "\"\\u\"", "[-9223372036854775808::9223372036854775807]",
		strings.Repeat("!", 100) + "@", strings.Repeat("x", fuzzMaxExpression+1)} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, source string) {
		expr, err := Compile(source, WithMaxExpressionBytes(fuzzMaxExpression), WithMaxDepth(12), WithMaxTokens(80))
		if len(source) > fuzzMaxExpression {
			requireLimit(t, err, ErrExpressionTooLong)
		} else if err == nil {
			if expr.Source() != source || !withinASTDepth(expr.AST(), 12) {
				t.Fatal("invalid compiled expression")
			}
		} else if !errors.Is(err, ErrSyntax) && !errors.Is(err, ErrLimitExceeded) {
			t.Fatal(err)
		}
	})
}

func FuzzSearch(f *testing.F) {
	for _, seed := range [][2]string{
		{"data[:] | sort(@)", "text"}, {"to_string(@)", "<&>\n\xff"}, {"let $x = @ in [$x,$x]", ""},
		{"sort_by(data, &@)", ""}, {"reverse(text)", "🦉é"}, {"text == text", "\x00"},
		{"map(&to_number(@), [text,text])", "1e400"}, {"to_string([text,text])", strings.Repeat("z", 300)},
		{"[*][::-9223372036854775808]", ""},
	} {
		f.Add(seed[0], seed[1])
	}
	f.Fuzz(func(t *testing.T, source, text string) {
		const maxBytes = 256
		result, err := Search(source, map[string]any{"text": text, "data": []int{0, -1, 2}},
			WithMaxExpressionBytes(fuzzMaxExpression), WithMaxDepth(16), WithMaxTokens(80),
			WithMaxSteps(400), WithMaxOutputBytes(maxBytes), WithMaxOutputElements(32), WithCacheSize(0))
		if len(source) > fuzzMaxExpression {
			requireLimit(t, err, ErrExpressionTooLong)
		}
		if s, ok := result.(string); err == nil && ok && len(s) > maxBytes {
			t.Fatal("string result exceeded the output limit")
		}
	})
}

func FuzzSearchJSON(f *testing.F) {
	for _, seed := range [][2]string{
		{"@", "[null, 1.5, 9223372036854775808]"}, {"keys(@)", `{"a":0,"b":true}`},
		{"x", `{"x":"[[]]"}`}, {"@", "[\"\xff\"]"}, {"@", "1e400"},
		{"@", "null false"}, {"length(@)", strings.Repeat("[", 13) + strings.Repeat("]", 13)},
		{"@", strings.Repeat(" ", 513) + "null"},
	} {
		f.Add(seed[0], []byte(seed[1]))
	}
	f.Fuzz(func(t *testing.T, source string, data []byte) {
		const maxBytes = 512
		_, err := SearchJSON(source, data, WithMaxExpressionBytes(fuzzMaxExpression),
			WithMaxInputBytes(maxBytes), WithMaxDepth(12), WithMaxTokens(80), WithMaxSteps(400), WithCacheSize(0))
		if len(data) > maxBytes {
			requireLimit(t, err, ErrInputTooLarge)
		}
	})
}
