package jmespath

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"strconv"
	"strings"
	"unicode/utf8"
)

func decodeJSON(ctx context.Context, data []byte, maxDepth int) (any, error) {
	if err := checkJSONDepth(ctx, data, maxDepth); err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		var invalid *json.SyntaxError
		if errors.As(err, &invalid) {
			return nil, syntax(int(invalid.Offset)-1, "invalid JSON")
		}
		return nil, syntax(len(data), "incomplete JSON")
	}
	for i := int(decoder.InputOffset()); i < len(data); i++ {
		switch data[i] {
		case ' ', '\t', '\r', '\n':
		default:
			return nil, syntax(i, "trailing data after JSON value")
		}
	}
	return normalizeJSON(ctx, value)
}

func checkJSONDepth(ctx context.Context, data []byte, maxDepth int) error {
	depth := 0
	quoted, escaped := false, false
	for i, c := range data {
		if i%4096 == 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		if quoted {
			switch {
			case escaped:
				escaped = false
			case c == '\\':
				escaped = true
			case c == '"':
				quoted = false
			}
			continue
		}
		switch c {
		case '"':
			quoted = true
		case '{', '[':
			depth++
			if depth > maxDepth {
				return fail(ErrDepthLimitExceeded, "JSON nesting limit exceeded")
			}
		case '}', ']':
			depth--
			if depth < 0 {
				return syntax(i, "unexpected JSON closing delimiter")
			}
		}
	}
	if !utf8.Valid(data) {
		return fail(ErrSyntax, "invalid UTF-8 in JSON")
	}
	return ctx.Err()
}

// The preflight scan and JSON decoder bound the recursion in this walk.
func normalizeJSON(ctx context.Context, value any) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	switch v := value.(type) {
	case json.Number:
		n := decodeNumber(string(v), true)
		if n == nil {
			return nil, fail(ErrInvalidValue, "JSON number is out of range")
		}
		return n, nil
	case []any:
		for i, child := range v {
			n, err := normalizeJSON(ctx, child)
			if err != nil {
				return nil, err
			}
			v[i] = n
		}
	case map[string]any:
		for key, child := range v {
			n, err := normalizeJSON(ctx, child)
			if err != nil {
				return nil, err
			}
			v[key] = n
		}
	}
	return value, nil
}

type jsonOutput struct {
	work            *budget
	buf             *strings.Builder
	bytes, elements int
}

func encodeJSON(value any, b *budget) (string, error) {
	var buf strings.Builder
	out := jsonOutput{work: b, buf: &buf, bytes: b.bytes, elements: b.limits.MaxOutputElements}
	if err := out.value(value, 1); err != nil {
		return "", err
	}
	if err := b.write(buf.Len()); err != nil {
		return "", err
	}
	return buf.String(), nil
}

func validateOutput(value any, b *budget) error {
	out := jsonOutput{work: b, bytes: b.limits.MaxOutputBytes, elements: b.limits.MaxOutputElements}
	return out.value(value, 1)
}

func (o *jsonOutput) write(s string) error {
	if len(s) > o.bytes {
		return fail(ErrOutputLimitExceeded, "JSON output is too large")
	}
	o.bytes -= len(s)
	if o.buf != nil {
		o.buf.WriteString(s)
	}
	return nil
}

func (o *jsonOutput) count(n int) error {
	if n > o.elements {
		return fail(ErrOutputLimitExceeded, "JSON output has too many elements")
	}
	o.elements -= n
	return nil
}

func (o *jsonOutput) value(v any, depth int) error {
	if err := o.work.depth(depth); err != nil {
		return err
	}
	if err := o.work.work(1); err != nil {
		return err
	}
	kind, err := typeBudgeted(v, o.work)
	if err != nil {
		return err
	}
	switch kind {
	case "null":
		return o.write("null")
	case "boolean":
		return o.write(strconv.FormatBool(reflect.ValueOf(v).Bool()))
	case "number":
		return o.write(formatNumber(v))
	case "string":
		s, _ := stringValue(v)
		return o.quote(s)
	case "array", "object":
		return o.collection(kind, v, depth)
	default:
		if o.buf == nil {
			// References can be returned from Search as Go values.
			return nil
		}
		return fail(ErrInvalidType, "expression reference cannot be encoded as JSON")
	}
}

