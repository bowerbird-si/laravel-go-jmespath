package jmespath

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompliance(t *testing.T) {
	files, err := filepath.Glob("testdata/compliance/*.json")
	if err != nil || len(files) != 16 {
		t.Fatalf("found %d compliance files: %v", len(files), err)
	}
	kinds := map[string]error{
		"syntax": ErrSyntax, "invalid-arity": ErrInvalidArity, "invalid-type": ErrInvalidType,
		"invalid-value": ErrInvalidValue, "unknown-function": ErrUnknownFunction,
		"undefined-variable": ErrUndefinedVariable,
	}
	count := 0
	for _, path := range files {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var groups []struct {
			Given json.RawMessage
			Cases []struct {
				Expression string
				Result     json.RawMessage
				Error      string
			}
		}
		if err := json.Unmarshal(raw, &groups); err != nil {
			t.Fatal(err)
		}
		suite := strings.TrimSuffix(filepath.Base(path), ".json")
		for i, group := range groups {
			for j, c := range group.Cases {
				count++
				t.Run(fmt.Sprintf("%s/%d/%d", suite, i, j), func(t *testing.T) {
					got, err := SearchJSON(c.Expression, group.Given)
					if c.Error != "" {
						kind, known := kinds[c.Error]
						if !known || !errors.Is(err, kind) {
							t.Errorf("%s: got %v, want %s", c.Expression, err, c.Error)
						}
						return
					}
					if err != nil {
						t.Fatalf("%s: %v", c.Expression, err)
					}
					want, err := decodeJSON(t.Context(), c.Result, DefaultLimits().MaxDepth, DefaultLimits().MaxInputElements)
					if err != nil {
						t.Fatalf("%s: invalid fixture result: %v", c.Expression, err)
					}
					if !Equal(got, want) {
						t.Errorf("%s: got %#v, want %#v", c.Expression, got, want)
					}
				})
			}
		}
	}
	t.Logf("ran %d cases across %d suites", count, len(files))
}
