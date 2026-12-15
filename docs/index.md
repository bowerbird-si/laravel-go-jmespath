# laravel-go-jmespath

Go port of [`mtdowling/jmespath.php`](https://github.com/jmespath/jmespath.php): JMESPath query parser and evaluator for JSON documents in Go and Laravel for Go.

It evaluates JMESPath projections, pipes, slices, filters, JEP-18 `let` variable bindings, and all 26 built-in functions inside a standard-library-only core package (`jmespath`) with bounded resource limits, plus a Laravel for Go adapter (`laraveljmespath`). Verified against 223 PHP-generated fixtures and 1,009 official JMESPath compliance cases.

| If you want to… | Read |
| --- | --- |
| Install the module and run your first query | [Getting started](getting-started.md) |
| Explore JMESPath syntax, `let` bindings, and all 26 built-in functions | [Expressions and functions](expressions-and-functions.md) |
| Configure limits, cache size, custom functions, and `JMESPATH_*` env vars | [Configuration](configuration.md) |
| Follow end-to-end recipes for HTTP query APIs, custom functions, and debugging | [Cookbook](cookbook.md) |
| Map `mtdowling/jmespath.php` classes, helpers, and behaviours to Go | [Migrating from PHP](migrating-from-php.md) |
| Diagnose syntax, type, arity, or resource-limit errors | [Troubleshooting](troubleshooting.md) |
| Review trust boundaries, resource bounds, and untrusted query handling | [Security](security.md) |

See the [README](../README.md#differences-from-php) for the summary of every deliberate difference from the PHP package.

Community package, not affiliated with Laravel.
