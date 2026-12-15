# Threat model

`laravel-go-jmespath` parses and evaluates JMESPath query expressions against JSON-like documents. Both the query expression and the JSON document may come from untrusted sources (for example, API query parameters, user-authored webhook filters, or third-party JSON payloads).

## Trust boundaries

| Trusted | Untrusted |
| --- | --- |
| Application configuration (`Limits`, `Runtime` options, `laraveljmespath.Config`, registered custom functions) | JMESPath query expressions supplied by callers or end users |
| Go runtime and standard library (`encoding/json`, `container/list`, `slices`, `unicode/utf8`) | JSON payloads and Go map/slice data structures passed to `Search`, `SearchJSON`, or `Expression.Search` |

Adversaries:

- A remote caller submitting crafted JMESPath expressions designed to trigger parser stack overflow, lexer token explosion, exponential AST evaluation blowup (for example nested projections, nested multi-selects, or `let` variable DAG amplification), oversized slice/string allocations, cache eviction/heap retention via large JSON literals, or panics.
- A remote caller submitting shallow wide JSON documents, deeply nested or cyclic Go data structures, non-finite floating-point values, unpaired UTF-16 surrogate escapes, or extreme slice bounds (`math.MinInt64`/`math.MaxInt64`, step `0`).
- A caller supplying malformed UTF-8, invalid JSON literals, or oversized whitespace strings to form validation rules.

## Assets

- Worker CPU availability: every parse, JSON decode, and evaluation finishes within bounded limits; decoding and evaluation check `context.Context` cancellation periodically.
- Worker memory and stack integrity: untrusted queries and data must never trigger stack overflow, panic, integer overflow, or unbounded heap allocation.
- Process integrity: expressions are compiled exclusively to immutable in-memory ASTs. No source code is emitted to disk or dynamically loaded.
- Error confidentiality: validation rules and HTTP-facing helpers must avoid echoing raw untrusted queries, document contents, or `Scope` values in error messages or logs.

## Threats and mitigations

