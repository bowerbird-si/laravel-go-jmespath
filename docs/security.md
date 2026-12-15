# Security

Trust boundaries, enforced resource limits, and application responsibilities when evaluating untrusted JMESPath queries or untrusted JSON payloads.

To report a vulnerability privately, see the [Security policy](../SECURITY.md). The detailed threat model lives in [`design/threat-model.md`](../design/threat-model.md).

## Trust boundaries

Both the JMESPath expression string and the JSON payload are treated as untrusted input by default. Application configuration (`Limits`, `Runtime` options, `laraveljmespath.Config`, and registered custom functions) is trusted.

## What the package enforces

- **Bounded expression size and tokenization:** `MaxExpressionBytes` (default 64 KiB) is enforced before lexing (and before `strings.TrimSpace` in `laraveljmespath.Rule()`); `MaxTokens` (default 4,096) is enforced during lexing. Compilation does not take a `context.Context`; its cost is bounded by `MaxExpressionBytes`, `MaxTokens`, `MaxDepth`, and `MaxInputElements`.
- **Bounded streaming JSON decoding:** `SearchJSONContext` checks `MaxInputBytes` (default 16 MiB) and compiles the expression before decoding JSON, then streams tokens while enforcing `MaxDepth` (default 64), `MaxInputElements` (default 65,536 decoded values and object entries), and `ctx.Err()` every 256 elements.
- **Bounded recursion depth:** `MaxDepth` (default 64) bounds every recursive parser production, JSON decoding, structural equality (`Equal`), AST evaluation, and `to_string` / final output traversal.
- **Bounded CPU and cancellation:** `MaxSteps` (default 100,000) is charged across AST visits, projections, filters, flattens, slices, sorting, equality checks, temporary argument/binding/key work, and `to_string` traversals. `SearchContext` and `SearchJSONContext` check `ctx.Err()` every 256 work units and at entry/exit.
- **Bounded memory and amplification resistance:** `MaxOutputElements` (default 65,536) bounds constructed result and projected collection elements (temporary argument slices, binding maps, and sorted-key buffers are bounded by `MaxSteps`). `MaxOutputBytes` (default 4 MiB) bounds generated strings and the package's compact JSON representation of the final result (distinct from Go heap overhead or caller HTTP wire encoding).
- **Safe foreign expression references:** Returned `*ExpRef` values are immutable and safe to share concurrently; when passed into another evaluation or `CustomFunc`, they rebind to the active evaluation's context and limits while preserving their captured lexical scope.
- **Consistent Unicode surrogate rejection:** Unpaired UTF-16 surrogate escapes are rejected with `ErrSyntax` across quoted identifiers, backtick JSON literals, and `SearchJSON` documents.
- **Safe slicing and numbers:** Index parsing rejects bare `-` and out-of-range integers; slice bounds use overflow-safe `int64` arithmetic; `step == 0` returns `ErrInvalidValue`; `NaN` and `±Inf` are rejected rather than breaking comparisons or sorting.
- **Bounded LRU cache with no disk code generation:** Expressions compile only to immutable in-memory ASTs. One-shot `jmespath.Search` / `SearchJSON` do not cache globally; `*jmespath.Runtime` uses a mutex-protected LRU bounded by both `MaxCacheEntries` (default 1,024) and `MaxCacheBytes` (default 4 MiB) with a single-entry admission cap so large JSON-literal queries cannot displace hot entries.
- **No cache pollution from validation:** `laraveljmespath.Rule()` and `laraveljmespath.IsValid` validate syntax and compile limits without writing to the runtime's cache, and `Rule()` bounds Go pointer indirections to 16 hops.
- **Non-echoing error messages:** `Error.Error()` omits the raw query string, `laraveljmespath.Rule()` emits only the configured validation message template, and `Config.String()`/`LogValue()` never print `Scope` values.

## What your application must still do

- **Tighten limits for public endpoints:** Lower `MaxDepth`, `MaxSteps`, `MaxOutputElements`, and `MaxOutputBytes` for unauthenticated or high-concurrency query APIs, and consider setting `MaxCacheEntries = 0` on runtimes dedicated exclusively to one-off user queries.
- **Pass request contexts with timeouts:** Always call `SearchContext`, `SearchJSONContext`, or `laraveljmespath.Search` / `SearchJSON` with the HTTP request context (and an explicit deadline) so disconnected clients stop work quickly.
- **Bound HTTP request body sizes:** Configure Laravel's request body limits alongside `MaxInputBytes` so oversized JSON uploads are rejected before buffering.
- **Keep custom functions safe:** Custom functions registered with `WithFunction` run as trusted Go code. Always invoke passed `*jmespath.ExpRef` values through `ref.Evaluate(item)` so they inherit the caller's remaining step, depth, and output budgets.
- **Avoid logging `Debug` traces in production:** `Debug` writes the full query, input JSON, and result to its `io.Writer`; restrict it to development or sanitized diagnostic paths.
