package test262

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/samyfodil/warp/internal/ast"
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/compiler"
	jsruntime "github.com/samyfodil/warp/internal/js/runtime"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
	"github.com/samyfodil/warp/internal/value"
	"github.com/samyfodil/warp/internal/warpfile"
)

// corpusRoot returns the test262 checkout root, or skips the test when it is absent (so the
// suite stays green on machines without the corpus). Override with TEST262_ROOT; the default
// matches where we clone it for this work.
func corpusRoot(t *testing.T) string {
	t.Helper()
	root := os.Getenv("TEST262_ROOT")
	if root == "" {
		root = "/tmp/test262"
	}
	if _, err := os.Stat(filepath.Join(root, "test", "language", "expressions")); err != nil {
		t.Skipf("test262 corpus not found under %s (set TEST262_ROOT) — skipping", root)
	}
	return root
}

// corpusStackBytes is the VM call-stack budget for the corpus runners. It stays under V8's ~1MB, so a
// program that overflows here also overflows on Node.
const corpusStackBytes = 768 << 10

// sampleCap is how many failing-file paths to record per result bucket (default 8). Raise it via
// WARP_SAMPLE_CAP to dump the full failing set for a directory when hunting a shared-cause cluster.
func sampleCap() int {
	if s := os.Getenv("WARP_SAMPLE_CAP"); s != "" {
		if n, err := strconv.Atoi(s); err == nil {
			return n
		}
	}
	return 8
}

// outcome is one file's parse+compile classification.
type outcome struct {
	bucket string // skip_module | skip_async | parse_fail | compile_unsupported | compile_error | compile_ok | panic
	detail string // an error message, for tallying the dominant blockers
}

// classify runs the front half of the pipeline — parse then compile to bytecode — on one
// test's source and buckets the result. It recovers from panics (the corpus is adversarial;
// a panic on one file must not abort the sweep) and is metadata-aware enough to set aside
// module/async tests, which need machinery beyond the basic expression engine.
func classify(meta Meta, src string) (o outcome) {
	defer func() {
		if r := recover(); r != nil {
			o = outcome{"panic", fmt.Sprint(r)}
		}
	}()
	if meta.Flag("module") {
		return outcome{"skip_module", ""}
	}
	// the async flag affects only how the file is run (it signals via $DONE); see runOne.
	prog, err := parser.Parse("test.js", src)
	if err != nil {
		return outcome{"parse_fail", err.Error()}
	}
	if _, err := compiler.Compile(prog); err != nil {
		if errors.Is(err, compiler.ErrUnsupported) {
			return outcome{"compile_unsupported", err.Error()}
		}
		return outcome{"compile_error", err.Error()}
	}
	return outcome{"compile_ok", ""}
}

var (
	numRe   = regexp.MustCompile(`\d+`)
	quoteRe = regexp.MustCompile(`'[^']*'|"[^"]*"`)
)

// normErr collapses an error message to a shape, so messages that differ only in a position
// or an identifier tally together (the point is to see the dominant blocker, not every site).
func normErr(s string) string {
	s = quoteRe.ReplaceAllString(s, "X")
	s = numRe.ReplaceAllString(s, "N")
	return strings.TrimSpace(s)
}

// TestCoverageExpressions / TestCoverageStatements report how far each file of a test/language/<scope>
// subtree gets through parse+compile; a measurement, not a gate. Run with -v.
func TestCoverageExpressions(t *testing.T) { coverageScope(t, "expressions") }
func TestCoverageStatements(t *testing.T)  { coverageScope(t, "statements") }

func coverageScope(t *testing.T, scope string) {
	root := corpusRoot(t)
	dir := filepath.Join(root, "test", "language", scope)

	counts := map[string]int{}
	parseBlockers := map[string]int{}
	compileBlockers := map[string]int{}
	negativeParseFails := 0
	total := 0

	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".js") || strings.HasSuffix(path, "_FIXTURE.js") {
			return nil
		}
		data, rerr := os.ReadFile(path)
		if rerr != nil {
			return rerr
		}
		src := string(data)
		meta := ParseMeta(src)
		o := classify(meta, src)
		total++
		counts[o.bucket]++
		switch o.bucket {
		case "parse_fail":
			parseBlockers[normErr(o.detail)]++
			if meta.Negative != nil && meta.Negative.Phase == "parse" {
				negativeParseFails++ // an expected failure, not an engine gap
			}
		case "compile_unsupported", "compile_error", "panic":
			compileBlockers[normErr(o.detail)]++
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk: %v", err)
	}
	if total == 0 {
		t.Fatal("no test files found")
	}
	if counts["compile_ok"] == 0 {
		t.Fatalf("no %s files compiled — the pipeline is broken", scope)
	}

	reachable := total - counts["skip_module"]
	t.Logf("\n===== test/language/%s parse+compile coverage =====", scope)
	t.Logf("total files:            %d", total)
	t.Logf("set aside (module):     %d", counts["skip_module"])
	t.Logf("reachable (the rest):   %d", reachable)
	t.Logf("  parse_fail:           %d  (of which negative-parse, i.e. expected: %d)", counts["parse_fail"], negativeParseFails)
	t.Logf("  compile_unsupported:  %d", counts["compile_unsupported"])
	t.Logf("  compile_error:        %d", counts["compile_error"])
	t.Logf("  panic:                %d", counts["panic"])
	t.Logf("  COMPILE_OK:           %d  (%.1f%% of reachable)", counts["compile_ok"], 100*float64(counts["compile_ok"])/float64(reachable))
	t.Logf("\n----- top parse blockers -----")
	for _, kv := range topN(parseBlockers, 15) {
		t.Logf("  %5d  %s", kv.n, kv.s)
	}
	t.Logf("\n----- top compile blockers -----")
	for _, kv := range topN(compileBlockers, 15) {
		t.Logf("  %5d  %s", kv.n, kv.s)
	}
}

type kv struct {
	s string
	n int
}

// corpusDeadlineScale multiplies perFileDeadline. TestZZCorpus's worker pool sets it to the pool
// width: the deadline is a wall-clock proxy for a per-file CPU bound, which N concurrent files dilute.
var corpusDeadlineScale int64 = 1

