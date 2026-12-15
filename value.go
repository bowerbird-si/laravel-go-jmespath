package jmespath

import (
	"cmp"
	"context"
	"encoding/json"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
)

// TypeOf reports the JMESPath type of v, such as "number" for int64(7).
// PHP equivalent: JmesPath\Utils::type().
func TypeOf(v any) (string, error) {
	switch v := v.(type) {
	case nil:
		return "null", nil
	case bool:
		return "boolean", nil
	case string:
		return "string", nil
	case []any:
		return "array", nil
	case map[string]any:
		return "object", nil
	case *ExpRef:
		if v != nil {
			return "expression", nil
		}
	case json.Number:
		if parseJSONNumber(string(v)) != nil {
			return "number", nil
		}
	default:
		r := reflect.ValueOf(v)
		switch r.Kind() {
		case reflect.Bool:
			return "boolean", nil
		case reflect.String:
			return "string", nil
		case reflect.Slice:
			return "array", nil
		case reflect.Map:
			if r.Type().Key().Kind() == reflect.String {
				return "object", nil
			}
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
			reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
			return "number", nil
		case reflect.Float32, reflect.Float64:
			if finite(r.Float()) {
				return "number", nil
			}
		}
	}
	return "", fail(ErrInvalidType, "expected a JSON value or expression reference")
}

func typeBudgeted(v any, b *budget) (string, error) {
	if n, ok := v.(json.Number); ok {
		if err := b.scan(len(n)); err != nil {
			return "", err
		}
	}
	return TypeOf(v)
}

func stringValue(v any) (string, bool) {
	switch s := v.(type) {
	case string:
		return s, true
	case json.Number:
		return "", false
	}
	if r := reflect.ValueOf(v); r.Kind() == reflect.String {
		return r.String(), true
	}
	return "", false
}

type collection struct {
	array  []any
	object map[string]any
	value  reflect.Value
}

func arrayValue(v any) (collection, bool) {
	if a, ok := v.([]any); ok {
		return collection{array: a}, true
	}
	r := reflect.ValueOf(v)
	if r.Kind() == reflect.Slice {
		return collection{value: r}, true
	}
	return collection{}, false
}

func objectValue(v any) (collection, bool) {
	if m, ok := v.(map[string]any); ok {
		return collection{object: m}, true
	}
	r := reflect.ValueOf(v)
	if r.Kind() == reflect.Map && r.Type().Key().Kind() == reflect.String {
		return collection{value: r}, true
	}
	return collection{}, false
}

func (c collection) len() int {
	if c.value.IsValid() {
		return c.value.Len()
	}
	return len(c.array) + len(c.object)
}

func (c collection) at(i int) any {
	if c.value.IsValid() {
		return c.value.Index(i).Interface()
	}
	return c.array[i]
}

func (c collection) get(key string) (any, bool) {
	if c.value.IsValid() {
		value := c.value.MapIndex(reflect.ValueOf(key).Convert(c.value.Type().Key()))
		if value.IsValid() {
			return value.Interface(), true
		}
		return nil, false
	}
	value, ok := c.object[key]
	return value, ok
}

func (c collection) eachKey(fn func(string) error) error {
	if c.value.IsValid() {
		iter := c.value.MapRange()
		for iter.Next() {
			if err := fn(iter.Key().String()); err != nil {
				return err
			}
		}
	} else {
		for key := range c.object {
			if err := fn(key); err != nil {
				return err
			}
		}
	}
	return nil
}

