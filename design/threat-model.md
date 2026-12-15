# Threat model

`laravel-go-jmespath` parses and evaluates JMESPath query expressions against JSON-like documents. Both the query expression and the JSON document may come from untrusted sources (for example, API query parameters, user-authored webhook filters, or third-party JSON payloads).

## Trust boundaries

| Trusted | Untrusted |
| --- | --- |
| Application configuration (`Limits`, `Runtime` options, `laraveljmespath.Config`, registered custom functions) | JMESPath query expressions supplied by callers or end users |
| Go runtime and standard library (`encoding/json`, `slices`, `unicode/utf8`) | JSON payloads and Go map/slice data structures passed to `Search`, `SearchJSON`, or `Expression.Search` |

Adversaries:

- A remote caller submitting crafted JMESPath expressions designed to trigger parser stack overflow, lexer token explosion, exponential AST evaluation blowup (for example nested projections, nested multi-selects, or `let` variable DAG amplification), oversized slice/string allocations, or panics.
- A remote caller submitting deeply nested, huge, or cyclic JSON/data structures, non-finite floating-point values, or extreme slice bounds (`math.MinInt64`/`math.MaxInt64`, step `0`).
- A caller supplying malformed UTF-8, invalid JSON literals, or unescaped characters inside expressions or raw strings.

## Assets

- Worker CPU availability: every parse and evaluation must finish within bounded time and respect `context.Context` cancellation.
- Worker memory and stack integrity: untrusted queries and data must never trigger stack overflow, panic, integer overflow, or unbounded heap allocation.
- Process integrity: expressions are compiled exclusively to immutable in-memory ASTs. No source code is emitted to disk or dynamically loaded.
- Error confidentiality: validation rules and HTTP-facing helpers must avoid echoing raw untrusted document contents or internal paths in error messages.

## Threats and mitigations

| Threat | Mitigation | Where |
| --- | --- | --- |
| Oversized expressions and lexer memory exhaustion | `Limits.MaxExpressionBytes` (default 64 KiB) is checked before lexing, and `Limits.MaxTokens` (default 4,096) is checked as each token is emitted. | `limits.go`, `lexer.go` |
| Parser stack overflow via deeply nested parentheses, unary operators, filters, `let` bindings, or JSON literals | `Limits.MaxDepth` (default 64) bounds every recursive parser production (`expr`, `nud_*`, `led_*`, projections, multi-selects, `let`) and JSON literal nesting depth is validated before JSON decoding. | `parser.go`, `lexer.go` |
| Evaluation CPU exhaustion via nested projections, filters, sorts, or `let` DAG amplification | `Limits.MaxSteps` (default 100,000) is charged on every AST node dispatch, projection/filter/flatten/slice iteration, equality comparison step, sort comparison, and `to_string` traversal step. `SearchContext` checks `ctx.Err()` periodically during evaluation. | `interpreter.go`, `functions.go`, `value.go` |
| Evaluation stack overflow via deep ASTs, deep JSON documents, or cyclic Go data graphs | `Limits.MaxDepth` (default 64) bounds AST evaluation recursion, `Equal` recursion, and `to_string` JSON serialization recursion. | `interpreter.go`, `value.go`, `functions.go` |
| Memory amplification via multi-selects, `let` DAG expansion, `flatten`, `slice`, `join`, `merge`, `reverse`, or `to_string` | `Limits.MaxOutputElements` (default 65,536) bounds total constructed slice/map elements per evaluation. `Limits.MaxOutputBytes` (default 4 MiB) bounds total string/JSON bytes produced by `join`, `to_string`, `reverse`, and string `slice`. `to_string` uses a custom bounded JSON encoder rather than unbounded `encoding/json.Marshal`. | `interpreter.go`, `functions.go`, `value.go` |
| Integer overflow or huge allocation in array/string slicing | Slice index parsing rejects bare `-` and integers outside `int64`. Endpoint adjustment and step iteration use overflow-safe `int64` arithmetic, reject `step == 0` with `ErrInvalidValue`, clamp endpoints to `[0, len]` / `[-1, len-1]`, and charge `MaxOutputElements` before allocating. | `lexer.go`, `slice.go` |
| Unbounded expression cache growth from attacker-chosen queries | `Runtime` caches at most `Limits.MaxCacheEntries` compiled expressions (default 1,024; `0` disables caching) under a mutex and clears/evicts deterministically at capacity. `Search` uses bounded limits by default and never caches untrusted expressions without a cap. | `runtime.go` |
| Code execution from disk-compiled query caches | Unlike PHP's `CompilerRuntime`, Go never emits source code to disk or loads code from temporary directories. Expressions compile to immutable in-memory ASTs only. | `parser.go`, `runtime.go` |
| Non-finite numbers (`NaN`, `±Inf`) corrupting sorting or equality | `to_number` rejects non-finite numbers by returning `nil`; JSON literal parsing rejects non-finite numbers; numeric helpers handle non-finite Go `float64` values safely without panicking or breaking sort transitivity. | `value.go`, `functions.go` |
| Parser or evaluator panics on hostile inputs | All lexer, parser, interpreter, and built-in function paths return structured `*Error` values with sentinel kinds (`ErrSyntax`, `ErrInvalidType`, `ErrInvalidArity`, `ErrInvalidValue`, `ErrUnknownFunction`, `ErrUndefinedVariable`, `ErrLimitExceeded`). Native Go fuzz targets verify panic-freedom and limit enforcement across untrusted queries and JSON documents. | `errors.go`, `fuzz_test.go` |

## Assumptions

- Callers that accept untrusted queries over HTTP keep the default `Limits` (or stricter bounds) and pass request contexts to `SearchContext` / `laraveljmespath.SearchContext`.
- Custom functions registered via `WithFunction` are trusted application code; they receive `*ExpRef` handles that enforce the caller's remaining step, depth, and output budgets when invoked.
- Callers decoding raw JSON HTTP bodies enforce request body size limits before calling `SearchJSON` (or configure `Limits.MaxInputBytes` / Laravel's request size limits).

## Pre-release verification

Before releasing, run the independent `review-port` audit, the independent security review, the official JMESPath compliance suite, the PHP parity conformance suite, security/limit regression tests, and the Go fuzz targets over their committed corpora.