// perFileDeadline is the per-test wall-clock bound armed before v.Run, so an adversarial or quadratic
// test buckets as "timeout". Default 6s; TEST262_DEADLINE_MS overrides it, 0 disables. Scaled by
// corpusDeadlineScale.
func perFileDeadline() time.Duration {
	base := 6 * time.Second
	if s := os.Getenv("TEST262_DEADLINE_MS"); s != "" {
		if ms, err := strconv.Atoi(s); err == nil {
			base = time.Duration(ms) * time.Millisecond
		}
	}
	return base * time.Duration(atomic.LoadInt64(&corpusDeadlineScale))
}

// arenaMB is the per-test mem arena cap in MiB (default 256; TEST262_ARENA_MB overrides). The backing
// grows lazily.
func arenaMB() int {
	if s := os.Getenv("TEST262_ARENA_MB"); s != "" {
		if mb, err := strconv.Atoi(s); err == nil && mb > 0 {
			return mb
		}
	}
	return 256
}

// includeCache memoizes harness include files by name. includeCacheMu guards it: the corpus worker
// pool calls harnessIncludes concurrently, and a concurrent map write is fatal.
var (
	includeCacheMu sync.Mutex
	includeCache   = map[string]string{}
)

// harnessIncludes returns the source of the non-default harness files a test depends on
// (propertyHelper.js, compareArray.js, …), concatenated to prepend before the test. assert.js and
// sta.js are provided by installHarness as Go builtins, so they are skipped (loading them would
// redefine assert/Test262Error). An unreadable include is skipped — the test then fails as before.
func harnessIncludes(root string, meta Meta) string {
	var b strings.Builder
	for _, inc := range meta.Includes {
		if inc == "assert.js" || inc == "sta.js" {
			continue
		}
		includeCacheMu.Lock()
		src, ok := includeCache[inc]
		includeCacheMu.Unlock()
		if !ok {
			data, err := os.ReadFile(filepath.Join(root, "harness", inc))
			if err != nil {
				continue
			}
			src = string(data)
			includeCacheMu.Lock()
			includeCache[inc] = src
			includeCacheMu.Unlock()
		}
		b.WriteString(src)
		b.WriteByte('\n')
	}
	return b.String()
}

// tierOpts returns the vm tier options ZZ_TIER selects (native, or baseline, its old name; jit, hot
// code only, hot after ZZ_JIT_THRESHOLD calls and back edges). Diffing a native corpus run against a
// bytecode baseline finds tier divergences.
func tierOpts() []jsruntime.Option {
	switch os.Getenv("ZZ_TIER") {
	case "native", "baseline":
		return []jsruntime.Option{jsruntime.WithNative()}
	case "jit":
		return []jsruntime.Option{jsruntime.WithJIT()}
	}
	return nil
}

func init() {
	if n, err := strconv.Atoi(os.Getenv("ZZ_JIT_THRESHOLD")); err == nil {
		jsruntime.SetJITThresholdForTest(uint32(n))
	}
	// ZZ_TIER2_DEOPT=<n> forces each nth guard tier-2 code runs to deoptimize.
	if n, err := strconv.ParseUint(os.Getenv("ZZ_TIER2_DEOPT"), 10, 32); err == nil {
		jsruntime.SetTier2DeoptStressForTest(uint32(n))
	}
	// ZZ_TIER2=<compiler> forces the second tier (docs/74), a function compiling once its calls and
	// back edges reach ZZ_TIER2_CALLS (default 2), or recording from there to ZZ_TIER2_HOT.
	if name := os.Getenv("ZZ_TIER2"); name != "" {
		calls := uint32(2)
		if n, err := strconv.Atoi(os.Getenv("ZZ_TIER2_CALLS")); err == nil {
			calls = uint32(n)
		}
		jsruntime.SetTier2ForTest(name, calls)
		if n, err := strconv.ParseUint(os.Getenv("ZZ_TIER2_HOT"), 10, 32); err == nil {
			jsruntime.SetTier2HotForTest(uint32(n))
		}
	}
	// ZZ_SHAPES=0 turns hidden classes off (docs/45; on by default); ZZ_SHAPECHECK=1 adds the heap-wide layout checker
	// at every collection (slow).
	if os.Getenv("ZZ_SHAPES") == "0" {
		jsruntime.SetShapesForTest(false)
	}
	// ZZ_GEN=1 keeps generations in every VM's arena; ZZ_GEN=verify adds a minor collection every
	// 64 KB allocated, checked within a budget (the runtime package's verifyDue).
	switch os.Getenv("ZZ_GEN") {
	case "1":
		jsruntime.SetGenerationalForTest(true, false)
	case "verify":
		jsruntime.SetGenerationalForTest(true, true)
		mem.SetYoungBudgetForTest(64 << 10)
	}
	// ZZ_INC=1 marks full collections in steps (docs/83); ZZ_INC=verify marks in 4 KB steps every
	// 16 KB allocated and checks every final pause.
	switch os.Getenv("ZZ_INC") {
	case "1":
		jsruntime.SetIncrementalForTest(true, false)
	case "verify":
		jsruntime.SetIncrementalForTest(true, true)
		mem.SetMarkPacingForTest(16<<10, 4<<10)
	}
	if os.Getenv("ZZ_SHAPECHECK") == "1" {
		jsruntime.SetLayoutCheckForTest(true)
	}
	// ZZ_TIER2IR=1 runs every function the tier-2 builder takes on its IR interpreter (bytecode tier);
	// =osr enters each at its first loop's backward jump.
	switch os.Getenv("ZZ_TIER2IR") {
	case "1":
		jsruntime.SetTier2InterpForTest(true, false)
	case "osr":
		jsruntime.SetTier2InterpForTest(true, false)
		jsruntime.SetTier2InterpOSRForTest(true)
	}
}

// splitHarness reports whether the runner compiles a test's harness includes as their own unit
// (v.EvalScript before <main>) instead of concatenating them in front of the test. On by default;
// WARP_SPLIT_HARNESS=0 turns it off. See harnessUnit for the cases that stay concatenated.
func splitHarness() bool { return os.Getenv("WARP_SPLIT_HARNESS") != "0" }

