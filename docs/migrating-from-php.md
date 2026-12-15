# Migrating from PHP

Map `mtdowling/jmespath.php` 2.11.0 functions, runtimes, utilities, and exceptions to `laravel-go-jmespath`, and review every deliberate difference between PHP and Go.

## API mapping

| PHP (`mtdowling/jmespath.php` 2.11.0) | Go (`laravel-go-jmespath`) | Notes |
| --- | --- | --- |
| `JmesPath\search($expr, $data)` | `jmespath.Search(expr, data, opts...)` | Uses default bounded limits; `SearchContext` adds cancellation |
| `JmesPath\Env::search($expr, $data)` | `jmespath.Search` / `laraveljmespath.Search` | In Laravel for Go, register `laraveljmespath.New()` |
| `new JmesPath\AstRuntime()` | `jmespath.NewRuntime(opts...)` | Concurrency-safe, caches up to 1,024 compiled ASTs by default |
| `new JmesPath\CompilerRuntime($dir)` | `jmespath.Compile` / `jmespath.NewRuntime` | Compiles to immutable in-memory ASTs; no PHP files written to disk |
| `new JmesPath\DebugRuntime($rt, $out)` | `jmespath.Debug(w, expr, data)` / `rt.Debug(...)` | Writes Expression, Tokens, AST, Data, Result, and Time sections |
| `JmesPath\Lexer::tokenize($expr)` | `jmespath.Tokenize(expr, opts...)` | Returns `[]jmespath.Token` including EOF |
| `JmesPath\Parser::parse($expr)` | `jmespath.Compile(expr, opts...)` | Returns `*jmespath.Expression`; inspect AST with `expr.AST()` |
| `JmesPath\TreeInterpreter::withScope($vars)` | `jmespath.WithScope(vars)` | Variable names omit leading `$` |
| Custom `FnDispatcher` callable | `jmespath.WithFunction(name, fn)` | Receives `[]any`; invoke `*ExpRef` via `ref.Evaluate(v)` |
| `JmesPath\Utils::type($v)` | `jmespath.TypeOf(v)` | Returns `(string, error)` |
| `JmesPath\Utils::isTruthy($v)` | `jmespath.IsTruthy(v)` | Same JMESPath truthiness rules (`0`, `0.0`, `"0"` are truthy) |
| `JmesPath\Utils::isEqual($a, $b)` | `jmespath.Equal(a, b)` | JSON-semantic equality (`1 == 1.0`, order-independent objects) |
| `JmesPath\Utils::slice($v, $start, $stop, $step)` | `jmespath.Slice(v, start, stop, step)` | Slices slices and UTF-8 strings by rune |
| `JmesPath\SyntaxErrorException` | `errors.Is(err, jmespath.ErrSyntax)` | `errors.As(err, &jerr)` exposes `Position` |
| `\RuntimeException` (functions/variables/slices) | `ErrInvalidType`, `ErrInvalidArity`, `ErrInvalidValue`, `ErrUnknownFunction`, `ErrUndefinedVariable` | Typed sentinels instead of untyped exception strings |

## Before and after

PHP:

```php
$runtime = new JmesPath\AstRuntime();
$names = $runtime('people[?age >= `30`].name', $data);
```

Go (core):

```go
rt, err := jmespath.NewRuntime()
if err != nil {
	return err
}
names, err := rt.Search("people[?age >= `30`].name", data)
```

Go (Laravel for Go):

```go
names, err := laraveljmespath.Search(r, "people[?age >= `30`].name", data)
```

## Deliberate differences from PHP

Every `diverged` ability in [`parity.toml`](../parity.toml) is listed here:

- **`runtime.compiler` (`CompilerRuntime`, `TreeCompiler`, `JP_PHP_COMPILE`, `Env::cleanCompileDir`):** Go compiles JMESPath expressions into immutable in-memory ASTs via `jmespath.Compile` and caches them in a bounded LRU inside `*jmespath.Runtime` (default 1,024 entries / 4 MiB). One-shot `jmespath.Search` does not cache globally. Go never emits source files to disk or reads `JP_PHP_COMPILE`.
- **`cli.jp` (`bin/jp.php`):** `laravel-go-jmespath` is a Go library and Laravel for Go package; it does not install a standalone `jp` CLI executable.
- **`utils.empty_container_distinction`, `fn.values`, and `fn.merge`:** PHP associative arrays conflate JSON arrays and objects, and PHP 2.11.0 accepts indexed arrays (empty or non-empty) in `values()` and `merge()`. Go distinguishes slices (`[]any`) from objects (`map[string]any`) per the official JMESPath specification:
  - `jmespath.Equal([]any{}, map[string]any{})` returns `false`.
  - `values` and `merge` accept only JSON objects and return `ErrInvalidType` on both empty and non-empty arrays (use `map[string]any{}` for empty objects).
  - Object wildcard projections (`*`) on an empty slice `[]any{}` return `nil` (for example `*||*|*|*` on `[]` returns `nil`, matching the official JMESPath compliance suite).
- **`fn.to_string`:** Emits compact RFC 8259 UTF-8 JSON with sorted map keys and unescaped non-ASCII runes and `/` (for example `to_string(`["é/x"]`)` returns `["é/x"]`), whereas PHP `json_encode` escapes non-ASCII characters as `\uXXXX` and `/` as `\/` (`["\u00e9\/x"]`).
- **`fn.sum`:** Accumulates exact integers with `math/big` before float conversion, so `[9223372036854775807, 1, -9223372036854775807]` returns `1` instead of PHP's float-promoted `0.0`.
- **Parser and lexer edge cases:** Go rejects trailing commas in function calls (`length(@,)`) per the JMESPath grammar (PHP accepts them), and `Token.Position` reports the 0-based start byte offset of every token (including two-character operators like `==`, where PHP reports the second character offset).
- **PHP-only `Utils` helpers and PHP interfaces:** Direct PHP helpers `Utils::toArray`, `Utils::add`, and `Utils::stableSort` and PHP `ArrayAccess`/`Countable`/`__toString` objects are not ported; Go uses native slices, maps, `slices.SortStableFunc`, and `SearchJSON`.
- **Unpaired UTF-16 surrogates:** Unpaired surrogate escapes (`\uD800`..`\uDFFF`) are rejected with `ErrSyntax` consistently across quoted identifiers, backtick JSON literals, and `SearchJSON` documents.

## Migration traps

- **Number types in Go:** `encoding/json.Unmarshal` into `any` decodes numbers as `float64`, whereas `SearchJSON` and `to_number` preserve `int64` when an integer fits in 64 bits. Use `jmespath.Equal` when comparing results in tests so `int64(1)` and `float64(1.0)` compare equal.
- **Map key ordering:** Go maps have randomized iteration order. `jmespath` sorts object keys alphabetically during object projections (`*`), `keys()`, `values()`, and `to_string()` so results are deterministic, whereas PHP preserves associative array insertion order. Wrap `keys(...)` or `values(...)` in `sort(...)` if you want portable order across both languages.
- **String slicing:** Just like PHP 2.11.0, expression-level string slicing (`text[1:4]`) evaluates to `nil` because slice expressions wrap in an array projection. Call `jmespath.Slice(str, start, stop, step)` directly when you want UTF-8 rune slicing.
