# 88. SyntaxErrors as V8 throws them

Status: step 1 done (12-17); step 2 in progress (regexp checker done). node v23.11.1 is the oracle.

## Why

A compile's SyntaxError is something users read: its message, and the arrow node draws under the
failing token of the source line (above the stack for vm.Script, vm.compileFunction and a CommonJS
module; attached to the error for a module). warp gave the parser's own text ("file: Line 3:3
Unexpected identifier (and 2 more errors)") and no arrow, and Next's dev overlay, test runners and
`node --check` style tools print that text.

## V8's model

- The message is V8's text alone: ReportUnexpectedToken's vocabulary for an unexpected token
  ("Unexpected end of input", "Unexpected number", "Unexpected string", "Unexpected identifier
  'x'", "Unexpected reserved word", "Unexpected strict mode reserved word", "Unexpected template
  string", "Invalid or unexpected token", "Keyword must not contain escaped characters",
  "Unexpected token 'x'"), MessageTemplate's text for the rest.
- A v8::Message carries the resource, the line (with the ScriptOrigin's line offset), the failing
  extent's start and end column (UTF-16 units, with the column offset on the first line) and the
  source line.
- node's GetErrorSource draws "resource:line\nsourceLine\n" and an underline: spaces (tabs kept)
  before the start, '^' from start to end, indexing the UTF-8 line by those UTF-16 columns, at most
  1020 characters, and nothing when start > end, start < 0 or end > the line's length.
- AppendExceptionLine sets arrow_message_private_symbol unless the error has one;
  DecorateErrorStack also puts it above the stack, once (decorated_private_symbol). contextify's
  compiles decorate; ModuleWrap only appends; eval and Function do neither.

## Steps

1. (done) The parser's token errors with V8's text and extent, the Site on the throw
   (jsruntime.ThrownError, js.Exception.Site, js.SyntaxError.Site), node's errorSource,
   appendExceptionLine and decorateErrorStack at contextify's compiles, the CommonJS compile and
   ModuleWrap. Fixture: nodejs/eventloop/testdata/syntaxerrors.js.
2. Early errors (about 48 sites in validate.go, classerrors.go, moduleerrors.go, privatecheck.go,
   supercheck.go, parser.go's regexp checks, and the compiler's earlyError) give V8's text and the
   position V8 reports: redeclarations ("Identifier 'x' has already been declared" at the second
   binding), strict mode (with, delete, octal, eval/arguments, reserved words), classes, modules,
   regular expressions ("Invalid regular expression: /(/: Unterminated group"), break and continue
   ("Illegal break statement", "Undefined label 'x'"), super, new.target and arguments. The
   validators return a positioned error the Parse functions turn into a parser Error, so every
   early error has a Site. IdentPat and Param get positions.
3. The parser's remaining messages against a corpus run under node: every test262 negative/parse
   test's message and extent compared with node's, the differences fixed or listed here.

## Regular expressions

V8 reports a pattern's first error as its RegExpParser meets it, left to right. warp's check was
four passes over the source (modifier groups, duplicate names, quantified lookbehinds, the
unicode-mode escapes) and then the .NET-derived parser, so a pattern got the error of whichever pass
ran first, in .NET's words, and `^*`, `$+`, `\b*` and `(?i)` went through. regexp2.ValidateECMAScript
is now one recursive-descent read of the pattern modelled on RegExpParser (disjunction, quantifier,
group with modifiers and names, atom and class escapes, the v-mode class-set operations), raising
V8's RegExpError text; the literal and the RegExp constructor both run it. The matcher's parser runs
after it, and a pattern only it refuses gets the nearest V8 kind (regexp2.Check).

- Constructor: "Invalid flags supplied to RegExp constructor 'f'"; "Invalid regular expression:
  /src/flags: kind" with the flags in canonical order.
- Literal: "Invalid regular expression flags" at the literal's first character for an unknown or
  repeated flag, over the literal for u with v; "Invalid regular expression: /src/flags: kind" over
  the literal, the flags as written.
- Fixture: internal/js/runtime/testdata/regexp_errors.js, 273 patterns and literals recorded with
  node 23.11.1 (26.15.0 agrees), plus Annex B's `\c` fallback, which the matcher's parser also had
  wrong (`\c]` ate the `]`; `\c0` lost its backslash).