// harnessUnit returns the harness source to evaluate as its own unit for a test, and whether to do
// so at all. Empty/false means "concatenate", which is what every path does by default:
//
//   - WARP_SPLIT_HARNESS=0: the whole scheme is off (see splitHarness).
//   - No includes: nothing to split.
//   - A `flags: [module]` test: its source is parsed with the Module goal and compiled by
//     CompileModule, so the harness text prepended to it would be module code — module-scoped, not
//     global. Evaluating it as a Script instead would move every harness binding from module scope
//     to the global object, which is a different program. Left concatenated.
//
// The strict directive rides along: an onlyStrict test's harness runs strict, so the unit carries it too.
func harnessUnit(root string, meta Meta) (string, bool) {
	if !splitHarness() || meta.Flag("module") {
		return "", false
	}
	inc := harnessIncludes(root, meta)
	if inc == "" {
		return "", false
	}
	if meta.Flag("onlyStrict") && !meta.Flag("raw") {
		inc = "\"use strict\";\n" + inc
	}
	return inc, true
}

// runOne takes a test through parse, compile and run on the VM with the host harness, and buckets
// the outcome. It returns "" for a file that does not compile. A panic buckets as "panic".
func runOne(root, path string, meta Meta, src string) (bucket string) {
	defer func() {
		if r := recover(); r != nil {
			bucket = "panic"
			if os.Getenv("WARP_PANIC") != "" {
				fmt.Fprintf(os.Stderr, "PANIC %s: %v\n%s\n", path, r, debug.Stack())
			}
		}
	}()
	// Harness includes are compiled as their own unit under WARP_SPLIT_HARNESS (via EvalScript, whose
	// artifact cache is keyed by source) instead of being compiled afresh in every test's <main>.
	harness, split := harnessUnit(root, meta)
	if !split {
		src = harnessIncludes(root, meta) + src
	}
	if meta.Flag("onlyStrict") && !meta.Flag("raw") {
		src = "\"use strict\";\n" + src // onlyStrict tests run in strict mode (test262 convention)
	}
	// A `flags: [module]` test parses with the Module goal (top-level using/import/export legal, implicit
	// strict) and its <main> compiles in MODULE mode (returns its namespace; top-level code still runs).
	isModule := meta.Flag("module")
	var prog *ast.Program
	var err error
	if isModule {
		prog, err = parser.ParseModule("test.js", src)
	} else {
		prog, err = parser.Parse("test.js", src)
	}
	if err != nil {
		// A negative test whose error is a parse/early-phase SyntaxError gets exactly that here — it
		// passes. (Other parse failures are genuine engine gaps, excluded from the run pass.)
		if meta.Negative != nil && (meta.Negative.Phase == "parse" || meta.Negative.Phase == "early") {
			return "pass"
		}
		return "" // parse failure — not part of the run pass
	}
	var art *bytecode.Artifact
	if isModule {
		art, err = compiler.CompileModule(prog)
	} else {
		art, err = compiler.Compile(prog)
	}
	if err != nil {
		// A genuine static-semantics Early Error (e.g. global-code `super` / `new.target`) is reported
		// here at compile rather than parse, but it is still the correct SyntaxError a negative:parse
		// test expects — credit it. (A plain compile failure remains a coverage gap, excluded.)
		if meta.Negative != nil && (meta.Negative.Phase == "parse" || meta.Negative.Phase == "early") && errors.Is(err, compiler.ErrEarlySyntax) {
			return "pass"
		}
		return "" // does not compile — not part of the run pass
	}
	// ZZ_WARP=1 runs every file from its .warp form: the program through warpfile.EncodeCode and
	// DecodeCode (docs/09). A file whose round trip fails buckets as warp_error.
	if os.Getenv("ZZ_WARP") == "1" {
		data, err := warpfile.EncodeCode(art)
		if err == nil {
			art, err = warpfile.DecodeCode(data)
		}
		if err != nil {
			return "warp_error"
		}
	}
	// 48 MiB heap (lazily grown): the VM collects at safe points, so this bounds the LIVE set, not total
	// allocation. The \p{...} property-escape suite builds megabyte strings via O(n²) concatenation, so the
	// biggest ones exhaust this and bucket as engine_error — raise it with TEST262_ARENA_MB to measure them.
	// A CanBlockIsFalse file must run on an agent whose [[CanBlock]] is false (INTERPRETING.md) — it is
	// not a claim about the engine but about which of two agent shapes the file applies to, and the two
	// sets are disjoint (CanBlockIsTrue is the other). Everything else runs on the ordinary suspendable
	// agent, which is what a shell's main thread is.
	opts := tierOpts()
	if meta.Flag("CanBlockIsFalse") {
		opts = append(opts, jsruntime.WithCannotBlock())
	}
	v := jsruntime.New(mem.New(arenaMB()<<20, corpusStackBytes), opts...)
	// A VM's arena is ordinary Go memory the collector reclaims on its own, but a SharedArrayBuffer's
	// backing store is OFF-arena, refcounted, and has no finalizer backstop — a corpus run drops 50k+
	// VMs, so the SAB/Atomics files would otherwise pin every store they made for the whole process.
	defer v.Close()
	// LIFO: the agent teardown runs BEFORE the main VM's Close — stop the $262.agent workers this
	// test started (each closes its own VM), then drop the main VM they were talking to. A file that
	// never started an agent pays one map lookup (agent_harness_test.go).
	defer agentTeardown(v)
	isNeg := meta.Negative != nil
	if err := v.LoadProgram(art); err != nil {
		// A main-script GlobalDeclarationInstantiation error (a JS SyntaxError, e.g. `let undefined`)
		// surfaces at load here rather than from Run; a negative test still expects exactly that throw.
		var te *jsruntime.ThrownError
		if isNeg && errors.As(err, &te) {
			return negThrow(v, meta, te.Value)
		}
		return "load_error"
	}
	if err := installHarness(v); err != nil {
		return "harness_error"
	}
	installImportResolver(v, path)
	v.RegisterMainModulePath(path) // a self/circular import resolves back to this module, not a duplicate

	// An async test signals its outcome by calling $DONE() (pass) or $DONE(error) (fail) from a
	// promise reaction — which runs in the microtask drain inside Run. Install $DONE to capture that.
	var done doneState
	if meta.Flag("async") {
		if err := installDone(v, &done); err != nil {
			return "harness_error"
		}
	}

	if d := perFileDeadline(); d > 0 {
		v.SetDeadline(time.Now().Add(d)) // bound an adversarial/quadratic test so it can't hang the sweep
	}
	// The harness unit runs before the entry, under the same deadline; its completion feeds the same rerr,
	// so a throw out of the harness is classified as under concatenation. EvalScript is Script code
	// (non-deletable var/function bindings).
	var rerr error
	if split {
		_, rerr = v.EvalScript(harness)
	}
	if rerr == nil {
		_, rerr = v.Run()
	}
	if errors.Is(rerr, jsruntime.ErrDeadlineExceeded) {
		return "timeout" // correct-but-too-slow (e.g. the O(n²)-string property-escape stress tests)
	}
	if rerr == nil {
		if meta.Flag("async") {
			switch {
			case !done.called:
				return "async_no_done" // the test never settled (often a missing combinator / feature)
			case v.ToBoolean(done.err):
				return bucketThrownValue(v, done.err) // $DONE(error): a failure, classified by the error
			case isNeg:
				return "neg_no_throw"
			default:
				return "pass"
			}
		}
		if isNeg {
			return "neg_no_throw" // expected to fail, but completed
		}
		return "pass"
	}
	var te *jsruntime.ThrownError
	if errors.As(rerr, &te) {
		if isNeg {
			return negThrow(v, meta, te.Value)
		}
		return bucketThrownValue(v, te.Value)
	}
	if os.Getenv("ZZ_VERBOSE_ENGINE_ERROR") != "" {
		// the corpus buckets "engine_error" for any non-ThrownError, non-deadline v.Run failure; this surfaces
		// the underlying Go error without changing the bucket.
		fmt.Fprintf(os.Stderr, "ZZ_VERBOSE_ENGINE_ERROR: %v (%T)\n", rerr, rerr)
	}
	return "engine_error"
}