func formatNumber(v any) string {
	switch n := v.(type) {
	case json.Number:
		if i, err := strconv.ParseInt(string(n), 10, 64); err == nil {
			return strconv.FormatInt(i, 10)
		}
		return string(n)
	default:
		r := reflect.ValueOf(v)
		switch r.Kind() {
		case reflect.Float32, reflect.Float64:
			f := r.Float()
			format := byte('f')
			if abs := math.Abs(f); abs != 0 && (abs < 1e-6 || abs >= 1e21) {
				format = 'e'
			}
			s := strconv.FormatFloat(f, format, -1, r.Type().Bits())
			return strings.Replace(s, "e-0", "e-", 1)
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			return strconv.FormatInt(r.Int(), 10)
		default:
			return strconv.FormatUint(r.Uint(), 10)
		}
	}
}

func (o *jsonOutput) collection(kind string, v any, depth int) error {
	if kind == "array" {
		a, _ := arrayValue(v)
		if err := o.count(a.len()); err != nil {
			return err
		}
		if err := o.write("["); err != nil {
			return err
		}
		for i := range a.len() {
			if i != 0 {
				if err := o.write(","); err != nil {
					return err
				}
			}
			if err := o.value(a.at(i), depth+1); err != nil {
				return err
			}
		}
		return o.write("]")
	}
	obj, _ := objectValue(v)
	if err := o.count(obj.len()); err != nil {
		return err
	}
	if err := o.write("{"); err != nil {
		return err
	}
	i := 0
	entry := func(key string) error {
		if i > 0 {
			if err := o.write(","); err != nil {
				return err
			}
		}
		i++
		if err := o.quote(key); err != nil {
			return err
		}
		if err := o.write(":"); err != nil {
			return err
		}
		value, _ := obj.get(key)
		return o.value(value, depth+1)
	}
	if o.buf == nil {
		if err := obj.eachKey(entry); err != nil {
			return err
		}
	} else {
		keys, err := obj.sortedKeys(o.work)
		if err != nil {
			return err
		}
		for _, key := range keys {
			if err := entry(key); err != nil {
				return err
			}
		}
	}
	return o.write("}")
}

func (o *jsonOutput) quote(s string) error {
	// UTF-8 substitution and escaping always preserve or increase byte length.
	if o.bytes < 2 || len(s) > o.bytes-2 {
		return fail(ErrOutputLimitExceeded, "JSON string is too large")
	}
	if err := o.work.scan(len(s)); err != nil {
		return err
	}
	if err := o.write(`"`); err != nil {
		return err
	}
	start := 0
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		escape := jsonEscape(r, size)
		if escape != "" {
			if err := o.write(s[start:i]); err != nil {
				return err
			}
			if err := o.write(escape); err != nil {
				return err
			}
			start = i + size
		}
		i += size
	}
	if err := o.write(s[start:]); err != nil {
		return err
	}
	return o.write(`"`)
}

func jsonEscape(r rune, size int) string {
	switch r {
	case '"':
		return `\"`
	case '\\':
		return `\\`
	case '\b':
		return `\b`
	case '\f':
		return `\f`
	case '\n':
		return `\n`
	case '\r':
		return `\r`
	case '\t':
		return `\t`
	case '\u2028':
		return `\u2028`
	case '\u2029':
		return `\u2029`
	case utf8.RuneError:
		if size == 1 {
			return `\ufffd`
		}
	}
	if r < 0x20 {
		const hex = "0123456789abcdef"
		return `\u00` + string([]byte{hex[r>>4], hex[r&15]})
	}
	return ""
}
