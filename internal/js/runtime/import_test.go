package runtime

import (
	"errors"
	"fmt"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
	"github.com/samyfodil/warp/internal/value"
	"github.com/samyfodil/warp/internal/warpfile"
)

// compileModuleArt parses+compiles src as an ES module (module-mode <main> returns the namespace).
func compileModuleArt(t *testing.T, src string) *bytecode.Artifact {
	t.Helper()
	prog, err := parser.ParseModule("mod.js", src)
	if err != nil {
		t.Fatalf("parse module: %v", err)
	}
	art, err := compiler.CompileModule(prog)
	if err != nil {
		t.Fatalf("compile module: %v", err)
	}
	return art
}

// runImport runs a script that imports a module and reports the resolved namespace (or rejection
// reason) to a $report host function, returning whatever $report captured. resolver maps the
// specifier to an artifact; the script wires .then/.catch to $report.
func runImport(t *testing.T, script string, resolver func(referrer, spec string) (*bytecode.Artifact, string, error)) (value.Value, *VM) {
	t.Helper()
	m := mem.New(1<<20, 1<<16)
	v := loadVM(t, m, script)
	if err := v.InstallBuiltins(); err != nil {
		t.Fatalf("InstallBuiltins: %v", err)
	}
	v.SetImportResolver(resolver)
	var captured value.Value
	fn, err := v.DefineHostFunc(func(_ *VM, _ value.Value, args []value.Value) (value.Value, error) {
		captured = arg(args, 0)
		return value.Undefined, nil
	})
	if err != nil {
		t.Fatalf("DefineHostFunc: %v", err)
	}
	if err := v.DefineGlobal("$report", fn); err != nil {
		t.Fatalf("DefineGlobal: %v", err)
	}
	if _, err := v.Run(); err != nil {
		t.Fatalf("run: %v", err)
	}
	return captured, v
}

// TestDynamicImportNamespace imports a leaf module and checks the namespace exposes default + named
// + renamed exports with the right values.
func TestDynamicImportNamespace(t *testing.T) {
	art := compileModuleArt(t, `const x = 'Test262'; const y = 42; export default y; export { x, y as z };`)
	ns, v := runImport(t, `import('mod').then(function(n){ $report(n); });`,
		func(_, spec string) (*bytecode.Artifact, string, error) { return art, spec, nil })

	if !ns.IsObjectLike() {
		t.Fatalf("namespace is not an object: %v", ns)
	}
	def, _ := v.getMember(ns.Ref(), "default")
	wantNumber(t, "ns.default", def, 42)
	z, _ := v.getMember(ns.Ref(), "z")
	wantNumber(t, "ns.z", z, 42)
	x, _ := v.getMember(ns.Ref(), "x")
	if got := v.toString(x); got != "Test262" {
		t.Fatalf("ns.x = %q, want Test262", got)
	}
}

// TestDynamicImportReject checks that a resolver failure rejects the promise with a TypeError (the
// catch handler receives it), rather than throwing synchronously.
func TestDynamicImportReject(t *testing.T) {
	reason, v := runImport(t, `import('missing').catch(function(e){ $report(e); });`,
		func(_, _ string) (*bytecode.Artifact, string, error) {
			return nil, "", errors.New("file does not exist")
		})
	if !reason.IsObjectLike() {
		t.Fatalf("rejection reason is not an error object: %v", reason)
	}
	name, _ := v.getMember(reason.Ref(), "name")
	if got := v.toString(name); got != "TypeError" {
		t.Fatalf("rejection name = %q, want TypeError", got)
	}
}