// installImportResolver wires dynamic import() and every static import to the filesystem: a specifier
// resolves relative to the importing file. A .warp file is decoded, anything else is parsed as an ES
// module; an import attribute "type" ("text", "bytes", "json") selects a synthetic wrapper module
// (`export default <literal>;`) compiled through the ordinary pipeline, the fetched bytes embedded as a
// literal and never parsed as JS. testPath is the on-disk path of the running test. A read/parse/compile
// failure is the resolver error import() rejects with.
//
// resolved is the dedup key the VM reuses (moduleByPath): a synthetic request folds attrs["type"] into it,
// so the same file imported plain and as text are different modules (text-self.js).
func installImportResolver(v *jsruntime.VM, testPath string) {
	v.SetImportResolverAttrs(func(referrer, specifier string, attrs bytecode.ImportAttrs) (*bytecode.Artifact, string, error) {
		if specifier == moduleSourceSpecifier {
			return moduleSourceModule()
		}
		base := filepath.Dir(testPath)
		if referrer != "" {
			base = filepath.Dir(referrer)
		}
		resolved := filepath.Join(base, specifier)
		data, err := os.ReadFile(resolved)
		if err != nil {
			return nil, "", err
		}
		switch t := attrs["type"]; t {
		case "text":
			art, cerr := compileSyntheticModule(resolved, "export default "+jsStringLiteral(string(data))+";")
			return art, resolved + "\x00type=" + t, cerr
		case "bytes":
			// An immutable Uint8Array over the fetched bytes: transferToImmutable moves a fresh (non-
			// resizable) buffer's content into an immutable one, matching CreateBytesModule's default
			// export exactly (immutable ArrayBuffer, .resize()/.transfer() both TypeError).
			src := "export default new Uint8Array(new Uint8Array(" + jsByteArrayLiteral(data) + ").buffer.transferToImmutable());"
			art, cerr := compileSyntheticModule(resolved, src)
			return art, resolved + "\x00type=" + t, cerr
		case "json":
			// JSON module: a Synthetic Module Record whose sole "default" export is JSON.parse(sourceText).
			// Real JSON.parse runs at evaluation — sound JSON semantics incl. __proto__-as-own-property.
			art, cerr := compileSyntheticModule(resolved, "export default JSON.parse("+jsStringLiteral(string(data))+");")
			return art, resolved + "\x00type=" + t, cerr
		case "":
			// no attribute: fall through to the ordinary .warp/.js path below.
		default:
			// The compiler's validateImportAttrs already rejects an unrecognized static "type" with a
			// SyntaxError before this resolver is ever reached; a dynamic import()'s attrs are a runtime
			// value with no equivalent early check, so an unsupported type can still arrive here.
			return nil, "", fmt.Errorf("import attribute type %q is not supported", t)
		}
		if strings.HasSuffix(resolved, ".warp") {
			art, derr := warpfile.DecodeCode(data)
			return art, resolved, derr
		}
		prog, perr := parser.ParseModule(resolved, string(data))
		if perr != nil {
			// Every parser rejection except a translation gap is a genuine module SyntaxError.
			return nil, "", tagModuleSyntax(perr, !errors.Is(perr, parser.ErrUnsupported))
		}
		art, cerr := compiler.CompileModule(prog)
		// Only a declared static-semantics Early Error is a SyntaxError at the compile step; an
		// unsupported construct is an engine gap.
		return art, resolved, tagModuleSyntax(cerr, errors.Is(cerr, compiler.ErrEarlySyntax))
	})
}

// moduleSourceSpecifier is the specifier INTERPRETING.md reserves for "a module that provides a valid
// Module Source". It is not a path, and every request for it gets the same module record.
const moduleSourceSpecifier = "<module source>"

