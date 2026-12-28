# Changelog

All notable changes to this package are documented here.
This project follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the package kit's
versioning rules: while the version is `0.x`, a minor release may break, a patch release does not.

## [Unreleased]

## [0.3.0] - 2026-12-28

Requires `go.laravel.com` v0.7.0 (was v0.4.0).

### Changed

- **Breaking:** requires `go.laravel.com` v0.7.0 (was v0.4.0).

### Migration from 0.2

Before, your application's `go.mod` listed:

```go
require (
    github.com/bowerbird-si/laravel-go-jmespath v0.2.0
    go.laravel.com v0.4.0
)
```

Update both dependencies:

```sh
go get go.laravel.com@v0.7.0 github.com/bowerbird-si/laravel-go-jmespath@v0.3.0
go mod tidy
```

After, your `go.mod` should list:

```go
require (
    github.com/bowerbird-si/laravel-go-jmespath v0.3.0
    go.laravel.com v0.7.0
)
```

No package API changes are needed.

## [0.2.0] - 2026-12-17

Requires `go.laravel.com` v0.4.0 (was v0.3.0).

### Changed

- **Breaking:** requires `go.laravel.com` v0.4.0 (was v0.3.0).

### Migration from 0.1

Before, your application's `go.mod` listed:

```go
require (
    github.com/bowerbird-si/laravel-go-jmespath v0.1.0
    go.laravel.com v0.3.0
)
```

Update both dependencies:

```sh
go get go.laravel.com@v0.4.0 github.com/bowerbird-si/laravel-go-jmespath@v0.2.0
go mod tidy
```

After, your `go.mod` should list:

```go
require (
    github.com/bowerbird-si/laravel-go-jmespath v0.2.0
    go.laravel.com v0.4.0
)
```

No package API changes are needed.

## [0.1.0] - 2026-12-15

Requires Go 1.27 (`laraveljmespath` requires `go.laravel.com` v0.3.0).

### Added

- Standard-library-only `jmespath` core porting `mtdowling/jmespath.php` 2.11.0 (lexer, Pratt parser, AST, immutable `Expression`, projections, slices, filters, pipes, multiselects, expression references, JEP-18 `let` lexical scoping, all 26 built-in functions, custom function registration, `Runtime` LRU cache, `Debug` diagnostics, and `TypeOf`/`IsTruthy`/`Equal`/`Slice` utilities).
- Configurable resource limits (`Limits`: expression bytes, tokens, nesting depth, evaluation steps, output elements, output bytes, JSON input bytes, JSON input elements, cache entries, and cache bytes), streaming context-aware JSON decoding in `SearchJSONContext`, unpaired UTF-16 surrogate rejection, and native Go fuzz targets.
- `laraveljmespath` adapter for Laravel for Go (`Package`, `Config` with `JMESPATH_*` environment variables, context helpers, and `ValidationRule`).
- Full parity matrix (`parity.toml`: 52 shared abilities — 45 covered, 7 diverged, 0 planned) verified against 223 PHP 8.5 fixtures from `bowerbird-si/laravel-rust-jmespath@49e2236290e8` and 1,009 official `jmespath/jmespath.test` + `letexpr.json` compliance cases.
- User documentation, cookbook recipes, PHP migration guide, security guide, and `docs/home.toml`.
