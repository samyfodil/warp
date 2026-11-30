# test262 V8-parity report

Corpus: **50606** tests (language + built-ins + intl402). Node: v23.11.1.

## Our engine
- PASS: **50564** (99.9%)
- run-fail (compiled, wrong result): **42**
- compile-skip (didn't parse/compile — feature gaps): **0**

## Parity gap vs Node (the actionable diff)
- **0** tests: **Node passes, we fail** → THE GAP TO CLOSE
  - 0 compiled but wrong result (bugs)
  - 0 did not compile (missing features)
- 3 tests: **Node lacks the feature** (Temporal, immutable ArrayBuffer) → we're ahead, not a gap
- 39 tests: we fail AND Node fails → genuine legacy/unwinnable (ignore)
- 0 tests: still uncovered by the Node runners (module/async ARE covered via the subprocess runner)
- 0 tests: we pass but Node fails (only meaningful if our-pass set were Node-checked)

## Real bugs (compiled, wrong, Node-pass) — by area

## Real bugs — by failure bucket

## Missing features (compile-skip, Node-pass) — by area

## We fail, and it is NOT a gap (Node fails too, or Node lacks the feature) — by area
-     6  language/expressions/call
-     4  language/statements/for
-     3  language/statements/switch
-     3  language/statements/try
-     2  built-ins/Temporal/PlainMonthDay
-     2  language/expressions/coalesce
-     2  language/expressions/conditional
-     2  language/expressions/tagged-template
-     2  language/statements/block
-     2  language/statements/class
-     2  language/statements/if
-     1  built-ins/TypedArray/prototype
-     1  intl402/Collator/prototype
-     1  language/expressions/comma
-     1  language/expressions/logical-and
-     1  language/expressions/logical-or
-     1  language/expressions/tco-pos.js
-     1  language/identifier-resolution/assign-to-global-undefined.js
-     1  language/import/import-defer
-     1  language/statements/do-while
-     1  language/statements/labeled
-     1  language/statements/return
-     1  language/statements/while

Every one of them:
- `assert_fail`  test/built-ins/Temporal/PlainMonthDay/prototype/with/basic.js
- `type_error`  test/built-ins/Temporal/PlainMonthDay/prototype/with/iso-year-used-only-for-overflow.js
- `type_error`  test/built-ins/TypedArray/prototype/slice/speciesctor-return-same-buffer-with-offset.js
- `assert_fail`  test/intl402/Collator/prototype/resolvedOptions/resolved-collation-unicode-extensions-and-options.js
- `throw_other`  test/language/expressions/call/tco-call-args.js
- `throw_other`  test/language/expressions/call/tco-member-args.js
- `throw_other`  test/language/expressions/call/tco-non-eval-function-dynamic.js
- `throw_other`  test/language/expressions/call/tco-non-eval-function.js
- `throw_other`  test/language/expressions/call/tco-non-eval-global.js
- `throw_other`  test/language/expressions/call/tco-non-eval-with.js
- `throw_other`  test/language/expressions/coalesce/tco-pos-null.js
- `throw_other`  test/language/expressions/coalesce/tco-pos-undefined.js
- `throw_other`  test/language/expressions/comma/tco-final.js
- `throw_other`  test/language/expressions/conditional/tco-cond.js
- `throw_other`  test/language/expressions/conditional/tco-pos.js
- `throw_other`  test/language/expressions/logical-and/tco-right.js
- `throw_other`  test/language/expressions/logical-or/tco-right.js
- `throw_other`  test/language/expressions/tagged-template/tco-call.js
- `throw_other`  test/language/expressions/tagged-template/tco-member.js
- `throw_other`  test/language/expressions/tco-pos.js
- `neg_no_throw`  test/language/identifier-resolution/assign-to-global-undefined.js
- `assert_fail`  test/language/import/import-defer/evaluation-triggers/ignore-private-name-access.js
- `throw_other`  test/language/statements/block/tco-stmt-list.js
- `throw_other`  test/language/statements/block/tco-stmt.js
- `assert_fail`  test/language/statements/class/elements/private-class-field-on-nonextensible-objects.js
- `assert_fail`  test/language/statements/class/subclass/private-class-field-on-nonextensible-return-override.js
- `throw_other`  test/language/statements/do-while/tco-body.js
- `throw_other`  test/language/statements/for/tco-const-body.js
- `throw_other`  test/language/statements/for/tco-let-body.js
- `throw_other`  test/language/statements/for/tco-lhs-body.js
- `throw_other`  test/language/statements/for/tco-var-body.js
- `throw_other`  test/language/statements/if/tco-else-body.js
- `throw_other`  test/language/statements/if/tco-if-body.js
- `throw_other`  test/language/statements/labeled/tco.js
- `throw_other`  test/language/statements/return/tco.js
- `throw_other`  test/language/statements/switch/tco-case-body-dflt.js
- `throw_other`  test/language/statements/switch/tco-case-body.js
- `throw_other`  test/language/statements/switch/tco-dftl-body.js
- `throw_other`  test/language/statements/try/tco-catch-finally.js
- `throw_other`  test/language/statements/try/tco-catch.js
- `throw_other`  test/language/statements/try/tco-finally.js
- `throw_other`  test/language/statements/while/tco-body.js

