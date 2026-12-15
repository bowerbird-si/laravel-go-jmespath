package jmespath

import (
	"errors"
	"math"
	"math/big"
	"reflect"
	"strings"
	"unicode/utf8"
)

type signature struct {
	args     []string
	variadic bool
}

var signatures = map[string]signature{
	"abs":         {args: []string{"number"}},
	"avg":         {args: []string{"array"}},
	"ceil":        {args: []string{"number"}},
	"contains":    {args: []string{"array|string", "any"}},
	"ends_with":   {args: []string{"string", "string"}},
	"floor":       {args: []string{"number"}},
	"join":        {args: []string{"string", "array"}},
	"keys":        {args: []string{"object"}},
	"length":      {args: []string{"array|object|string"}},
	"map":         {args: []string{"expression", "array"}},
	"max":         {args: []string{"array"}},
	"max_by":      {args: []string{"array", "expression"}},
	"merge":       {args: []string{"object"}, variadic: true},
	"min":         {args: []string{"array"}},
	"min_by":      {args: []string{"array", "expression"}},
	"not_null":    {args: []string{"any"}, variadic: true},
	"reverse":     {args: []string{"array|string"}},
	"sort":        {args: []string{"array"}},
	"sort_by":     {args: []string{"array", "expression"}},
	"starts_with": {args: []string{"string", "string"}},
	"sum":         {args: []string{"array"}},
	"to_array":    {args: []string{"any"}},
	"to_number":   {args: []string{"any"}},
	"to_string":   {args: []string{"any"}},
	"type":        {args: []string{"any"}},
	"values":      {args: []string{"object"}},
}

func (e evaluator) call(name string, args []any) (any, error) {
	if err := e.budget.scan(len(name)); err != nil {
		return nil, err
	}
	if custom, ok := e.functions[name]; ok {
		guard := &boundEval{active: true, ev: e}
		callArgs := make([]any, len(args))
		for i, arg := range args {
			rebound, _, err := rebindCustomValue(arg, guard, 1, e.budget)
			if err != nil {
				return nil, err
			}
			callArgs[i] = rebound
		}
		defer func() {
			guard.mu.Lock()
			guard.active = false
			guard.mu.Unlock()
		}()
		return custom(callArgs)
	}
	sig, ok := signatures[name]
	if !ok {
		return nil, fail(ErrUnknownFunction, "function is not registered")
	}
	if len(args) < len(sig.args) || !sig.variadic && len(args) != len(sig.args) {
		return nil, fail(ErrInvalidArity, "incorrect number of arguments to "+name)
	}
	b := e.budget
	for i, arg := range args {
		expected := sig.args[min(i, len(sig.args)-1)]
		if expected != "any" {
			kind, err := typeBudgeted(arg, b)
			if err != nil {
				return nil, err
			}
			if !strings.Contains("|"+expected+"|", "|"+kind+"|") {
				return nil, fail(ErrInvalidType, name+" expects "+expected)
			}
		}
	}

	switch name {
	case "abs", "ceil", "floor":
		n := asNumber(args[0])
		switch name {
		case "abs":
			n.negative = false
		case "ceil":
			if n.floating {
				return math.Ceil(n.float()), nil
			}
		case "floor":
			if n.floating {
				return math.Floor(n.float()), nil
			}
		}
		return n.value(), nil
	case "avg", "sum":
		a, _ := arrayValue(args[0])
		return aggregateNumbers(a, name == "avg", b)
	case "contains":
		return contains(args[0], args[1], b)
	case "ends_with", "starts_with":
		s, _ := stringValue(args[0])
		part, _ := stringValue(args[1])
		if len(part) > len(s) {
			return false, nil
		}
		if err := b.scan(len(part)); err != nil {
			return nil, err
		}
		if name == "ends_with" {
			return strings.HasSuffix(s, part), nil
		}
		return strings.HasPrefix(s, part), nil
	case "join":
		sep, _ := stringValue(args[0])
		a, _ := arrayValue(args[1])
		return joinStrings(sep, a, b)
	case "keys", "values":
		obj, _ := objectValue(args[0])
		return objectEntries(obj, name == "keys", b)
	case "length":
		return valueLength(args[0], b)
	case "map":
		a, _ := arrayValue(args[1])
		return mapValues(e, args[0].(*ExpRef), a)
	case "merge":
		return mergeObjects(args, b)
	case "not_null":
		for _, v := range args {
			if v != nil {
				return v, nil
			}
		}
		return nil, nil
	case "reverse":
		return sliceValue(args[0], sliceBounds{
			values: [3]int64{2: -1}, present: [3]bool{2: true},
		}, b)
	case "max", "min", "sort", "max_by", "min_by", "sort_by":
		a, _ := arrayValue(args[0])
		var ref *ExpRef
		if len(args) == 2 {
			ref = args[1].(*ExpRef)
		}
		return orderValues(e, name, a, ref)
	case "to_array":
		if _, ok := arrayValue(args[0]); ok {
			return args[0], nil
		}
		if err := b.allocate(1); err != nil {
			return nil, err
		}
		return []any{args[0]}, nil
	case "to_number":
		if s, ok := stringValue(args[0]); ok {
			if err := b.scan(len(s)); err != nil {
				return nil, err
			}
			if !jsonNumberGrammar(s) {
				return nil, nil
			}
			return decodeNumber(s, false), nil
		}
		kind, err := typeBudgeted(args[0], b)
		if kind == "number" {
			return args[0], nil
		}
		if err != nil && !errors.Is(err, ErrInvalidType) {
			return nil, err
		}
		return nil, nil
	case "to_string":
		if s, ok := stringValue(args[0]); ok {
			return s, nil
		}
		return encodeJSON(args[0], b)
	case "type":
		return typeBudgeted(args[0], b)
	default:
		return nil, fail(ErrUnknownFunction, "function is not registered")
	}
}