// moduleSourceModule is the host's answer to that specifier: an empty module whose record carries a
// [[ModuleSource]] of class SourceClass (what a real host reports via
// %AbstractModuleSource%.prototype[@@toStringTag]; INTERPRETING.md's example is a WebAssembly module).
// The resolved path is the specifier itself, so the VM's dedup collapses every request onto one record.
func moduleSourceModule() (*bytecode.Artifact, string, error) {
	art, err := compileSyntheticModule(moduleSourceSpecifier, "export {};")
	if err != nil {
		return nil, "", err
	}
	art.ModuleRecord.SourceClass = "WebAssembly.Module"
	return art, moduleSourceSpecifier, nil
}

// compileSyntheticModule parses+compiles a small wrapper module installImportResolver generated itself
// (never the raw fetched content — see its doc). Any failure here is an engine bug, not a corpus
// SyntaxError, so it is returned untagged (a plain TypeError at import(), never jsruntime.ErrModuleSyntax).
func compileSyntheticModule(path, src string) (*bytecode.Artifact, error) {
	prog, perr := parser.ParseModule(path, src)
	if perr != nil {
		return nil, perr
	}
	return compiler.CompileModule(prog)
}

// jsStringLiteral renders s as a JS (and JSON) string literal: json.Marshal's escaping IS a valid JS
// StringLiteral's (double-quoted, \", \\, \n, \uXXXX, ...). json.Marshal a string does not fail on
// invalid UTF-8 — a mid-buffer byte just becomes U+FFFD — so the error return is unreachable for our
// callers; strconv.Quote is the fallback purely so this function's contract holds regardless.
func jsStringLiteral(s string) string {
	lit, err := json.Marshal(s)
	if err != nil {
		return strconv.Quote(s)
	}
	return string(lit)
}

// jsByteArrayLiteral renders data as a JS numeric array literal `[b0,b1,...]`, for CreateBytesModule's
// synthesized `new Uint8Array([...])` source.
func jsByteArrayLiteral(data []byte) string {
	var b strings.Builder
	b.WriteByte('[')
	for i, by := range data {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.Itoa(int(by)))
	}
	b.WriteByte(']')
	return b.String()
}

// tagModuleSyntax marks a resolver failure as a module SyntaxError (jsruntime.ErrModuleSyntax) when isSyntax,
// so import() rejects with a SyntaxError, as for a valid Script that is an invalid Module
// (`var x; function x(){}`).
//
// An engine gap (ErrUnsupported) is never tagged, so a coverage hole cannot masquerade as the
// conformant rejection.
func tagModuleSyntax(err error, isSyntax bool) error {
	if err == nil || !isSyntax {
		return err
	}
	return fmt.Errorf("%w: %v", jsruntime.ErrModuleSyntax, err)
}

// doneState records a $DONE call for an async test: whether it fired and the error it carried (a
// falsy/undefined error means success).
type doneState struct {
	called bool
	err    value.Value
}

// installDone binds the global $DONE(error) async-completion callback to capture into d. test262
// auto-includes doneprintHandle.js for async tests; we provide $DONE directly instead (no print).
func installDone(v *jsruntime.VM, d *doneState) error {
	fn, err := v.DefineHostFunc(func(_ *jsruntime.VM, _ value.Value, args []value.Value) (value.Value, error) {
		d.called = true
		if len(args) > 0 {
			d.err = args[0]
		} else {
			d.err = value.Undefined
		}
		return value.Undefined, nil
	})
	if err != nil {
		return err
	}
	return v.DefineGlobal("$DONE", fn)
}

// bucketThrownValue classifies a thrown (or $DONE-reported) error value by its .name — a Test262Error
// is a failed assertion, an engine ReferenceError/TypeError its own bucket; anything else is throw_other.
// negThrow judges a negative test that threw once running: a parse- or early-phase one should never
// have run (its throw is $DONOTEVALUATE's, or a later one), and a runtime or resolution one must throw
// the error type it names.
func negThrow(v *jsruntime.VM, meta Meta, errv value.Value) string {
	switch {
	case meta.Negative.Phase == "parse" || meta.Negative.Phase == "early":
		return "neg_ran"
	case errName(v, errv) != meta.Negative.Type:
		return "neg_wrong_type"
	}
	return "pass"
}

// errName is a thrown error's name: its name property, or, for a value thrown before the builtins
// exist (a load-time GlobalDeclarationInstantiation error), the "Name:" its string starts with.
func errName(v *jsruntime.VM, errv value.Value) string {
	if errv.IsObjectLike() {
		if n, _ := v.GetProperty(errv, "name"); n.IsString() {
			name, _ := v.StringContent(n)
			return name
		}
	}
	if s := v.ToString(errv); strings.Contains(s, ": ") {
		return s[:strings.Index(s, ": ")]
	}
	return ""
}

func bucketThrownValue(v *jsruntime.VM, errv value.Value) string {
	if errv.IsObjectLike() {
		switch errName(v, errv) {
		case "Test262Error":
			if os.Getenv("WARP_ASSERT") != "" {
				if m, _ := v.GetProperty(errv, "message"); m.IsString() {
					msg, _ := v.StringContent(m)
					fmt.Fprintln(os.Stderr, "ASSERT_FAIL:", msg)
				}
			}
			return "assert_fail"
		case "ReferenceError":
			return "ref_error"
		case "TypeError":
			return "type_error"
		default:
			return "throw_other"
		}
	}
	// Fallback for a thrown primitive / a string error (builtins not installed).
	msg, _ := v.StringContent(errv)
	switch {
	case strings.Contains(msg, "ReferenceError"):
		return "ref_error"
	case strings.Contains(msg, "TypeError"):
		return "type_error"
	default:
		return "throw_other"
	}
}

