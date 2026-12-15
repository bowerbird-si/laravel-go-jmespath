# laravel-go-jmespath

<!-- kit:badges -->
[![CI](https://img.shields.io/github/actions/workflow/status/bowerbird-si/laravel-go-jmespath/ci.yml?branch=main&style=flat&logo=githubactions&logoColor=white&label=CI)](https://github.com/bowerbird-si/laravel-go-jmespath/actions/workflows/ci.yml) [![status: pre-release](https://img.shields.io/badge/status-pre--release-orange?style=flat)](#status-and-licence) [![docs](https://img.shields.io/badge/docs-guide-blue?style=flat&logo=readthedocs)](https://github.com/bowerbird-si/laravel-go-jmespath/blob/main/docs/index.md) [![PHP parity: full](https://img.shields.io/badge/parity-full%20%C2%B7%20223%20fixtures-brightgreen?style=flat&logo=php)](#php-parity) [![Go 1.27](https://img.shields.io/badge/Go-1.27-blue?style=flat&logo=go)](#compatibility) [![Licence: MIT](https://img.shields.io/badge/licence-MIT-blue?style=flat)](LICENSE)
<!-- /kit:badges -->

Go port of [`mtdowling/jmespath.php`](https://github.com/jmespath/jmespath.php): JMESPath query parser and evaluator for JSON documents.

It produces the same query outcomes as the PHP package on Go and Laravel for Go, tested against fixtures that PHP itself generates and the official JMESPath compliance suite.

## Quick start

```sh
go get github.com/bowerbird-si/laravel-go-jmespath
```

```go
package jmespath_test

import (
	"fmt"

	"github.com/bowerbird-si/laravel-go-jmespath"
)

func Example() {
	data := map[string]any{
		"foo": map[string]any{
			"bar": map[string]any{"baz": 1},
			"bam": map[string]any{"baz": 2},
			"boo": map[string]any{"baz": 3},
		},
	}

	result, err := jmespath.Search("sort(foo.*.baz)", data)
	if err != nil {
		panic(err)
	}
	fmt.Println(result)
	// Output: [1 2 3]
}
```

The same code is in [`example_test.go`](example_test.go); CI compiles and runs it. A Laravel for Go adapter example is in [`laraveljmespath/example_test.go`](laraveljmespath/example_test.go).

## PHP parity

<!-- kit:parity -->
Follows [mtdowling/jmespath.php](https://github.com/jmespath/jmespath.php) 2.11.0 (commit `eba15fffa2c7`).

| Parity level | Abilities | Covered | Diverged | Planned | PHP fixtures | Last verified |
| --- | --- | --- | --- | --- | --- | --- |
| full | 52 | 49 | 3 | 0 | 223 | 2026-12-15 |

Every ability is listed in [`parity.toml`](https://github.com/bowerbird-si/laravel-go-jmespath/blob/main/parity.toml), with the tests that cover it or the reason it differs.
<!-- /kit:parity -->

## Differences from PHP

- **`runtime.compiler`:** Go compiles JMESPath expressions into immutable in-memory ASTs via `Compile` and caches them inside `*Runtime` (default 1,024 entries) rather than emitting PHP source files to disk or reading `JP_PHP_COMPILE`.
- **`cli.jp`:** Library port for Go and Laravel for Go applications; does not ship a standalone `jp` CLI binary.
- **`utils.empty_container_distinction`:** Go distinguishes empty slices (`[]any{}`) from empty maps (`map[string]any{}`) per the JMESPath specification: `Equal([]any{}, map[string]any{})` is `false`, `values([])` and `merge([], [])` return `ErrInvalidType`, and object projections (`*`) on `[]` return `nil`.
- **Resource limits:** Parsing, JSON decoding, and evaluation enforce configurable bounds on expression length, tokens, nesting depth, evaluation steps, output elements, output bytes, and JSON input bytes (`jmespath.DefaultLimits()`).
- **Deterministic map order:** Object wildcard projections (`*`), `keys()`, `values()`, and `to_string()` iterate Go map keys in sorted order rather than PHP's insertion order.

## Installation and configuration

See the [guide](https://github.com/bowerbird-si/laravel-go-jmespath/blob/main/docs/index.md).

## Compatibility

<!-- kit:compatibility -->
| Module | Framework | Lowest supported | Latest tested | Go |
| --- | --- | --- | --- | --- |
| `github.com/bowerbird-si/laravel-go-jmespath` | `go.laravel.com` v0.3.0 | v0.3.0 | v0.3.0 | 1.27 |
<!-- /kit:compatibility -->

<!-- kit:counts -->
42 tests · 223 PHP fixtures · 3 fuzz targets (counted by `kit readme`)
<!-- /kit:counts -->

<!-- kit:related -->
## Related packages

- [`laravel-rust-jmespath`](https://github.com/bowerbird-si/laravel-rust-jmespath): the Rust version of this package.
<!-- /kit:related -->

## Contributing

Issues and pull requests are welcome, of any size: bug reports, failing test cases, docs fixes, new
features. Contributions written with AI coding agents are welcome too; please say what you checked. Run
`scripts/kit ci` before opening a pull request, and see [CONTRIBUTING.md](CONTRIBUTING.md). If you aren't
sure, open an issue first.

## Credits

Based on [mtdowling/jmespath.php](https://github.com/jmespath/jmespath.php) and tested against the official [jmespath/jmespath.test](https://github.com/jmespath/jmespath.test) compliance suite. Their licence notices are in [NOTICE](NOTICE).

## Status and licence

Maintenance status: active.

<!-- kit:licence -->
Licence: [MIT](LICENSE).
<!-- /kit:licence -->

Community package, not affiliated with Laravel.