| Threat | Mitigation | Where |
| --- | --- | --- |
| Oversized expressions and lexer memory exhaustion | `Limits.MaxExpressionBytes` (default 64 KiB) is checked before lexing (and before `strings.TrimSpace` in `laraveljmespath.Rule()`), and `Limits.MaxTokens` (default 4,096) is checked as each token is emitted. Compilation does not accept a `context.Context`; its duration is bounded by `MaxExpressionBytes`, `MaxTokens`, `MaxDepth`, and `MaxInputElements`. | `limits.go`, `lexer.go`, `laraveljmespath/rule.go` |
| Parser stack overflow via deeply nested parentheses, unary operators, filters, `let` bindings, or JSON literals | `Limits.MaxDepth` (default 64) bounds every recursive parser production (`expr`, `nud_*`, `led_*`, projections, multi-selects, `let`) and streaming JSON decoding for backtick literals. | `parser.go`, `lexer.go`, `json.go` |
| Shallow wide JSON document heap exhaustion before query evaluation | `SearchJSONContext` checks `MaxInputBytes` and compiles the expression before decoding JSON. Decoding streams tokens via `json.Decoder.Token`, enforcing `MaxDepth`, `MaxInputElements` (default 65,536 decoded values and object entries), and `ctx.Err()` every 256 elements before materializing the full tree. | `runtime.go`, `json.go` |
| Evaluation CPU exhaustion via nested projections, filters, sorts, or `let` DAG amplification | `Limits.MaxSteps` (default 100,000) is charged on AST node dispatch, projection/filter/flatten/slice iterations, equality comparisons, sort comparisons, temporary argument/binding/key work, and `to_string` traversals. `SearchContext` and `SearchJSONContext` check `ctx.Err()` periodically every 256 work units and at entry/exit. | `interpreter.go`, `functions.go`, `value.go`, `json.go` |
| Evaluation stack overflow via deep ASTs, deep JSON documents, or cyclic Go data graphs | `Limits.MaxDepth` (default 64) bounds AST evaluation recursion, `Equal` recursion, and `to_string`/`validateOutput` traversal recursion. | `interpreter.go`, `value.go`, `json.go` |
| Memory amplification via multi-selects, `let` DAG expansion, `flatten`, `slice`, `join`, `merge`, `reverse`, or `to_string` | `Limits.MaxOutputElements` (default 65,536) bounds constructed result/projected collection elements (temporary argument slices, `let` binding maps, and sorted-key buffers are bounded by `MaxSteps`). `Limits.MaxOutputBytes` (default 4 MiB) bounds generated strings and the package's compact JSON representation of the final result (distinct from caller-side Go heap or HTTP wire-encoding overhead). `to_string` uses a custom bounded JSON encoder. | `interpreter.go`, `functions.go`, `json.go` |
| Cache heap retention or hot-set eviction from attacker-chosen queries and large JSON literals | One-shot `jmespath.Search` / `SearchJSON` do not cache compiled expressions (`MaxCacheEntries = 0`). `Runtime` uses a mutex-protected LRU cache bounded by both `MaxCacheEntries` (default 1,024) and `MaxCacheBytes` (default 4 MiB), with a single-entry admission cap (`max(256, MaxCacheBytes/4)` when `MaxCacheBytes >= 1024`) so oversized literal expressions return without displacing hot entries. `laraveljmespath.Rule()` and `Service.IsValid()` never write to the cache. | `jmespath.go`, `runtime.go`, `laraveljmespath/rule.go`, `laraveljmespath/package.go` |
| Foreign `*ExpRef` bypassing caller limits or racing across goroutines | `ExpRef` values returned by `Search` are immutable (holding no shared `*budget`). Built-in higher-order functions (`map`, `sort_by`, `max_by`, `min_by`) and `CustomFunc` calls rebind any `*ExpRef` to the active evaluation's context and budget while preserving its captured lexical scope. Standalone `ExpRef.Evaluate` / `EvaluateContext` allocate a fresh per-call budget. | `interpreter.go`, `functions.go` |
| Unpaired UTF-16 surrogate escapes rewriting keys or values to U+FFFD | Unpaired surrogates are rejected with `ErrSyntax` across quoted identifiers, backtick JSON literals (keys and values), and `SearchJSON` documents. | `lexer.go`, `json.go` |
| Integer overflow or huge allocation in array/string slicing | Slice index parsing rejects bare `-` and integers outside `int64`. Endpoint adjustment and step iteration use overflow-safe `int64` arithmetic, reject `step == 0` with `ErrInvalidValue`, clamp endpoints strictly, and charge `MaxOutputElements` before allocating. | `lexer.go`, `slice.go` |
| Code execution from disk-compiled query caches | Unlike PHP's `CompilerRuntime`, Go never emits source code to disk or loads code from temporary directories. Expressions compile to immutable in-memory ASTs only. | `parser.go`, `runtime.go` |
| Non-finite numbers (`NaN`, `±Inf`) or cyclic Go pointer chains | `to_number` rejects non-finite numbers by returning `nil`; JSON decoding rejects out-of-range numbers; `TypeOf` rejects `NaN`/`±Inf` with `ErrInvalidType`. `laraveljmespath.Rule()` bounds pointer indirections to 16 hops. | `value.go`, `functions.go`, `laraveljmespath/rule.go` |
| Parser or evaluator panics on hostile inputs | All lexer, parser, interpreter, and built-in function paths return structured `*Error` values without panicking. Native Go fuzz targets (`FuzzCompile`, `FuzzSearch`, `FuzzSearchJSON`) verify panic-freedom plus expression-length, string-output-byte, and input-size limit checks across untrusted queries and JSON documents. | `errors.go`, `fuzz_test.go` |

## Assumptions

- Callers that accept untrusted queries over HTTP keep the default `Limits` (or stricter bounds), pass request contexts with timeouts to `SearchContext` / `laraveljmespath.Search`, and consider `WithCacheSize(0)` on runtimes dedicated solely to one-off user queries.
- Custom functions registered via `WithFunction` are trusted application code; calling `ref.Evaluate(item)` synchronously inside a `CustomFunc` shares the active evaluation's budget and context.
- Callers decoding raw JSON HTTP bodies enforce request body size limits alongside `MaxInputBytes` and `MaxInputElements`.

## Pre-release verification

Before releasing, run the independent `review-port` audit, the independent security review, the official JMESPath compliance suite, the PHP parity conformance suite, security/limit regression tests, and the Go fuzz targets over their committed corpora.
