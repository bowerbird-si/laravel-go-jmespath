# Troubleshooting

Diagnose common syntax, type, arity, resource-limit, and Laravel startup errors returned by `laravel-go-jmespath`.

## Error categories

All query and limit errors wrap typed sentinel values checked with `errors.Is`:

| Sentinel | Meaning | Typical fix |
| --- | --- | --- |
| `jmespath.ErrSyntax` | Invalid query syntax or invalid JSON in `SearchJSON` | Check `jerr.Position` via `errors.As(err, &jerr)`; verify quotes and brackets |
| `jmespath.ErrInvalidType` | Wrong argument type or unsupported Go type (struct, channel, `NaN`/`Inf`) | Convert Go structs via `SearchJSON` or `map[string]any`; check empty `[]` vs `{}` |
| `jmespath.ErrInvalidArity` | Wrong number of arguments passed to a function | Verify function signature (`not_null` and `merge` require at least 1 argument) |
| `jmespath.ErrInvalidValue` | Zero slice step (`[::0]`) or invalid `Limits` / option configuration | Use a non-zero slice step; start from `jmespath.DefaultLimits()` |
| `jmespath.ErrUnknownFunction` | Called a function name that is not built-in or registered | Check spelling or register the function via `WithFunction` / `Config.Functions` |
| `jmespath.ErrUndefinedVariable` | Referenced `$var` outside any active `let` or `WithScope` binding | Check lexical scope; sibling bindings in one `let` cannot see each other |
| `jmespath.ErrLimitExceeded` | Any resource bound was hit (`ErrExpressionTooLong`, `ErrTokenLimitExceeded`, `ErrDepthLimitExceeded`, `ErrStepLimitExceeded`, `ErrOutputLimitExceeded`, `ErrInputTooLarge`) | Reject untrusted query or raise the specific field in `Limits` for trusted workloads |

## Common symptoms

### `invalid JMESPath type` when calling `values` or `merge` on `[]`

**Cause:** In Go, an empty slice `[]any{}` is a JSON array, not a JSON object. Unlike PHP associative arrays, `values` and `merge` accept only objects (`map[string]any` or `map[string]T`).

**Fix:** Pass `map[string]any{}` (or `` `{}` `` in JMESPath literals) for empty JSON objects.

### `invalid JMESPath type` when passing a Go struct to `Search`

**Cause:** `jmespath` evaluates JSON-shaped values (`map[string]any`, `[]any`, primitives, typed slices, string-keyed maps) and rejects arbitrary structs to avoid exposing unexported fields or following arbitrary struct graphs.

**Fix:** Marshal the struct to JSON and call `jmespath.SearchJSON`, or pass a `map[string]any`.

### `invalid JMESPath value` when constructing a `Runtime` with `&jmespath.Limits{MaxDepth: 32}`

**Cause:** Unspecified fields in a literal `Limits` struct default to `0`, and `Limits.Validate()` rejects zero values for positive-only limits so callers cannot accidentally disable bounds.

**Fix:** Start from `jmespath.DefaultLimits()` and override specific fields, or use `jmespath.WithMaxDepth(32)`.

### Expression `text[1:4]` returns `nil` instead of a substring

**Cause:** Per the JMESPath specification and `mtdowling/jmespath.php` 2.11.0, slice expressions wrap in an array projection that yields `nil` for strings.

**Fix:** Call `jmespath.Slice(text, start, stop, step)` directly when you want UTF-8 rune slicing of a Go string.

### Laravel application fails to start after setting `JMESPATH_*`

**Cause:** `laraveljmespath.Package.Register` fails closed if any `JMESPATH_*` environment variable is not a valid integer in range (positive for limits, non-negative for `JMESPATH_CACHE_SIZE`).

**Fix:** Check the startup error message and correct the environment variable value.

### `laraveljmespath.From(ctx)` panics

**Cause:** `ctx` does not belong to an application that registered `laraveljmespath.New()` in `laravel.Options.Packages`.

**Fix:** Add `laraveljmespath.New()` to `laravel.Options.Packages` and pass the request or app context.
