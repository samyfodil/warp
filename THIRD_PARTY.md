# Third-party code and data

warp is licensed under the [Apache License 2.0](LICENSE). It includes code and data from the projects
below, each under its own license. Most of it is ported: the original's algorithms and behaviour
rewritten in Go to run on warp's engine, which is how a pure-Go runtime can behave as CPython and
Node.js do. Some is included as it ships upstream, and some is data generated from an upstream release
or used only by tests. Where a license file is kept in the tree, its path is given.

## Ported to Go

| Project | License | Where | How warp uses it |
| --- | --- | --- | --- |
| [CPython](https://github.com/python/cpython) 3.12.3 C modules | PSF License ([internal/py/stdlib/LICENSE](internal/py/stdlib/LICENSE)) | `internal/py/runtime`, `internal/py/compiler` | CPython's built-in types and C extension modules (`_io`, `_sre`, `_json`, `_struct`, `itertools`, `math`, `posix`, `socket`, `select`, `unicodedata`, `zlib` and others) ported from the v3.12.3 tag onto warp's arena values, so Python code sees CPython's behaviour, error messages included. The compiler's constant folding keeps `ast_opt.c`'s limits. |
| [libexpat](https://github.com/libexpat/libexpat) 2.6.0 | MIT ([internal/py/expat/COPYING](internal/py/expat/COPYING)) | `internal/py/expat` | The XML parser CPython bundles in `Modules/expat`, ported to Go; Python's `pyexpat`, and with it `xml.parsers.expat`, `xml.sax` and `xml.dom.minidom`, run on it. |
| [zlib](https://zlib.net) 1.3 | zlib License | `internal/zlib` | deflate and inflate ported from zlib's C sources, keeping zlib's state, so a stream's bytes and error messages are zlib's (Go's `compress/flate` makes valid streams, but not zlib's bytes). Python's `zlib` module and Node.js's `zlib` use it. |
| [llhttp](https://github.com/nodejs/llhttp) | MIT | `nodejs/http/parser.go` | Node.js's HTTP/1 parser, written in Go after llhttp's state machine: its flags, lenient modes, callbacks and errors, so `http` parses requests and responses as Node.js does. |
| [cjs-module-lexer](https://github.com/nodejs/cjs-module-lexer) | MIT | `nodejs/require/cjslexer.go` | The lexer Node.js runs over a CommonJS module that an ES module imports, to find its named exports; ported to Go. |
| [goja](https://github.com/dop251/goja) | MIT | `internal/parser` | warp's JavaScript lexer, token, file and string infrastructure derive from goja's parser; the parser builds warp's own AST. |
| [goja_nodejs](https://github.com/dop251/goja_nodejs) | MIT ([nodejs/LICENSE](nodejs/LICENSE)) | `nodejs/` | The Node.js compatibility layer is a port of goja_nodejs onto warp's `js` API, keeping its package layout, API shape, JavaScript-visible behaviour and tests. |
| [componentize-py](https://github.com/bytecodealliance/componentize-py) 0.25.1 | Apache 2.0 with LLVM exception | `python/hostgen.go` | The Python bindings of host modules are generated from their WIT signatures in the shape componentize-py generates them. |

## Included as upstream ships it

| Project | License | Where | How warp uses it |
| --- | --- | --- | --- |
| [CPython](https://github.com/python/cpython) 3.12.3 standard library | PSF License ([internal/py/stdlib/LICENSE](internal/py/stdlib/LICENSE)) | `internal/py/stdlib` | The `Lib/` tree of the v3.12.3 tag, embedded in the binary and run by warp's Python. |
| [Node.js](https://github.com/nodejs/node) v23.11.1 `lib/` | MIT | `nodejs/*/lib` | Node.js's own JavaScript for its modules (streams, http, net, crypto, readline and others), run on warp with the native bindings it calls written in Go. |
| [regexp2](https://github.com/dlclark/regexp2) | MIT ([internal/regexp2/LICENSE](internal/regexp2/LICENSE)) | `internal/regexp2` | A fork of the backtracking regular expression engine, behind JavaScript's `RegExp` and the parser's pattern checks. |
| Node.js's bundled root certificates, from [Mozilla's CA list](https://wiki.mozilla.org/CA) | MPL 2.0 | `nodejs/tls/rootcerts.pem` | The roots `tls` trusts by default, as Node.js bundles them. |

## Data

| Source | License | Where | How warp uses it |
| --- | --- | --- | --- |
| [Unicode Character Database](https://www.unicode.org/ucd/) | Unicode License v3 | `internal/unicodedb`, `internal/regexp2/syntax` | CPython's Unicode database (names, properties, normalization) for Python's `str`, `unicodedata`, `re` and tokenizer, and case folding and emoji tables for JavaScript's `RegExp`. |
| [CLDR](https://cldr.unicode.org) | Unicode License v3 | `gen/cldr*`, `internal/js/runtime/intl_*_cldr_data.go` | Locale data for `Intl` (number, date, plural, display-name and relative-time formats, locale aliases), generated from cldr-json. |
| [IANA time zone database](https://www.iana.org/time-zones) 2026a | Public domain | `gen/tzdata`, `internal/js/runtime/intl_tzdata.go` | Time zone identifiers and links that `Intl` needs and Go's `time` package does not expose. |

## Test data

| Source | License | Where | How warp uses it |
| --- | --- | --- | --- |
| [web-platform-tests](https://github.com/web-platform-tests/wpt) URL suites | BSD 3-Clause | `nodejs/internal/whatwgurl/testdata` | The WHATWG URL conformance cases the URL parser is tested against. |

`cmd/warpbench` also times [goja](https://github.com/dop251/goja) as a reference engine. It is a
module of its own, so goja is a benchmark dependency, not a dependency of warp.
