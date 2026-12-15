# Expressions and functions

Reference for the JMESPath query syntax, JEP-18 lexical variable bindings, Go value semantics, and all 26 built-in functions supported by `laravel-go-jmespath`.

## Expression language

`jmespath` implements the JMESPath specification plus JEP-18 lexical scoping from `mtdowling/jmespath.php` 2.11.0:

| Construct | Example | Behaviour |
| --- | --- | --- |
| Identifiers and subexpressions | `foo.bar`, `"foo.bar"`, `@` | Field lookup on objects; missing keys or non-objects return `nil` |
| Raw and JSON literals | `'raw\'text'`, `` `[1, 2]` `` | Raw strings unescape only `\'`; backticks decode JSON literals |
| Array indexing and slicing | `items[0]`, `items[-1]`, `items[1:4:2]` | Negative indices count from the end; slice step `0` returns `ErrInvalidValue` |
| Projections | `items[*].name`, `obj.*.id`, `nested[]` | List wildcards, object wildcards, and flattening; `nil` results are omitted |
| Filters and comparators | `items[?price >= `10` && active]` | `==`, `!=`, `<`, `<=`, `>`, `>=` (ordering returns `nil` for non-numbers) |
| Logical operators | `a || b`, `a && b`, `!a` | Short-circuit evaluation using JMESPath truthiness (`0`, `0.0`, `"0"` are truthy) |
| Pipes | `items[*].name \| [0]` | Stops the current projection and passes the projected list to the right side |
| Multiselect list and hash | `items[*].[name, id]`, `{n: name, a: age}` | Evaluates to `nil` when current node is `nil`; ends active projections |
| Expression references | `sort_by(items, &age)` | Deferred subexpression passed to higher-order functions (`map`, `sort_by`, `max_by`, `min_by`) |
| `let` bindings (JEP-18) | `let $x = top in items[*].[name, $x]` | Binds `$var` lexically; bindings evaluate in the outer scope; `&expr` captures scope |

## Built-in functions

All 26 standard JMESPath functions are built in:

| Category | Functions |
| --- | --- |
| Numbers | `abs`, `avg`, `ceil`, `floor`, `sum` |
| Strings | `contains`, `ends_with`, `join`, `length`, `reverse`, `starts_with` |
| Collections | `keys`, `merge`, `values` |
| Ordering and higher-order | `map`, `max`, `max_by`, `min`, `min_by`, `sort`, `sort_by` |
| Types and conversions | `not_null`, `to_array`, `to_number`, `to_string`, `type` |

Key behavioural guarantees verified against PHP 2.11.0 fixtures:

- `sort` and `sort_by` are stable and compare strings by Unicode code point and numbers numerically.
- `max_by` and `min_by` evaluate their key expression once per element and return the first element on ties.
- `avg`, `sum`, `join`, `max`, `min`, `sort`, `sort_by`, `max_by`, and `min_by` validate element types even on single-element arrays.
- `to_number` accepts only RFC 8259 JSON number strings (no leading `+`, leading zeros like `"01"`, whitespace, hex, or non-finite values) and returns `nil` otherwise.
- `length` and `reverse` operate on UTF-8 runes for strings; `jmespath.Slice` slices slices and UTF-8 strings by rune while expression-level `str[1:4]` returns `nil` per the JMESPath specification.
- Object projections (`*`), `keys`, `values`, and `to_string` iterate Go map keys in sorted order for deterministic output.

## Go data types and helpers

The evaluator accepts standard `encoding/json` values (`nil`, `bool`, `string`, `float64`, `json.Number`, `[]any`, `map[string]any`), all Go integer and unsigned integer types, `float32`, typed slices (`[]T`), and string-keyed maps (`map[string]T`). Unsupported Go values (such as structs, channels, or non-finite floats `NaN`/`Inf`) return `ErrInvalidType` when inspected by type-checked operations.

Direct utility helpers mirror `JmesPath\Utils`:

- `jmespath.TypeOf(v)` returns `"number"`, `"string"`, `"boolean"`, `"array"`, `"object"`, `"null"`, or `"expression"`.
- `jmespath.IsTruthy(v)` applies JMESPath truthiness (`false`, `nil`, `""`, empty slice, and empty map are falsy; `0`, `0.0`, and `"0"` are truthy).
- `jmespath.Equal(a, b)` performs JSON-semantic equality (`int64(1)` equals `float64(1.0)`; object key order is ignored; empty slice `[]any{}` does not equal empty map `map[string]any{}`).
- `jmespath.Slice(value, start, stop, step)` slices arrays or UTF-8 strings directly.
