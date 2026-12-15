package jmespath

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"time"
)

// Debug writes the query, tokens, AST, data, result, and elapsed time to w.
// PHP equivalent: invoking JmesPath\DebugRuntime. For example, pass os.Stdout
// to inspect a projection while developing a query.
func (r *Runtime) Debug(w io.Writer, expression string, data any, opts ...EvalOption) (any, error) {
	if w == nil {
		return nil, fail(ErrInvalidValue, "debug output writer is nil")
	}
	c, err := configure(r.config, opts)
	if err != nil {
		return nil, err
	}
	e, err := r.compileWith(expression, c)
	if err != nil {
		return nil, err
	}
	tokens, err := tokenize(e.source, c.limits)
	if err != nil {
		return nil, err
	}
	ast, err := json.MarshalIndent(e.AST(), "", "    ")
	if err != nil {
		return nil, err
	}
	ctx := context.Background()
	input, err := encodeJSON(data, newBudget(ctx, c.limits))
	if err != nil {
		return nil, err
	}
	if _, err := fmt.Fprintf(w, "Expression\n==========\n\n%s\n\nTokens\n======\n\n", e.source); err != nil {
		return nil, err
	}
	for _, token := range tokens {
		value, err := json.Marshal(token.Value)
		if err != nil {
			return nil, err
		}
		if _, err := fmt.Fprintf(w, "%3d  %-13s  %s\n", token.Position, token.Type, value); err != nil {
			return nil, err
		}
	}
	if _, err := fmt.Fprintf(w, "\nAST\n========\n\n%s\n\nData\n====\n\n%s\n\n", ast, input); err != nil {
		return nil, err
	}
	start := time.Now()
	result, err := evaluate(ctx, e, data, c)
	if err != nil {
		return nil, err
	}
	elapsed := time.Since(start)
	output, err := encodeJSON(result, newBudget(ctx, c.limits))
	if err != nil {
		return nil, err
	}
	if _, err := fmt.Fprintf(w, "Result\n======\n\n%s\n\nTime\n====\n\nTotal time:     %.3f ms\n", output, float64(elapsed)/float64(time.Millisecond)); err != nil {
		return nil, err
	}
	return result, nil
}