// TestDynamicImportSyntaxErrorReject checks the OTHER half of the resolver-failure split: a module the
// host fetched but could not parse rejects with a SyntaxError (the resolver tags it ErrModuleSyntax),
// while an untagged failure stays the host-resolution TypeError of TestDynamicImportReject. This is
// what `import()` of a file that is a valid Script but an invalid Module must produce.
func TestDynamicImportSyntaxErrorReject(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"tagged parse failure", fmt.Errorf("%w: Line 1:1 unexpected token", ErrModuleSyntax), "SyntaxError"},
		{"untagged host failure", errors.New("file does not exist"), "TypeError"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reason, v := runImport(t, `import('mod').catch(function(e){ $report(e); });`,
				func(_, _ string) (*bytecode.Artifact, string, error) { return nil, "", tc.err })
			if !reason.IsObjectLike() {
				t.Fatalf("rejection reason is not an error object: %v", reason)
			}
			name, _ := v.getMember(reason.Ref(), "name")
			if got := v.toString(name); got != tc.want {
				t.Fatalf("rejection name = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestImportSourcePhase covers `import.source(specifier)`. Every module this engine loads is a Source
// Text Module Record, whose GetModuleSource always throws a SyntaxError (16.2.1.7.2), so a successful
// load still rejects — with a SyntaxError, distinct from the TypeError an unresolvable specifier
// gives. Crucially the target module is LOADED but never EVALUATED: the source phase settles before
// Link, so `import.source` must have no side effects on it.
func TestImportSourcePhase(t *testing.T) {
	art := compileModuleArt(t, `$tick(); export default 1;`)
	evaluations := 0
	resolves := 0
	m := mem.New(1<<20, 1<<16)
	v := loadVM(t, m, `import.source('mod').then(
		function (s) { $report('resolved:' + s); },
		function (e) { $report('rejected:' + e.name); });`)
	if err := v.InstallBuiltins(); err != nil {
		t.Fatalf("InstallBuiltins: %v", err)
	}
	v.SetImportResolver(func(_, spec string) (*bytecode.Artifact, string, error) {
		resolves++
		if spec == "missing" {
			return nil, "", errors.New("file does not exist")
		}
		return art, spec, nil
	})
	var captured value.Value
	fn, err := v.DefineHostFunc(func(_ *VM, _ value.Value, args []value.Value) (value.Value, error) {
		captured = arg(args, 0)
		return value.Undefined, nil
	})
	if err != nil {
		t.Fatalf("DefineHostFunc: %v", err)
	}
	if err := v.DefineGlobal("$report", fn); err != nil {
		t.Fatalf("DefineGlobal: %v", err)
	}
	tick, err := v.DefineHostFunc(func(_ *VM, _ value.Value, _ []value.Value) (value.Value, error) {
		evaluations++
		return value.Undefined, nil
	})
	if err != nil {
		t.Fatalf("DefineHostFunc: %v", err)
	}
	if err := v.DefineGlobal("$tick", tick); err != nil {
		t.Fatalf("DefineGlobal: %v", err)
	}
	if _, err := v.Run(); err != nil {
		t.Fatalf("run: %v", err)
	}
	if got := v.toString(captured); got != "rejected:SyntaxError" {
		t.Fatalf("import.source outcome = %q, want rejected:SyntaxError", got)
	}
	if resolves != 1 {
		t.Fatalf("resolver called %d times, want 1 (the module IS loaded)", resolves)
	}
	if evaluations != 0 {
		t.Fatalf("module body ran %d times, want 0 (the source phase settles before Link)", evaluations)
	}

	// A load failure wins over the GetModuleSource SyntaxError: it happens during Load, before Link.
	reason, v2 := runImport(t, `import.source('missing').catch(function(e){ $report(e); });`,
		func(_, _ string) (*bytecode.Artifact, string, error) {
			return nil, "", errors.New("file does not exist")
		})
	name, _ := v2.getMember(reason.Ref(), "name")
	if got := v2.toString(name); got != "TypeError" {
		t.Fatalf("unresolvable import.source rejection name = %q, want TypeError", got)
	}
}

// TestImportSourceDeclaration covers the static `import source x from "mod"` declaration: the module
// is loaded, then InitializeEnvironment throws a SyntaxError because a Source Text Module Record has
// no [[ModuleSource]]. The throw precedes the binding, and the target module never evaluates.
func TestImportSourceDeclaration(t *testing.T) {
	dep := compileModuleArt(t, `$tick(); export default 1;`)
	main := compileModuleArt(t, `import source s from 'dep'; $tick();`)
	evaluations := 0
	v := New(mem.New(1<<20, 1<<16))
	if err := v.InstallBuiltins(); err != nil {
		t.Fatalf("InstallBuiltins: %v", err)
	}
	tick, err := v.DefineHostFunc(func(_ *VM, _ value.Value, _ []value.Value) (value.Value, error) {
		evaluations++
		return value.Undefined, nil
	})
	if err != nil {
		t.Fatalf("DefineHostFunc: %v", err)
	}
	if err := v.DefineGlobal("$tick", tick); err != nil {
		t.Fatalf("DefineGlobal: %v", err)
	}
	v.SetImportResolver(func(_, spec string) (*bytecode.Artifact, string, error) { return dep, spec, nil })
	if err := v.LoadByteCode(main); err != nil {
		t.Fatalf("load: %v", err)
	}
	_, rerr := v.Run()
	var te *ThrownError
	if !errors.As(rerr, &te) {
		t.Fatalf("run: err = %v, want a *ThrownError (SyntaxError)", rerr)
	}
	name, _ := v.getMember(te.Value.Ref(), "name")
	if got := v.toString(name); got != "SyntaxError" {
		t.Fatalf("thrown name = %q, want SyntaxError", got)
	}
	if evaluations != 0 {
		t.Fatalf("$tick ran %d times, want 0 (neither the dependency nor the rest of main runs)", evaluations)
	}
}

// TestDynamicImportWarpRoundTrip proves .warp parity: a module-mode artifact encoded to a .warp blob
// and decoded back imports to the same namespace as the original artifact.
func TestDynamicImportWarpRoundTrip(t *testing.T) {
	art := compileModuleArt(t, `export default 7; export const k = 'ok';`)
	blob, err := warpfile.EncodeCode(art)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	decoded, err := warpfile.DecodeCode(blob)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	ns, v := runImport(t, `import('mod.warp').then(function(n){ $report(n); });`,
		func(_, spec string) (*bytecode.Artifact, string, error) { return decoded, spec, nil })

	if !ns.IsObjectLike() {
		t.Fatalf("namespace is not an object: %v", ns)
	}
	def, _ := v.getMember(ns.Ref(), "default")
	wantNumber(t, "ns.default", def, 7)
	k, _ := v.getMember(ns.Ref(), "k")
	if got := v.toString(k); got != "ok" {
		t.Fatalf("ns.k = %q, want ok", got)
	}
}

// TestDynamicImportNamespaceExotic checks the Module Namespace exotic semantics: null prototype,
// non-extensible, Symbol.toStringTag "Module", a failing [[Set]], and a failing [[Delete]] of an
// export (configurable:false), while [[GetOwnProperty]] reports the export writable+enumerable.
func TestDynamicImportNamespaceExotic(t *testing.T) {
	art := compileModuleArt(t, `export const x = 'Test262';`)
	ns, v := runImport(t, `import('mod').then(function(n){ $report(n); });`,
		func(_, spec string) (*bytecode.Artifact, string, error) { return art, spec, nil })
	if !ns.IsObjectLike() {
		t.Fatalf("namespace is not an object: %v", ns)
	}
	ref := ns.Ref()
	if !v.isNamespace(ref) {
		t.Fatalf("namespace is not flagged as a Module Namespace exotic")
	}
	if v.readU32(ref, value.ObjProtoOff) != 0 {
		t.Fatalf("namespace [[GetPrototypeOf]] is not null")
	}
	if v.isExtensible(ref) {
		t.Fatalf("namespace is extensible, want non-extensible")
	}
	tag, _ := v.readMember(ns, ref, v.symToStringTag)
	if got := v.toString(tag); got != "Module" {
		t.Fatalf("ns[Symbol.toStringTag] = %q, want Module", got)
	}
	// [[Set]] always fails.
	kr, _ := v.internPropKey("x")
	if ok, _ := v.setPropResult(ref, kr, value.Number(1)); ok {
		t.Fatalf("[[Set]] of an export succeeded, want failure")
	}
	x, _ := v.getMember(ref, "x")
	if got := v.toString(x); got != "Test262" {
		t.Fatalf("export value mutated to %q after a [[Set]]", got)
	}
	// [[Delete]] of an export fails (configurable:false); the descriptor reports writable+enumerable.
	if v.deleteProp(ref, kr) {
		t.Fatalf("[[Delete]] of an export succeeded, want failure")
	}
	_, flags, found := v.getOwnProp(ref, kr)
	if !found || flags&value.PropWritable == 0 || flags&value.PropEnumerable == 0 || flags&value.PropConfigurable != 0 {
		t.Fatalf("export descriptor flags = %b, want writable+enumerable, !configurable", flags)
	}
}

// TestModuleLinking checks static re-exports: a named re-export (`export {a as x} from`), a star
// re-export (`export *`, which copies named exports but not default and not names an explicit export
// already provides), and a local export — all surfacing on the importing module's namespace.
func TestModuleLinking(t *testing.T) {
	dep := compileModuleArt(t, `export const a = 1; export const b = 2; export default 9;`)
	main := compileModuleArt(t, `export { a as x } from 'dep'; export * from 'dep'; export const own = 5;`)
	resolver := func(_, spec string) (*bytecode.Artifact, string, error) {
		if spec == "dep" {
			return dep, "dep", nil
		}
		return main, "main", nil
	}
	ns, v := runImport(t, `import('main').then(function(n){ $report(n); });`, resolver)
	if !ns.IsObjectLike() {
		t.Fatalf("namespace is not an object: %v", ns)
	}
	get := func(k string) value.Value { val, _ := v.getMember(ns.Ref(), k); return val }
	wantNumber(t, "ns.x", get("x"), 1) // named re-export
	wantNumber(t, "ns.a", get("a"), 1) // star re-export
	wantNumber(t, "ns.b", get("b"), 2) // star re-export
	wantNumber(t, "ns.own", get("own"), 5)
	// `export *` does not re-export the source's default.
	if d := get("default"); d != value.Undefined {
		t.Fatalf("ns.default = %v, want undefined (export * excludes default)", d)
	}
}

// TestModuleSelfReexport checks a self / circular re-export (`export { a as b } from './self'`): while
// the module is mid-evaluation the re-export reads its live binding rather than the not-yet-built
// namespace, so both the local export and the self re-export resolve.
func TestModuleSelfReexport(t *testing.T) {
	art := compileModuleArt(t, `export var a = 5; export { a as b } from './self';`)
	ns, v := runImport(t, `import('./self').then(function(n){ $report(n); });`,
		func(_, _ string) (*bytecode.Artifact, string, error) { return art, "selfpath", nil })
	if !ns.IsObjectLike() {
		t.Fatalf("namespace is not an object: %v", ns)
	}
	a, _ := v.getMember(ns.Ref(), "a")
	wantNumber(t, "ns.a", a, 5)
	b, _ := v.getMember(ns.Ref(), "b")
	wantNumber(t, "ns.b (self re-export)", b, 5)
}

// TestDynamicImportMemo checks a re-import of the same resolved path reuses the loaded module (the
// module body runs once): two imports of "mod" register exactly one extra module.
func TestDynamicImportMemo(t *testing.T) {
	art := compileModuleArt(t, `export default 1;`)
	m := mem.New(1<<20, 1<<16)
	v := loadVM(t, m, `import('mod'); import('mod'); import('mod');`)
	if err := v.InstallBuiltins(); err != nil {
		t.Fatalf("InstallBuiltins: %v", err)
	}
	v.SetImportResolver(func(_, spec string) (*bytecode.Artifact, string, error) { return art, spec, nil })
	if _, err := v.Run(); err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(v.moduleByPath) != 1 {
		t.Fatalf("moduleByPath has %d entries, want 1 (one distinct path)", len(v.moduleByPath))
	}
	if len(v.modules) != 2 {
		t.Fatalf("modules has %d entries, want 2 (main + one imported module)", len(v.modules))
	}
}

// TestDynamicImportErroredModuleStaysErrored checks the spec's [[EvaluationError]]: a module whose
// top-level threw is permanently errored, so a SECOND import of the same specifier rejects with the
// SAME value — it neither re-evaluates the body nor resolves with a namespace over the bindings the
// throw left behind. The module here exports a binding declared BEFORE the throw, so the buggy
// behaviour (a live half-built namespace) is distinguishable from a rejection.
func TestDynamicImportErroredModuleStaysErrored(t *testing.T) {
	art := compileModuleArt(t, `export const before = 1; $tick(); throw 'boom'; export const after = 2;`)
	evaluations := 0
	m := mem.New(1<<20, 1<<16)
	v := loadVM(t, m, `
		var log = [];
		function record(tag) { return function (e) { log.push(tag + ':' + e); }; }
		import('mod').then(record('resolve1'), record('reject1')).then(function () {
			return import('mod').then(record('resolve2'), record('reject2'));
		}).then(function () { $report(log.join('|')); });`)
	if err := v.InstallBuiltins(); err != nil {
		t.Fatalf("InstallBuiltins: %v", err)
	}
	v.SetImportResolver(func(_, spec string) (*bytecode.Artifact, string, error) { return art, spec, nil })
	var captured value.Value
	fn, err := v.DefineHostFunc(func(_ *VM, _ value.Value, args []value.Value) (value.Value, error) {
		captured = arg(args, 0)
		return value.Undefined, nil
	})
	if err != nil {
		t.Fatalf("DefineHostFunc: %v", err)
	}
	if err := v.DefineGlobal("$report", fn); err != nil {
		t.Fatalf("DefineGlobal: %v", err)
	}
	tick, err := v.DefineHostFunc(func(_ *VM, _ value.Value, _ []value.Value) (value.Value, error) {
		evaluations++
		return value.Undefined, nil
	})
	if err != nil {
		t.Fatalf("DefineHostFunc: %v", err)
	}
	if err := v.DefineGlobal("$tick", tick); err != nil {
		t.Fatalf("DefineGlobal: %v", err)
	}
	if _, err := v.Run(); err != nil {
		t.Fatalf("run: %v", err)
	}
	if got := v.toString(captured); got != "reject1:boom|reject2:boom" {
		t.Fatalf("import log = %q, want %q", got, "reject1:boom|reject2:boom")
	}
	// Evaluate() runs a module body at most once, errored or not.
	if evaluations != 1 {
		t.Fatalf("module body ran %d times, want 1", evaluations)
	}
}

// TestStaticImport covers static `import` declarations: a named import, a renamed import, a default
// import, a `* as ns` namespace import, and a side-effect-only import (which must still evaluate the
// module). The main module asserts via throw, so a clean Run means every binding resolved.
func TestStaticImport(t *testing.T) {
	dep := `export const a = 1; export const b = 2; export default 9; export let ran = false; ran = true;`
	runMain := func(mainSrc string) error {
		v := New(mem.New(1<<20, 1<<16))
		if err := v.InstallBuiltins(); err != nil {
			t.Fatalf("InstallBuiltins: %v", err)
		}
		v.SetImportResolver(func(_, spec string) (*bytecode.Artifact, string, error) {
			p, perr := parser.ParseModule("dep.js", dep)
			if perr != nil {
				return nil, "", perr
			}
			a, cerr := compiler.CompileModule(p)
			return a, "dep", cerr
		})
		p, perr := parser.ParseModule("main.js", mainSrc)
		if perr != nil {
			t.Fatalf("parse main %q: %v", mainSrc, perr)
		}
		art, cerr := compiler.CompileModule(p)
		if cerr != nil {
			t.Fatalf("compile main %q: %v", mainSrc, cerr)
		}
		if err := v.LoadByteCode(art); err != nil {
			t.Fatalf("load main %q: %v", mainSrc, err)
		}
		_, err := v.Run()
		return err
	}
	for _, src := range []string{
		`import { a, b } from 'dep'; if (a !== 1 || b !== 2) throw new Error("named: " + a + "," + b);`,
		`import { a as x, default as d } from 'dep'; if (x !== 1 || d !== 9) throw new Error("renamed: " + x + "," + d);`,
		`import d from 'dep'; if (d !== 9) throw new Error("default: " + d);`,
		`import * as ns from 'dep'; if (ns.a !== 1 || ns.default !== 9) throw new Error("ns: " + ns.a + "," + ns.default);`,
		`import d, { a } from 'dep'; if (d !== 9 || a !== 1) throw new Error("default+named: " + d + "," + a);`,
		`import 'dep';`, // side-effect only — must evaluate without error
		`import { a } from 'dep'; function use() { return a; } if (use() !== 1) throw new Error("closure over import");`,
	} {
		if err := runMain(src); err != nil {
			t.Errorf("static import should resolve: %q\n  got: %v", src, err)
		}
	}
}

// TestStaticImportConst checks an assignment to an imported binding is a TypeError (imports are
// immutable, const-like bindings).
func TestStaticImportConst(t *testing.T) {
	dep := `export const a = 1;`
	v := New(mem.New(1<<20, 1<<16))
	if err := v.InstallBuiltins(); err != nil {
		t.Fatalf("InstallBuiltins: %v", err)
	}
	v.SetImportResolver(func(_, _ string) (*bytecode.Artifact, string, error) {
		p, _ := parser.ParseModule("dep.js", dep)
		a, cerr := compiler.CompileModule(p)
		return a, "dep", cerr
	})
	p, perr := parser.ParseModule("main.js", `import { a } from 'dep'; a = 5;`)
	if perr != nil {
		t.Fatalf("parse: %v", perr)
	}
	art, cerr := compiler.CompileModule(p)
	if cerr != nil {
		t.Fatalf("compile: %v", cerr)
	}
	if err := v.LoadByteCode(art); err != nil {
		t.Fatalf("load: %v", err)
	}
	// Spec + V8: an import binding is an immutable binding, so an assignment to it throws a runtime
	// TypeError "Assignment to constant variable." (NOT a parse-time SyntaxError — a plain identifier's
	// AssignmentTargetType is always "simple", so there is no early error). The module compiles fine;
	// the throw fires when execution reaches the assignment.
	_, err := v.Run()
	var te *ThrownError
	if !errors.As(err, &te) {
		t.Fatalf("run: err = %v, want a *ThrownError (TypeError)", err)
	}
	name, _ := v.getMember(te.Value.Ref(), "name")
	if got := v.toString(name); got != "TypeError" {
		t.Fatalf("thrown error name = %q, want TypeError", got)
	}
	msg, _ := v.getMember(te.Value.Ref(), "message")
	if got := v.toString(msg); got != "Assignment to constant variable." {
		t.Fatalf("thrown message = %q, want %q", got, "Assignment to constant variable.")
	}
}