func aggregateNumbers(a collection, average bool, b *budget) (any, error) {
	if average && a.len() == 0 {
		return nil, nil
	}
	var total, integer big.Int
	var fractional float64
	floating := false
	for i := 0; i < a.len(); i++ {
		if err := b.work(1); err != nil {
			return nil, err
		}
		v := a.at(i)
		kind, err := typeBudgeted(v, b)
		if err != nil {
			return nil, err
		}
		if kind != "number" {
			return nil, fail(ErrInvalidType, "expected an array of numbers")
		}
		n := asNumber(v)
		if n.floating {
			floating = true
			fractional += n.float()
		} else {
			integer.SetUint64(n.magnitude)
			if n.negative {
				integer.Neg(&integer)
			}
			total.Add(&total, &integer)
		}
	}
	if !floating && !average {
		if total.IsInt64() {
			return total.Int64(), nil
		}
		if total.IsUint64() {
			return total.Uint64(), nil
		}
	}
	sum, _ := total.Float64()
	sum += fractional
	if average {
		sum /= float64(a.len())
	}
	if !finite(sum) {
		return nil, fail(ErrInvalidValue, "numeric aggregate is out of range")
	}
	return sum, nil
}

func contains(subject, search any, b *budget) (any, error) {
	if s, ok := stringValue(subject); ok {
		part, ok := stringValue(search)
		if !ok || len(part) > len(s) {
			return false, nil
		}
		if part == "" {
			return true, nil
		}
		if err := b.scan(len(s)); err != nil {
			return nil, err
		}
		return strings.Contains(s, part), nil
	}
	a, _ := arrayValue(subject)
	for i := 0; i < a.len(); i++ {
		same, err := equalBudgeted(a.at(i), search, b, 1)
		if err != nil || same {
			return same, err
		}
	}
	return false, nil
}

func joinStrings(sep string, a collection, b *budget) (any, error) {
	var out strings.Builder
	for i := 0; i < a.len(); i++ {
		if err := b.work(1); err != nil {
			return nil, err
		}
		s, ok := stringValue(a.at(i))
		if !ok {
			return nil, fail(ErrInvalidType, "join expects an array of strings")
		}
		if i > 0 {
			if err := b.write(len(sep)); err != nil {
				return nil, err
			}
			out.WriteString(sep)
		}
		if err := b.write(len(s)); err != nil {
			return nil, err
		}
		out.WriteString(s)
	}
	return out.String(), nil
}

