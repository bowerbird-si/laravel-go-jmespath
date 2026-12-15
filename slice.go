package jmespath

import (
	"context"
	"strings"
	"unicode/utf8"
)

// Slice extracts array elements or string runes using inclusive start,
// exclusive stop, and an optional step. Nil endpoints use the direction's
// defaults. For example, Slice([]int{1, 2}, nil, nil, nil) copies both elements.
// PHP equivalent: JmesPath\Utils::slice().
func Slice(value any, start, stop, step *int) (any, error) {
	if _, isStr := stringValue(value); !isStr {
		if _, isArr := arrayValue(value); !isArr {
			return nil, fail(ErrInvalidType, "slice expects a string or array")
		}
	}
	var bounds sliceBounds
	for i, v := range []*int{start, stop, step} {
		if v != nil {
			bounds.values[i], bounds.present[i] = int64(*v), true
		}
	}
	b := newBudget(context.Background(), DefaultLimits())
	result, err := sliceValue(value, bounds, b)
	if err != nil {
		return nil, err
	}
	if err := validateOutput(result, b); err != nil {
		return nil, err
	}
	return result, nil
}

func sliceRange(length int, bounds sliceBounds) (start, step int64, count int, err error) {
	step = 1
	if bounds.present[2] {
		step = bounds.values[2]
	}
	if step == 0 {
		return 0, 0, 0, fail(ErrInvalidValue, "slice step cannot be zero")
	}

	n := int64(length)
	lower, upper := int64(0), n
	start, stop := lower, upper
	if step < 0 {
		lower, upper = -1, n-1
		start, stop = upper, lower
	}
	if bounds.present[0] {
		start = clampEndpoint(bounds.values[0], n, lower, upper)
	}
	if bounds.present[1] {
		stop = clampEndpoint(bounds.values[1], n, lower, upper)
	}

	if step > 0 && start < stop {
		count = int(1 + (stop-start-1)/step)
	} else if step < 0 && start > stop {
		stride := uint64(-(step + 1)) + 1
		count = int(1 + uint64(start-stop-1)/stride)
	}
	return start, step, count, nil
}

func clampEndpoint(value, length, lower, upper int64) int64 {
	if value < 0 {
		value += length
	}
	return min(max(value, lower), upper)
}

func sliceValue(value any, bounds sliceBounds, b *budget) (any, error) {
	if bounds.present[2] && bounds.values[2] == 0 {
		return nil, fail(ErrInvalidValue, "slice step cannot be zero")
	}
	if s, ok := stringValue(value); ok {
		return sliceString(s, bounds, b)
	}
	a, ok := arrayValue(value)
	if !ok {
		return nil, nil
	}
	start, step, count, err := sliceRange(a.len(), bounds)
	if err != nil {
		return nil, err
	}
	if err := b.allocate(count); err != nil {
		return nil, err
	}
	out := make([]any, count)
	for i := range out {
		if err := b.work(1); err != nil {
			return nil, err
		}
		out[i] = a.at(int(start))
		if i+1 < count {
			start += step
		}
	}
	return out, nil
}

func sliceString(s string, bounds sliceBounds, b *budget) (any, error) {
	if err := b.scan(len(s)); err != nil {
		return nil, err
	}
	length := utf8.RuneCountInString(s)
	next, step, remaining, err := sliceRange(length, bounds)
	if err != nil {
		return nil, err
	}
	var out strings.Builder
	index := int64(0)
	if step < 0 {
		index = int64(length) - 1
	}
	for remaining > 0 {
		if err := b.work(1); err != nil {
			return nil, err
		}
		var r rune
		var size int
		if step > 0 {
			r, size = utf8.DecodeRuneInString(s)
			s = s[size:]
		} else {
			r, size = utf8.DecodeLastRuneInString(s)
			s = s[:len(s)-size]
		}
		if index == next {
			if err := b.write(utf8.RuneLen(r)); err != nil {
				return nil, err
			}
			out.WriteRune(r)
			remaining--
			if remaining > 0 {
				next += step
			}
		}
		if step > 0 {
			index++
		} else {
			index--
		}
	}
	return out.String(), nil
}