// refErrorName runs a compilable test under the harness and, if it throws a ReferenceError,
// returns the unbound name — so the sweep can rank which global builtins are missing.
func refErrorName(root string, meta Meta, src string) (name string) {
	defer func() { _ = recover() }()
	src = harnessIncludes(root, meta) + src
	prog, err := parser.Parse("test.js", src)
	if err != nil {
		return ""
	}
	art, err := compiler.Compile(prog)
	if err != nil {
		return ""
	}
	v := jsruntime.New(mem.New(1<<20, 1<<16))
	if v.LoadProgram(art) != nil || installHarness(v) != nil {
		return ""
	}
	_, rerr := v.Run()
	var te *jsruntime.ThrownError
	if errors.As(rerr, &te) {
		// A ReferenceError is an object {name:"ReferenceError", message:"X is not defined"}.
		if n, _ := v.GetProperty(te.Value, "name"); n.IsString() {
			if s, _ := v.StringContent(n); s == "ReferenceError" {
				if m, _ := v.GetProperty(te.Value, "message"); m.IsString() {
					msg, _ := v.StringContent(m)
					return strings.TrimSuffix(msg, " is not defined")
				}
			}
		}
		if msg, ok := v.StringContent(te.Value); ok && strings.HasPrefix(msg, "ReferenceError: ") {
			return strings.TrimSuffix(strings.TrimPrefix(msg, "ReferenceError: "), " is not defined")
		}
	}
	return ""
}

// TestMissingGlobals ranks the unbound global names behind the ref_error bucket, so the next
// builtins to provide are data-driven. Informational; run with -v.
func TestMissingGlobals(t *testing.T) {
	root := corpusRoot(t)
	dir := filepath.Join(root, "test", "language", "expressions")
	missing := map[string]int{}
	total := 0
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, werr error) error {
		if werr != nil {
			return werr
		}
		if d.IsDir() || !strings.HasSuffix(path, ".js") || strings.HasSuffix(path, "_FIXTURE.js") {
			return nil
		}
		data, rerr := os.ReadFile(path)
		if rerr != nil {
			return rerr
		}
		meta := ParseMeta(string(data))
		if meta.Flag("module") || meta.Flag("async") {
			return nil
		}
		if name := refErrorName(root, meta, string(data)); name != "" {
			missing[name]++
			total++
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk: %v", err)
	}
	t.Logf("ref_error unbound globals (%d total):", total)
	for _, kv := range topN(missing, 25) {
		t.Logf("  %5d  %s", kv.n, kv.s)
	}
}

// typeErrorMessage runs a compilable test under the harness and, if it throws a TypeError, returns
// its .message with quoted bits normalized (the shared quoteRe) — so the sweep can rank what is
// behind the type_error bucket.
func typeErrorMessage(root string, meta Meta, src string) (msg string) {
	defer func() { _ = recover() }()
	src = harnessIncludes(root, meta) + src
	prog, err := parser.Parse("test.js", src)
	if err != nil {
		return ""
	}
	art, err := compiler.Compile(prog)
	if err != nil {
		return ""
	}
	v := jsruntime.New(mem.New(1<<20, 1<<16))
	if v.LoadProgram(art) != nil || installHarness(v) != nil {
		return ""
	}
	_, rerr := v.Run()
	var te *jsruntime.ThrownError
	if errors.As(rerr, &te) && te.Value.IsObjectLike() {
		if n, _ := v.GetProperty(te.Value, "name"); n.IsString() {
			if s, _ := v.StringContent(n); s == "TypeError" {
				if m, _ := v.GetProperty(te.Value, "message"); m.IsString() {
					raw, _ := v.StringContent(m)
					return quoteRe.ReplaceAllString(raw, "'…'")
				}
			}
		}
	}
	return ""
}

// TestTypeErrorCauses ranks the TypeError messages behind the type_error bucket, so the next
// missing methods/APIs are data-driven. Informational; run with -v.
func TestTypeErrorCauses(t *testing.T) {
	root := corpusRoot(t)
	dir := filepath.Join(root, "test", "language", "expressions")
	causes := map[string]int{}
	total := 0
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, werr error) error {
		if werr != nil {
			return werr
		}
		if d.IsDir() || !strings.HasSuffix(path, ".js") || strings.HasSuffix(path, "_FIXTURE.js") {
			return nil
		}
		data, rerr := os.ReadFile(path)
		if rerr != nil {
			return rerr
		}
		meta := ParseMeta(string(data))
		if meta.Flag("module") || meta.Flag("async") {
			return nil
		}
		if msg := typeErrorMessage(root, meta, string(data)); msg != "" {
			causes[msg]++
			total++
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk: %v", err)
	}
	t.Logf("type_error messages (%d total):", total)
	for _, kv := range topN(causes, 25) {
		t.Logf("  %5d  %s", kv.n, kv.s)
	}

	// For the dominant "... is not a function" bucket, tally the method names called in those
	// files (over-counts the defined ones too, but the missing APIs rise to the top).
	callees := map[string]int{}
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, werr error) error {
		if werr != nil || d.IsDir() || !strings.HasSuffix(path, ".js") || strings.HasSuffix(path, "_FIXTURE.js") {
			return werr
		}
		data, _ := os.ReadFile(path)
		meta := ParseMeta(string(data))
		if meta.Flag("module") || meta.Flag("async") {
			return nil
		}
		if !strings.HasSuffix(typeErrorMessage(root, meta, string(data)), " is not a function") {
			return nil
		}
		for _, m := range calleeRe.FindAllStringSubmatch(string(data), -1) {
			callees[m[1]]++
		}
		return nil
	})
	t.Logf(`method names called in the "... is not a function" files (top, over-counts):`)
	for _, kv := range topN(callees, 25) {
		t.Logf("  %5d  .%s()", kv.n, kv.s)
	}
}

// calleeRe matches a `.method(` call so the diagnostic can rank which methods the failing files use.
var calleeRe = regexp.MustCompile(`\.([A-Za-z_$][\w$]*)\s*\(`)

// TestRunExpressions / TestRunStatements run the compilable subset of a test/language/<scope>
// subtree on the bytecode VM with the host harness and report the outcome buckets — the actual
// conformance signal (a file that compiles is not necessarily correct). Informational; each asserts
// only that some files ran. Run with -v.
func TestRunExpressions(t *testing.T) { runScope(t, "expressions") }
func TestRunStatements(t *testing.T)  { runScope(t, "statements") }