func objectEntries(obj collection, keysOnly bool, b *budget) (any, error) {
	if err := b.allocate(obj.len()); err != nil {
		return nil, err
	}
	keys, err := obj.sortedKeys(b)
	if err != nil {
		return nil, err
	}
	out := make([]any, len(keys))
	for i, key := range keys {
		if keysOnly {
			out[i] = key
		} else {
			if err := b.scan(len(key)); err != nil {
				return nil, err
			}
			out[i], _ = obj.get(key)
		}
	}
	return out, nil
}

func valueLength(v any, b *budget) (any, error) {
	if s, ok := stringValue(v); ok {
		if err := b.scan(len(s)); err != nil {
			return nil, err
		}
		return utf8.RuneCountInString(s), nil
	}
	if a, ok := arrayValue(v); ok {
		return a.len(), nil
	}
	obj, _ := objectValue(v)
	return obj.len(), nil
}

func mapValues(e evaluator, ref *ExpRef, a collection) (any, error) {
	b := e.budget
	if err := b.allocate(a.len()); err != nil {
		return nil, err
	}
	if err := b.work(a.len()); err != nil {
		return nil, err
	}
	out := make([]any, a.len())
	for i := range out {
		v, err := e.evalRef(ref, a.at(i))
		if err != nil {
			return nil, err
		}
		out[i] = v
	}
	return out, nil
}

