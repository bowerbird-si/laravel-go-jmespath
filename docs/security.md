# Security

Trust boundaries, enforced resource limits, and application responsibilities when evaluating untrusted JMESPath queries or untrusted JSON payloads.

To report a vulnerability privately, see the [Security policy](../SECURITY.md). The detailed threat model lives in [`design/threat-model.md`](../design/threat-model.md).

## Trust boundaries

Both the JMESPath expression string and the JSON payload are treated as untrusted input by default. Application configuration (`Limits`, `Runtime` options, `laraveljmespath.Config`, and registered custom functions) is trusted.

## What the package enforces

- **Bounded expression size and tokenization:** `MaxExpressionBytes` (default 64 KiB) is enforced before lexing; `MaxTokens` (default 4,096) is enforced during lexing.
- **Bounded recursion depth:** `MaxDepth` (default 64) bounds every recursive parser production, JSON literal nesting, `SearchJSON` input nesting, structural equality (`Equal`), AST evaluation, and `to_string` JSON serialization.
- **Bounded CPU and cancellation:** `MaxSteps` (default 100,000) is charged across AST visits, projections, filters, flattens, slices, sorting, equality checks, and `to_string` traversals. `SearchContext` and `SearchJSONContext` check `ctx.Err()` periodically during evaluation.
- **Bounded memory and amplification resistance:** `MaxOutputElements` (default 65,536) and `MaxOutputBytes` (default 4 MiB) bound collection allocations, string building, `to_string` encoding, and the final materialized result size, preventing `let` DAG or nested projection amplification.
- **Safe slicing and numbers:** Index parsing rejects bare `-` and out-of-range integers; slice bounds use overflow-safe `int64` arithmetic; `step == 0` returns `ErrInvalidValue`; `NaN` and `±Inf` are rejected rather than breaking comparisons or sorting.
- **No disk code generation:** Expressions compile only to immutable in-memory ASTs inside a bounded cache (`MaxCacheEntries`, default 1,024; `0` disables caching). No source code is emitted to disk or loaded dynamically.
- **No cache pollution from validation:** `laraveljmespath.Rule()` and `laraveljmespath.IsValid` validate syntax and compile limits without inserting untrusted queries into the application runtime's cache.
- **Non-echoing error messages:** `Error.Error()` omits the raw query string, `laraveljmespath.Rule()` emits only the configured validation message template, and `Config.String()`/`LogValue()` never print `Scope` values.

## What your application must still do

- **Tighten limits for public endpoints:** Lower `MaxDepth`, `MaxSteps`, `MaxOutputElements`, and `MaxOutputBytes` for unauthenticated or high-concurrency query APIs, and consider setting `MaxCacheEntries = 0` on runtimes dedicated exclusively to one-off user queries.
- **Pass request contexts with timeouts:** Always call `SearchContext`, `SearchJSONContext`, or `laraveljmespath.Search` / `SearchJSON` with the HTTP request context (and an explicit deadline) so disconnected clients stop work quickly.
- **Bound HTTP request body sizes:** Configure Laravel's request body limits alongside `MaxInputBytes` so oversized JSON uploads are rejected before buffering.
- **Keep custom functions safe:** Custom functions registered with `WithFunction` run as trusted Go code. Always invoke passed `*jmespath.ExpRef` values through `ref.Evaluate(item)` so they inherit the caller's remaining step, depth, and output budgets.
- **Avoid logging `Debug` traces in production:** `Debug` writes the full query, input JSON, and result to its `io.Writer`; restrict it to development or sanitized diagnostic paths.