// TestRunBuiltins runs a test/built-ins subtree (default JSON; override with BUILTINS_DIR) the same
// way runScope runs the language scopes, reporting pass/fail buckets for the compilable subset.
func TestRunBuiltins(t *testing.T) {
	root := corpusRoot(t)
	sub := os.Getenv("BUILTINS_DIR")
	if sub == "" {
		sub = "JSON"
	}
	dir := filepath.Join(root, "test", "built-ins", sub)

	counts := map[string]int{}
	samples := map[string][]string{}
	ran := 0
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, werr error) error {
		if werr != nil {
			return werr
		}
		if d.IsDir() || !strings.HasSuffix(path, ".js") || strings.HasSuffix(path, "_FIXTURE.js") {
			return nil
		}
		data, rerr := os.ReadFile(path)
		if rerr != nil {
			return rerr
		}
		src := string(data)
		meta := ParseMeta(src)
		if meta.Flag("module") {
			return nil
		}
		if os.Getenv("WARP_DEBUG_FILES") != "" {
			fmt.Fprintln(os.Stderr, "RUNNING", path)
		}
		bucket := runOne(root, path, meta, src)
		if bucket == "" {
			return nil // did not compile — out of scope here
		}
		ran++
		counts[bucket]++
		if bucket != "pass" && len(samples[bucket]) < sampleCap() {
			if rel, rerr := filepath.Rel(root, path); rerr == nil {
				samples[bucket] = append(samples[bucket], rel)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk: %v", err)
	}
	if ran == 0 {
		t.Fatalf("no compilable built-ins/%s files ran", sub)
	}

	t.Logf("\n===== test/built-ins/%s run results (compilable subset) =====", sub)
	t.Logf("ran (compiled):   %d", ran)
	t.Logf("  PASS:           %d  (%.1f%% of compiled)", counts["pass"], 100*float64(counts["pass"])/float64(ran))
	for _, b := range []string{"assert_fail", "ref_error", "type_error", "throw_other", "async_no_done", "neg_no_throw", "timeout", "engine_error", "load_error", "harness_error", "panic"} {
		if counts[b] == 0 {
			continue
		}
		t.Logf("  %-15s %d", b+":", counts[b])
		for _, s := range samples[b] {
			t.Logf("        %s", s)
		}
	}
}

// TestRunIntl402 runs a test/intl402 subtree (default "Intl"; override with INTL_DIR) the same way
// TestRunBuiltins runs the built-ins tree. intl402 has its own Temporal subtree (couples to the
// Temporal subsystem) — measure per-block.
func TestRunIntl402(t *testing.T) {
	root := corpusRoot(t)
	sub := os.Getenv("INTL_DIR")
	if sub == "" {
		sub = "Intl"
	}
	dir := filepath.Join(root, "test", "intl402", sub)

	counts := map[string]int{}
	samples := map[string][]string{}
	ran := 0
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, werr error) error {
		if werr != nil {
			return werr
		}
		if d.IsDir() || !strings.HasSuffix(path, ".js") || strings.HasSuffix(path, "_FIXTURE.js") {
			return nil
		}
		data, rerr := os.ReadFile(path)
		if rerr != nil {
			return rerr
		}
		src := string(data)
		meta := ParseMeta(src)
		if meta.Flag("module") {
			return nil
		}
		if os.Getenv("WARP_DEBUG_FILES") != "" {
			fmt.Fprintln(os.Stderr, "RUNNING", path)
		}
		bucket := runOne(root, path, meta, src)
		if bucket == "" {
			return nil // did not compile — out of scope here
		}
		ran++
		counts[bucket]++
		if bucket != "pass" && len(samples[bucket]) < sampleCap() {
			if rel, rerr := filepath.Rel(root, path); rerr == nil {
				samples[bucket] = append(samples[bucket], rel)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk: %v", err)
	}
	if ran == 0 {
		t.Fatalf("no compilable intl402/%s files ran", sub)
	}

	t.Logf("\n===== test/intl402/%s run results (compilable subset) =====", sub)
	t.Logf("ran (compiled):   %d", ran)
	t.Logf("  PASS:           %d  (%.1f%% of compiled)", counts["pass"], 100*float64(counts["pass"])/float64(ran))
	for _, b := range []string{"assert_fail", "ref_error", "type_error", "throw_other", "async_no_done", "neg_no_throw", "timeout", "engine_error", "load_error", "harness_error", "panic"} {
		if counts[b] == 0 {
			continue
		}
		t.Logf("  %-15s %d", b+":", counts[b])
		for _, s := range samples[b] {
			t.Logf("        %s", s)
		}
	}
}

func runScope(t *testing.T, scope string) {
	root := corpusRoot(t)
	dir := filepath.Join(root, "test", "language", scope)

	counts := map[string]int{}
	samples := map[string][]string{}
	ran := 0
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, werr error) error {
		if werr != nil {
			return werr
		}
		if d.IsDir() || !strings.HasSuffix(path, ".js") || strings.HasSuffix(path, "_FIXTURE.js") {
			return nil
		}
		data, rerr := os.ReadFile(path)
		if rerr != nil {
			return rerr
		}
		src := string(data)
		meta := ParseMeta(src)
		bucket := runOne(root, path, meta, src) // module tests now run via the Module-goal path (see runOne)
		if bucket == "" {
			return nil // did not compile — out of scope here
		}
		ran++
		counts[bucket]++
		if bucket != "pass" && len(samples[bucket]) < 6 {
			if rel, rerr := filepath.Rel(root, path); rerr == nil {
				samples[bucket] = append(samples[bucket], rel)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk: %v", err)
	}
	if ran == 0 {
		t.Fatalf("no compilable %s files ran", scope)
	}

	t.Logf("\n===== test/language/%s run results (compilable subset) =====", scope)
	t.Logf("ran (compiled):   %d", ran)
	t.Logf("  PASS:           %d  (%.1f%% of compiled)", counts["pass"], 100*float64(counts["pass"])/float64(ran))
	for _, b := range []string{"assert_fail", "ref_error", "type_error", "throw_other", "async_no_done", "neg_no_throw", "timeout", "engine_error", "load_error", "harness_error", "panic"} {
		if counts[b] == 0 {
			continue
		}
		t.Logf("  %-15s %d", b+":", counts[b])
		for _, s := range samples[b] {
			t.Logf("        %s", s)
		}
	}
}

// TestFailureFeatures clusters the non-passing compiled files (both scopes) by their test262
// `features:` tag, so we can see what the diffuse assert_fail/type_error/ref_error tail is actually
// testing — i.e. which deferred subsystem (BigInt, Proxy, class-fields, …) would buy the most passes.
// A file with no features tag falls in "(untagged)". Informational; run with -v.
func TestFailureFeatures(t *testing.T) {
	root := corpusRoot(t)
	byFeature := map[string]int{} // feature -> count of failing files mentioning it
	byFeatureBucket := map[string]map[string]int{}
	untagged := 0
	for _, scope := range []string{"expressions", "statements"} {
		dir := filepath.Join(root, "test", "language", scope)
		_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, werr error) error {
			if werr != nil || d.IsDir() || !strings.HasSuffix(path, ".js") || strings.HasSuffix(path, "_FIXTURE.js") {
				return werr
			}
			data, rerr := os.ReadFile(path)
			if rerr != nil {
				return rerr
			}
			meta := ParseMeta(string(data))
			if meta.Flag("module") {
				return nil
			}
			bucket := runOne(root, path, meta, string(data))
			if bucket == "" || bucket == "pass" {
				return nil
			}
			if len(meta.Features) == 0 {
				untagged++
				return nil
			}
			for _, f := range meta.Features {
				byFeature[f]++
				if byFeatureBucket[f] == nil {
					byFeatureBucket[f] = map[string]int{}
				}
				byFeatureBucket[f][bucket]++
			}
			return nil
		})
	}
	t.Logf("failing files clustered by features: tag (a file counts under each of its tags):")
	t.Logf("  %5d  (untagged)", untagged)
	for _, kv := range topN(byFeature, 40) {
		t.Logf("  %5d  %-30s %v", kv.n, kv.s, byFeatureBucket[kv.s])
	}
}

// assertFailMessage runs a compilable test and, if it fails an assertion (a thrown Test262Error, or
// an async test reporting one via $DONE), returns that Test262Error's .message — the "first
// divergence". Mirrors runOne's run path (import resolver + async $DONE) so it sees the same failures.
func assertFailMessage(root, path string, meta Meta, src string) (msg string) {
	defer func() { _ = recover() }()
	src = harnessIncludes(root, meta) + src
	if meta.Flag("onlyStrict") && !meta.Flag("raw") {
		src = "\"use strict\";\n" + src
	}
	prog, err := parser.Parse("test.js", src)
	if err != nil {
		return ""
	}
	art, err := compiler.Compile(prog)
	if err != nil {
		return ""
	}
	v := jsruntime.New(mem.New(1<<20, 1<<16))
	if v.LoadProgram(art) != nil || installHarness(v) != nil {
		return ""
	}
	installImportResolver(v, path)
	v.RegisterMainModulePath(path) // a self/circular import resolves back to this module, not a duplicate
	var done doneState
	if meta.Flag("async") {
		if installDone(v, &done) != nil {
			return ""
		}
	}
	_, rerr := v.Run()
	var errv value.Value
	switch {
	case rerr != nil:
		var te *jsruntime.ThrownError
		if !errors.As(rerr, &te) {
			return ""
		}
		errv = te.Value
	case meta.Flag("async") && done.called && v.ToBoolean(done.err):
		errv = done.err
	default:
		return ""
	}
	if !errv.IsObjectLike() {
		return ""
	}
	if n, _ := v.GetProperty(errv, "name"); !n.IsString() {
		return ""
	} else if s, _ := v.StringContent(n); s != "Test262Error" {
		return ""
	}
	m, _ := v.GetProperty(errv, "message")
	raw, _ := v.StringContent(m)
	return strings.TrimSpace(quoteRe.ReplaceAllString(raw, "'…'"))
}

// TestAssertFailCauses clusters the assert_fail bucket (both scopes) by the Test262Error message —
// the actual assertion that diverged, with quoted bits normalized. Default sameValue messages carry
// only the type categories (see valueRepr), so e.g. "Expected SameValue(undefined, object)…" groups
// every "we returned undefined where an object was expected" failure together regardless of feature.
// Informational; run with -v. Sample files per cluster are printed for drill-down.
func TestAssertFailCauses(t *testing.T) {
	root := corpusRoot(t)
	msgs := map[string]int{}
	samples := map[string][]string{}
	total := 0
	for _, scope := range []string{"expressions", "statements"} {
		dir := filepath.Join(root, "test", "language", scope)
		_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, werr error) error {
			if werr != nil || d.IsDir() || !strings.HasSuffix(path, ".js") || strings.HasSuffix(path, "_FIXTURE.js") {
				return werr
			}
			data, rerr := os.ReadFile(path)
			if rerr != nil {
				return rerr
			}
			meta := ParseMeta(string(data))
			if meta.Flag("module") {
				return nil
			}
			msg := assertFailMessage(root, path, meta, string(data))
			if msg == "" {
				return nil
			}
			msgs[msg]++
			total++
			if len(samples[msg]) < 4 {
				if rel, e := filepath.Rel(root, path); e == nil {
					samples[msg] = append(samples[msg], rel)
				}
			}
			return nil
		})
	}
	t.Logf("assert_fail messages (%d total, both scopes):", total)
	for _, kv := range topN(msgs, 40) {
		t.Logf("  %5d  %s", kv.n, kv.s)
		for _, s := range samples[kv.s] {
			t.Logf("            %s", s)
		}
	}
}

// topN returns the n highest-count entries of m, descending.
func topN(m map[string]int, n int) []kv {
	out := make([]kv, 0, len(m))
	for s, c := range m {
		out = append(out, kv{s, c})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].n != out[j].n {
			return out[i].n > out[j].n
		}
		return out[i].s < out[j].s
	})
	if len(out) > n {
		out = out[:n]
	}
	return out
}