func mergeObjects(args []any, b *budget) (any, error) {
	out := make(map[string]any)
	for _, arg := range args {
		obj, _ := objectValue(arg)
		err := obj.eachKey(func(key string) error {
			if err := b.scan(len(key)); err != nil {
				return err
			}
			if _, exists := out[key]; !exists {
				if err := b.allocate(1); err != nil {
					return err
				}
			}
			out[key], _ = obj.get(key)
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

type sortItem struct {
	value any
	text  string
	num   number
}

func orderValues(e evaluator, name string, a collection, ref *ExpRef) (any, error) {
	b := e.budget
	sortAll := name == "sort" || name == "sort_by"
	maximum := name == "max" || name == "max_by"
	var items []sortItem
	if sortAll {
		if err := b.allocate(a.len()); err != nil {
			return nil, err
		}
		if err := b.work(a.len()); err != nil {
			return nil, err
		}
		items = make([]sortItem, 0, a.len())
	}
	var best sortItem
	var expected string
	compare := func(a, c sortItem, w *budget) (int, error) {
		if expected == "string" {
			return compareStrings(a.text, c.text, w)
		}
		return compareNumbers(a.num, c.num), w.work(1)
	}
	for i := 0; i < a.len(); i++ {
		if err := b.work(1); err != nil {
			return nil, err
		}
		value := a.at(i)
		key := value
		if ref != nil {
			var err error
			key, err = e.evalRef(ref, value)
			if err != nil {
				return nil, err
			}
		}
		kind, err := typeBudgeted(key, b)
		if err != nil {
			return nil, err
		}
		if i == 0 {
			expected = kind
		}
		if kind != expected || kind != "number" && kind != "string" {
			return nil, fail(ErrInvalidType, name+" expects all numbers or all strings as ordering keys")
		}
		item := sortItem{value: value}
		if kind == "number" {
			item.num = asNumber(key)
		} else {
			item.text, _ = stringValue(key)
		}
		switch {
		case sortAll:
			items = append(items, item)
		case i == 0:
			best = item
		default:
			order, err := compare(item, best, b)
			if err != nil {
				return nil, err
			}
			if maximum && order > 0 || !maximum && order < 0 {
				best = item
			}
		}
	}
	if !sortAll {
		return best.value, nil
	}
	if err := stableSort(items, b, compare); err != nil {
		return nil, err
	}
	out := make([]any, len(items))
	for i, item := range items {
		out[i] = item.value
	}
	return out, nil
}

// rebindCustomValue binds any top-level or nested *ExpRef values inside
// CustomFunc arguments to guard so synchronous invocations share the active
// evaluation budget and context. Containers without any nested *ExpRef are
// returned unmodified.
func rebindCustomValue(v any, guard *boundEval, depth int, b *budget) (any, bool, error) {
	if v == nil {
		return nil, false, nil
	}
	if ref, ok := v.(*ExpRef); ok {
		if ref == nil {
			return nil, false, nil
		}
		return &ExpRef{
			node:      ref.node,
			scope:     ref.scope,
			limits:    guard.ev.budget.limits,
			functions: guard.ev.functions,
			bound:     guard,
		}, true, nil
	}
	switch x := v.(type) {
	case bool, string, int, int8, int16, int32, int64,
		uint, uint8, uint16, uint32, uint64, uintptr, float32, float64:
		return v, false, nil
	case []any:
		if len(x) == 0 {
			return x, false, nil
		}
		if err := b.depth(depth); err != nil {
			return nil, false, err
		}
		var cloned []any
		for i, elem := range x {
			if err := b.work(1); err != nil {
				return nil, false, err
			}
			rebound, changed, err := rebindCustomValue(elem, guard, depth+1, b)
			if err != nil {
				return nil, false, err
			}
			if changed && cloned == nil {
				cloned = make([]any, len(x))
				copy(cloned, x[:i])
			}
			if cloned != nil {
				cloned[i] = rebound
			}
		}
		if cloned != nil {
			return cloned, true, nil
		}
		return x, false, nil
	case map[string]any:
		if len(x) == 0 {
			return x, false, nil
		}
		if err := b.depth(depth); err != nil {
			return nil, false, err
		}
		var cloned map[string]any
		for k, val := range x {
			if err := b.work(1); err != nil {
				return nil, false, err
			}
			rebound, changed, err := rebindCustomValue(val, guard, depth+1, b)
			if err != nil {
				return nil, false, err
			}
			if changed && cloned == nil {
				cloned = make(map[string]any, len(x))
				for okKey, okVal := range x {
					cloned[okKey] = okVal
				}
			}
			if cloned != nil {
				cloned[k] = rebound
			}
		}
		if cloned != nil {
			return cloned, true, nil
		}
		return x, false, nil
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Slice:
		n := rv.Len()
		if n == 0 {
			return v, false, nil
		}
		elemType := rv.Type().Elem()
		if elemType.Kind() != reflect.Interface && elemType != reflect.TypeFor[*ExpRef]() &&
			elemType.Kind() != reflect.Slice && elemType.Kind() != reflect.Map {
			return v, false, nil
		}
		if err := b.depth(depth); err != nil {
			return nil, false, err
		}
		var cloned []any
		for i := range n {
			if err := b.work(1); err != nil {
				return nil, false, err
			}
			elem := rv.Index(i).Interface()
			rebound, changed, err := rebindCustomValue(elem, guard, depth+1, b)
			if err != nil {
				return nil, false, err
			}
			if changed && cloned == nil {
				cloned = make([]any, n)
				for j := range i {
					cloned[j] = rv.Index(j).Interface()
				}
			}
			if cloned != nil {
				cloned[i] = rebound
			}
		}
		if cloned != nil {
			return cloned, true, nil
		}
		return v, false, nil
	case reflect.Map:
		if rv.Type().Key().Kind() != reflect.String || rv.Len() == 0 {
			return v, false, nil
		}
		valType := rv.Type().Elem()
		if valType.Kind() != reflect.Interface && valType != reflect.TypeFor[*ExpRef]() &&
			valType.Kind() != reflect.Slice && valType.Kind() != reflect.Map {
			return v, false, nil
		}
		if err := b.depth(depth); err != nil {
			return nil, false, err
		}
		var cloned map[string]any
		iter := rv.MapRange()
		for iter.Next() {
			if err := b.work(1); err != nil {
				return nil, false, err
			}
			k := iter.Key().String()
			val := iter.Value().Interface()
			rebound, changed, err := rebindCustomValue(val, guard, depth+1, b)
			if err != nil {
				return nil, false, err
			}
			if changed && cloned == nil {
				cloned = make(map[string]any, rv.Len())
				copyIter := rv.MapRange()
				for copyIter.Next() {
					cloned[copyIter.Key().String()] = copyIter.Value().Interface()
				}
			}
			if cloned != nil {
				cloned[k] = rebound
			}
		}
		if cloned != nil {
			return cloned, true, nil
		}
		return v, false, nil
	}
	return v, false, nil
}