func (c collection) sortedKeys(b *budget) ([]string, error) {
	if err := b.work(c.len()); err != nil {
		return nil, err
	}
	keys := make([]string, 0, c.len())
	err := c.eachKey(func(key string) error {
		keys = append(keys, key)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return keys, stableSort(keys, b, compareStrings)
}

func compareStrings(a, b string, work *budget) (int, error) {
	if err := work.scan(min(len(a), len(b))); err != nil {
		return 0, err
	}
	return strings.Compare(a, b), nil
}

// IsTruthy reports JMESPath truthiness. For example, 0 is true and []any{} is false.
// PHP equivalent: JmesPath\Utils::isTruthy().
func IsTruthy(v any) bool {
	if v == nil {
		return false
	}
	if s, ok := stringValue(v); ok {
		return s != ""
	}
	if a, ok := arrayValue(v); ok {
		return a.len() != 0
	}
	if o, ok := objectValue(v); ok {
		return o.len() != 0
	}
	if r := reflect.ValueOf(v); r.Kind() == reflect.Bool {
		return r.Bool()
	}
	return true
}

// Equal compares JSON values within the default resource limits. For example,
// Equal(1, 1.0) is true. PHP equivalent: JmesPath\Utils::isEqual().
func Equal(a, b any) bool {
	equal, err := equalBudgeted(a, b, newBudget(context.Background(), DefaultLimits()), 1)
	return err == nil && equal
}

func equalBudgeted(a, b any, work *budget, depth int) (bool, error) {
	if err := work.depth(depth); err != nil {
		return false, err
	}
	if err := work.work(1); err != nil {
		return false, err
	}
	at, aerr := typeBudgeted(a, work)
	bt, berr := typeBudgeted(b, work)
	for _, err := range []error{aerr, berr} {
		if err != nil {
			return false, err
		}
	}
	if at != bt {
		return false, nil
	}
	switch at {
	case "null":
		return true, nil
	case "boolean":
		return reflect.ValueOf(a).Bool() == reflect.ValueOf(b).Bool(), nil
	case "string":
		left, _ := stringValue(a)
		right, _ := stringValue(b)
		if len(left) != len(right) {
			return false, nil
		}
		order, err := compareStrings(left, right, work)
		return order == 0, err
	case "number":
		return compareNumbers(asNumber(a), asNumber(b)) == 0, nil
	case "array":
		left, _ := arrayValue(a)
		right, _ := arrayValue(b)
		if left.len() != right.len() {
			return false, nil
		}
		for i := 0; i < left.len(); i++ {
			same, err := equalBudgeted(left.at(i), right.at(i), work, depth+1)
			if err != nil || !same {
				return same, err
			}
		}
		return true, nil
	case "object":
		left, _ := objectValue(a)
		right, _ := objectValue(b)
		if left.len() != right.len() {
			return false, nil
		}
		keys, err := left.sortedKeys(work)
		if err != nil {
			return false, err
		}
		for _, key := range keys {
			if err := work.scan(len(key)); err != nil {
				return false, err
			}
			rightValue, present := right.get(key)
			if !present {
				return false, nil
			}
			leftValue, _ := left.get(key)
			same, err := equalBudgeted(leftValue, rightValue, work, depth+1)
			if err != nil || !same {
				return same, err
			}
		}
		return true, nil
	default:
		return false, nil
	}
}

type number struct {
	magnitude uint64
	fraction  float64
	negative  bool
	floating  bool
}

func finite(f float64) bool { return !math.IsNaN(f) && !math.IsInf(f, 0) }

func asNumber(v any) number {
	if n, ok := v.(json.Number); ok {
		v = parseJSONNumber(string(n))
	}
	r := reflect.ValueOf(v)
	switch r.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		i := r.Int()
		if i < 0 {
			return number{negative: true, magnitude: uint64(-(i + 1)) + 1}
		}
		return number{magnitude: uint64(i)}
	case reflect.Float32, reflect.Float64:
		f := r.Float()
		return number{floating: true, negative: f < 0, fraction: math.Abs(f)}
	default:
		return number{magnitude: r.Uint()}
	}
}

func (n number) float() float64 {
	f := n.fraction
	if !n.floating {
		f = float64(n.magnitude)
	}
	if n.negative {
		return -f
	}
	return f
}

func (n number) value() any {
	switch {
	case n.floating:
		return n.float()
	case n.negative:
		return -int64(n.magnitude-1) - 1
	case n.magnitude <= math.MaxInt64:
		return int64(n.magnitude)
	default:
		return n.magnitude
	}
}

func compareNumbers(a, b number) int {
	if a.negative != b.negative {
		if a.negative {
			return -1
		}
		return 1
	}
	if a.negative {
		return compareMagnitudes(b, a)
	}
	return compareMagnitudes(a, b)
}

func compareMagnitudes(a, b number) int {
	switch {
	case !a.floating && !b.floating:
		return cmp.Compare(a.magnitude, b.magnitude)
	case a.floating && b.floating:
		return cmp.Compare(a.fraction, b.fraction)
	case a.floating:
		return -compareMagnitudes(b, a)
	case b.fraction >= 0x1p64:
		return -1
	default:
		whole := uint64(b.fraction)
		order := cmp.Compare(a.magnitude, whole)
		if order == 0 && b.fraction != math.Trunc(b.fraction) {
			return -1
		}
		return order
	}
}

func parseJSONNumber(s string) any {
	if !jsonNumberGrammar(s) {
		return nil
	}
	return decodeNumber(s, true)
}

func decodeNumber(s string, allowUnsigned bool) any {
	if i, err := strconv.ParseInt(s, 10, 64); err == nil {
		return i
	}
	if allowUnsigned {
		if u, err := strconv.ParseUint(s, 10, 64); err == nil {
			return u
		}
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || !finite(f) {
		return nil
	}
	return f
}

func jsonNumberGrammar(s string) bool {
	i := 0
	if i < len(s) && s[i] == '-' {
		i++
	}
	if i == len(s) || !digit(s[i]) {
		return false
	}
	if s[i] == '0' {
		i++
	} else {
		i = digitsEnd(s, i)
	}
	if i < len(s) && s[i] == '.' {
		start := i + 1
		i = digitsEnd(s, start)
		if i == start {
			return false
		}
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		i++
		if i < len(s) && (s[i] == '+' || s[i] == '-') {
			i++
		}
		start := i
		i = digitsEnd(s, i)
		if i == start {
			return false
		}
	}
	return i == len(s)
}

func digitsEnd(s string, i int) int {
	for i < len(s) && digit(s[i]) {
		i++
	}
	return i
}

func cloneLiteral(v any) any {
	switch v := v.(type) {
	case []any:
		result := make([]any, len(v))
		for i, child := range v {
			result[i] = cloneLiteral(child)
		}
		return result
	case map[string]any:
		result := make(map[string]any, len(v))
		for key, child := range v {
			result[key] = cloneLiteral(child)
		}
		return result
	default:
		return v
	}
}

func stableSort[T any](items []T, b *budget, compare func(T, T, *budget) (int, error)) error {
	var err error
	slices.SortStableFunc(items, func(a, c T) int {
		if err != nil {
			return 0
		}
		var order int
		order, err = compare(a, c, b)
		return order
	})
	return err
}
