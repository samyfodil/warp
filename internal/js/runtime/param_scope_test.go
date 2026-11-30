package runtime

import (
	"errors"
	"testing"

	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
)

// Parameter-scope semantics of FunctionDeclarationInstantiation (ECMA-262 10.2.11). Four mechanisms
// meet here, all of them about the parameter Environment Record being a scope of its own:
//
//   - step 28: with parameter expressions the BODY gets a fresh variable environment, so a body `var`
//     (or function declaration) that shadows a parameter is a DISTINCT binding seeded with a copy of
//     the parameter's value — a closure built in a default keeps seeing the parameter
//     (compiler.declareBodyVarShadow + the switch in compileFunc after the parameter entry code);
//   - steps 17-22: `arguments` and `this` are bound BEFORE the formals are destructured, so a closure
//     built in a default captures the real ones (compileFunc pre-boxes every parameter-scope binding,
//     not just the formals' BoundNames; paramsContainArrow reserves the synthetic `this`);
//   - step 21.b + 9.1.1.1.5/9.1.1.1.6: every parameter binding is created UNINITIALIZED and leaves the
//     dead zone one at a time, so a self- or forward-reference throws a ReferenceError on READ and on
//     WRITE, for pattern-bound names as much as for simple ones (funcCompiler.paramTDZ);
//   - 19.2.1.1: a direct eval in a default resolves through the parameter env, whose slots alias
//     the parameter boxes (compiler.enterParamEnv), and `arguments` exists for any direct eval to
//     resolve at all even when nothing in the source text names it.
//
// Every want was checked against node 23.11 AND bun 1.3.13. They agree on all of them except two rows,
// each flagged where it sits: the GENERATOR shadow rows (here and in TestParamScopeAsync), where bun
// answers "99,99," — it lets the body's `var a = 99` reach the default's closure, i.e. exactly the bug
// being fixed, so warp follows node and the spec; and the `eval("var arguments")` row, where node
// answers "no" and bun, test262 and the spec all say SyntaxError.
//
// ABLATION. Revert the production files (internal/compiler/{compiler,closure,super_scan,using,
// blockscope,arguments}.go, internal/js/runtime/env.go, internal/bytecode/bytecode.go) to the merge base and
// this test fails on the shadow rows ("99, want 1"), the arguments/this-in-default rows ("undefined,
// want 1"), the dead-zone rows ("no, want ReferenceError"), and the eval rows (ReferenceError /
// "object") — 38 rows per tier plus all 5 of TestParamScopeAsync's.
//
// NEGATIVE ROWS pin what must NOT change: a parameter written from the BODY still writes the one
// binding a default's closure sees; a body `var` with no initializer does not clobber the parameter's
// value; `arguments` still tracks the parameter through a mapped-arguments alias; a default that
// forward-references a parameter still throws; and a function without parameter expressions keeps the
// single-binding behaviour (`function f(a){ var a = 99 }`).
func TestParamScope(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want string
	}{
		// ── FDI step 28: the body's var environment is distinct from the parameter one ──
		{"body var shadowing param does not reach the default's closure",
			`function f(a, b = () => a) { var a = 99; return b(); } String(f(1))`, "1"},
		{"the body still sees its own copy",
			`function f(a, b = () => a) { var a = 99; return b() + "|" + a; } String(f(1))`, "1|99"},
		{"body var with no initializer keeps the copied parameter value",
			`function f(a, b = () => a) { var a; return b() + "|" + a; } String(f(1))`, "1|1"},
		{"a body function declaration's shadow starts undefined, not a copy",
			`function f(a, b = () => a) { function a(){} return typeof b() + ":" + typeof a; } String(f(1))`, "number:function"},
		{"the shadow does not corrupt an object captured by a later default",
			`function memo(fn, cache = new Map(), get = (k) => cache.get(k)) { var cache = null; return String(get("k")); } memo(0)`, "undefined"},
		{"a destructured parameter's leaf is shadowed the same way",
			`function f([a] = [3], b = () => a) { var a = 99; return b() + "|" + a; } String(f())`, "3|99"},
		{"a var pattern leaf shadows a parameter too",
			`function f(a, b = () => a) { var [a] = [99]; return b() + "|" + a; } String(f(1))`, "1|99"},
		{"the rest binding is shadowed too",
			`function f(a = 1, ...r) { var r = 9; return String(r); } f()`, "9"},
		{"a for-head var shadows a parameter",
			`function f(a, b = () => a) { for (var a = 99; false;) {} return b() + "|" + a; } String(f(1))`, "1|99"},
		{"nested function scope, same shape",
			`function outer() { function f(a, b = () => a) { var a = 99; return b(); } return f(1); } String(outer())`, "1"},
		{"generator: the shadow survives the park at OpGenStart",
			`function* g(a, b = () => a) { var a = 99; yield b(); yield a; }
			 var it = g(1), out = ""; for (var i = 0; i < 3; i++) { var s = it.next(); if (s.done) break; out += s.value + ","; } out`, "1,99,"},

		// ── FDI steps 17-22: `arguments` / `this` are bound before the formals ──
		{"a default's arrow captures the real arguments object",
			`function f(a, b = () => arguments[0]) { return b(); } String(f(1))`, "1"},
		{"and it is the SAME object the body sees",
			`function f(a, b = () => arguments) { return b() === arguments; } String(f(1))`, "true"},
		{"it is a genuine Arguments exotic object",
			`function f(a, b = () => Object.prototype.toString.call(arguments) + ":" + arguments.length) { return b(); } String(f(1))`, "[object Arguments]:1"},
		{"a default's arrow captures the function's `this`",
			`function f(a, b = () => this.v) { return b(); } String(f.call({v:7}, 1))`, "7"},
		{"a default's arrow captures new.target",
			`function F(a, b = () => new.target === F) { this.r = b(); } String(new F(1).r) + ":" + String(F(1))`, "true:undefined"},
		{"a default's arrow can call super()",
			`class B { constructor(){ this.k = 1 } }
			 class D extends B { constructor(a, b = () => { super() }) { b(); this.k += 1 } }
			 String(new D(1).k)`, "2"},
		{"a default's arrow captures the rest binding",
			`function f(a = () => r.join("-"), ...r) { return a(); } String(f(undefined, 2, 3))`, "2-3"},
		{"a default's arrow captures the function expression's own name",
			`var f = function fact(n, k = () => fact) { return n <= 1 ? 1 : n * k()(n - 1) }; String(f(5))`, "120"},

		// ── FDI step 21.b: the parameter temporal dead zone, on reads AND writes ──
		{"writing a parameter from its own default throws",
			`var r; try { (function (a = (a = 5)) {})(); r = "no" } catch (e) { r = e.constructor.name } r`, "ReferenceError"},
		{"writing a LATER parameter from an earlier default throws",
			`var r; try { (function (a = (b = 5), b) {})(); r = "no" } catch (e) { r = e.constructor.name } r`, "ReferenceError"},
		{"writing a pattern leaf still in its dead zone throws",
			`var r; try { (function ([a] = [(a = 3)]) {})(); r = "no" } catch (e) { r = e.constructor.name } r`, "ReferenceError"},
		{"reading a pattern leaf from its own default throws",
			`var r; try { (function ({a = a} = {}) {})(); r = "no" } catch (e) { r = e.constructor.name } r`, "ReferenceError"},
		{"reading a pattern leaf from the pattern's own default throws",
			`var r; try { (function ([a] = [a]) {})(); r = "no" } catch (e) { r = e.constructor.name } r`, "ReferenceError"},
		{"reading a pattern leaf from an object pattern's default throws",
			`var r; try { (function ({a} = {b: a}) {})(); r = "no" } catch (e) { r = e.constructor.name } r`, "ReferenceError"},
		{"a forward reference to a later simple parameter still throws",
			`var r; try { (function (a = b, b = 2) {})(); r = "no" } catch (e) { r = e.constructor.name } r`, "ReferenceError"},
		{"an EARLIER parameter is out of the dead zone",
			`function f(a = 2, b = a * 3) { return a + "-" + b } String(f())`, "2-6"},
		{"an earlier LEAF of the same pattern is out of the dead zone",
			`function f([a = 1, b = a], c = 0) { return a + "-" + b + "-" + c } String(f([]))`, "1-1-0"},
		{"an earlier object-pattern leaf is out of the dead zone",
			`function f({a = 1, b = a + 1} = {}) { return a + "-" + b } String(f())`, "1-2"},

		// ── 19.2.1.1: a direct eval resolves through the parameter env ──
		{"a direct eval in a default reads the parameter, not a stand-in",
			`function f(a, b = eval("a")) { return typeof b + ":" + b; } String(f(1))`, "number:1"},
		{"arithmetic through the same path",
			`function f(a, b = eval("a + 1"), c = eval("a === 1")) { return b + ":" + c } String(f(1))`, "2:true"},
		{"a pattern parameter resolves in the eval too",
			`function f({a}, b = eval("a")) { return b; } String(f({a:3}))`, "3"},
		{"a direct eval in a default sees the arguments object",
			`function f(a, b = eval("arguments.length")) { return b; } String(f(1))`, "1"},
		{"a sloppy eval var in a default hoists to the function env, not the param env",
			`function f(a, b = eval("var q = a + 1; q")) { return b + ":" + typeof q } String(f(1))`, "2:number"},
		{"an eval var in a default that collides with a parameter is a SyntaxError",
			`function f(a, b = eval("var a = 5; a")) { return b + ":" + a } String(f(1))`, "ERR:SyntaxError"},
		{"a BODY eval sees the body's shadow while the default's closure keeps the parameter",
			`function f(a, b = () => a) { var a = 99; return eval("a") + "|" + b() } String(f(1))`, "99|1"},
		{"a body `let arguments` is a binding distinct from the param-scope object",
			`function f(p = () => typeof arguments) { let arguments = 5; return p() + ":" + arguments } String(f())`, "object:5"},
		{"an eval `var arguments` in a default collides with the param-scope object",
			// The one row where node 23.11 is the outlier: it answers "no". bun 1.3.13 throws, and so do the
			// 30 test/language/eval-code/direct/*-fn-body-cntns-arguments-lex-bind-declare-arguments*.js files
			// (`assert.throws(SyntaxError, f)`) — EvalDeclarationInstantiation's conflict walk reaches the
			// parameter environment, which binds `arguments` whenever the function has parameter expressions.
			// Those 30 files are also the regression this row guards: materializing the arguments object for
			// every env-mode function made the body's `let arguments` collide and bailed the whole compile.
			`function f(p = eval("var arguments")) { let arguments }
			 var r; try { f(); r = "no" } catch (e) { r = e.constructor.name } r`, "SyntaxError"},

		// ── FDI steps 17-22 again: `arguments` exists for a direct eval that names it ──
		{"a direct eval reaches arguments the body never mentions",
			`function f() { return eval("arguments.length"); } String(f(1,2,3))`, "3"},
		{"typeof through the same eval",
			`function f() { return eval("typeof arguments"); } String(f(1))`, "object"},
		{"strict code too",
			`function f(a) { "use strict"; return eval("arguments[0] + a"); } String(f(5))`, "10"},
		{"through a nested arrow's eval",
			`function f() { return (() => eval("arguments.length"))(); } String(f(1,2))`, "2"},
		{"in a method",
			`var C = class { m() { return eval("arguments.length") } }; String(new C().m(1,2,3))`, "3"},
		{"an arrow's parameter default owns the eval",
			`function f() { return ((x = eval("arguments.length")) => x)(); } String(f(1,2))`, "2"},

		// ── the ELISION is preserved: a function an eval cannot reach still runs normally ──
		// TestParamScopeArgumentsElision is the one that pins the absence of the allocation; these rows
		// pin that eliding it did not change any answer.
		{"a plain function under a dead eval still computes",
			`function outer() { if (false) { eval("") } function inner(a, b) { return a + b } return inner(1, 2) } String(outer())`, "3"},
		{"a plain function under a dead eval still sees its own arguments when it names them",
			`function outer() { if (false) { eval("") } function inner() { return arguments.length } return inner(1, 2, 3) } String(outer())`, "3"},
		{"a nested function's own eval reads its own arguments, not the outer one's",
			`function outer() { return (() => { function g() { return eval("arguments.length") } return g(1) })() } String(outer(1,2,3))`, "1"},
		{"the same across a parameter-expression outer, whose param env binds `arguments` too",
			`function outer(a, b = 1) { function g() { return eval("arguments.length") } return g(7,8) } String(outer(1))`, "2"},
		{"a `with`-nested function's eval reads its own arguments and its own parameter",
			`function outer(o) { with (o) { function inner(a) { return eval("arguments.length + a") } return inner(3) } } String(outer({}))`, "4"},

		// ── NEGATIVE: the single-binding behaviour without parameter expressions ──
		{"no parameter expressions: body var and param are ONE binding",
			`function f(a) { var a = 99; return a; } String(f(1))`, "99"},
		{"no parameter expressions: a bare `var a` does not reset the parameter",
			`function f(a) { var a; return a; } String(f(1))`, "1"},
		{"no parameter expressions: mapped arguments still alias the parameter",
			`function f(a) { a = 2; return String(arguments[0]) } f(1)`, "2"},
		{"no parameter expressions: a sloppy eval write is still visible through arguments",
			`function f(a) { eval("a = 2"); return String(arguments[0]) } f(1)`, "2"},
		{"a parameter expression alone does not make the body's `arguments` a shadow",
			`function f(p = 1) { let args = typeof arguments; return args } String(f())`, "object"},
		{"a body write to a parameter is still seen by a default's closure",
			`function f(a, b = () => a) { a = 99; return b() + "|" + a } String(f(1))`, "99|99"},
		{"a default's closure writing the parameter is still seen by the body",
			`function f(a, b = () => { a = 7 }) { b(); return a } String(f(1))`, "7"},
		{"a body `var` of an unrelated name is untouched by the shadow machinery",
			`function f(a, b = () => a) { let c = 1; var a = 99; return b() + "|" + a + "|" + c } String(f(1))`, "1|99|1"},
		{"a default that only READS a parameter is unchanged",
			`function f(a = 1) { var a = 2; return a } String(f())`, "2"},
		{"Annex-B B.3.2 is still suppressed by a formal of the same name",
			`function f(a = 1) { { function a(){} } return typeof a } String(f(2))`, "number"},
		{"Annex-B B.3.2 is suppressed by a DESTRUCTURED formal of the same name",
			`function f([a]) { { function a(){} } return typeof a } String(f([2]))`, "number"},
	}
	for _, tier := range []struct {
		name string
		opts []Option
	}{{"bytecode", nil}, {"native", []Option{WithNative()}}} {
		t.Run(tier.name, func(t *testing.T) {
			for _, c := range cases {
				t.Run(c.name, func(t *testing.T) {
					if got := runParamScope(t, c.src, tier.opts); got != c.want {
						t.Errorf("%s\n got %q\nwant %q", c.src, got, c.want)
					}
				})
			}
		})
	}
}

// TestParamScopeAsync is TestParamScope's async half: an async function's parameter instantiation runs
// eagerly at the call (before the frame parks), so the same bindings must behave the same way — but the
// result only exists after the microtask queue drains, which vm.Run does before it returns. Each case
// records into a global the assertion reads back.
func TestParamScopeAsync(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want string
	}{
		{"async: body var shadowing a param does not reach the default's closure",
			`var out = "?"; async function f(a, b = () => a) { var a = 99; return b() + "|" + a }
			 f(1).then(function (v) { out = String(v) })`, "1|99"},
		{"async: a default's arrow captures the arguments object",
			`var out = "?"; async function f(a, b = () => arguments[0]) { return b() }
			 f(7).then(function (v) { out = String(v) })`, "7"},
		{"async: a default's arrow captures `this`",
			`var out = "?"; async function f(a, b = () => this.v) { return b() }
			 f.call({v:4}, 1).then(function (v) { out = String(v) })`, "4"},
		{"async: a parameter dead-zone write rejects rather than throwing at the call",
			`var out = "?"; async function f(a = (a = 5)) { return 1 }
			 f().then(function () { out = "no" }, function (e) { out = e.constructor.name })`, "ReferenceError"},
		{"async generator: the shadow survives the park",
			`var out = "?"; async function* g(a, b = () => a) { var a = 99; yield b(); yield a }
			 (async function () { var it = g(1), s = "";
			    for (var i = 0; i < 3; i++) { var r = await it.next(); if (r.done) break; s += r.value + "," }
			    out = s })()`, "1,99,"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := runWithBuiltins(t, c.src, "out"); got != c.want {
				t.Errorf("%s\n got %q\nwant %q", c.src, got, c.want)
			}
		})
	}
}

// TestParamScopeArgumentsElision is the REGRESSION guard for the cost of the rule above. `arguments`
// has to be materialized for a function a direct eval can observe it from, because the eval's source is
// not in this AST — keying that rule on fc.envMode() is wrong: env mode is a far coarser
// set than "an eval can see this function's arguments": computeEnvRoles marks every DESCENDANT of an
// eval owner, every ANCESTOR of one, and every function lexically under a `with`. An ordinary function
// that merely sat somewhere under a dead `eval` therefore allocated an arguments object on every call
// that no code could reach, invisible to every behavioural
// row above, since over-materializing is spec-legal and changes no answer.
//
// So the assertion is on the ARTIFACT, not on a result: FuncProto.UsesArguments is exactly the flag the
// call paths read to decide whether to build the object (vm.Call / opCall / [[Construct]] / the
// generator paths all gate on it), so `false` here IS "this call allocates nothing".
//
// It pins BOTH directions, and each direction has its own ablation over internal/compiler/{arguments,
// compiler}.go. Reverted to the envMode() cut, all five `false` rows fail ("UsesArguments = true, want
// false") — the over-materialization is back. Reverted to the MERGE BASE, all eight `true` rows fail
// ("UsesArguments = false, want true") — the direct-eval fix is gone. Neither ablation touches a row of
// the other's, so no row is passing by accident.
func TestParamScopeArgumentsElision(t *testing.T) {
	cases := []struct {
		name string
		src  string
		fn   string
		want bool // FuncProto.UsesArguments
	}{
		// MUST NOT allocate: no direct eval can name this function's `arguments`.
		{"a sibling of a dead eval",
			`function outer() { if (false) { eval("") } function inner(a, b) { return a + b } return inner }`, "inner", false},
		{"the eval owner itself still does",
			`function outer() { if (false) { eval("") } function inner(a, b) { return a + b } return inner }`, "outer", true},
		{"a grandchild of an eval owner",
			`function outer() { eval(""); function mid() { function inner(a) { return a } return inner } return mid }`, "inner", false},
		{"an ANCESTOR of an eval owner",
			`function outer() { function inner() { return eval("1") } return inner }`, "outer", false},
		{"...whose eval-owning child does",
			`function outer() { function inner() { return eval("1") } return inner }`, "inner", true},
		{"a function under a `with`",
			`function outer(o) { with (o) { function inner(a) { return a } } return inner }`, "inner", false},
		{"a nested function inside an arrow inside an eval owner",
			`function outer() { eval(""); return () => { function inner(a) { return a } return inner } }`, "inner", false},

		// MUST allocate: a direct eval CAN name this function's `arguments`.
		{"its own body owns the eval",
			`function inner() { return eval("arguments.length") }`, "inner", true},
		{"a parameter default owns the eval",
			`function inner(a, b = eval("a")) { return b }`, "inner", true},
		{"a nested arrow owns the eval",
			`function inner() { return (() => eval("arguments.length"))() }`, "inner", true},
		{"a doubly nested arrow owns the eval",
			`function inner() { return (() => () => eval("arguments.length"))()() }`, "inner", true},
		{"a nested arrow's PARAMETER DEFAULT owns the eval",
			`function inner() { return ((x = eval("arguments.length")) => x)() }`, "inner", true},
		{"a class computed key owns the eval — it evaluates in this scope",
			`function inner() { var C = class { [eval("'k'")]() {} }; return C }`, "inner", true},
		{"naming `arguments` outright, with no eval anywhere",
			`function inner(a) { return arguments.length }`, "inner", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			prog, err := parser.Parse("test.js", c.src)
			if err != nil {
				t.Fatalf("parse(%q): %v", c.src, err)
			}
			art, err := compiler.Compile(prog)
			if err != nil {
				t.Fatalf("compile(%q): %v", c.src, err)
			}
			found := false
			for i := range art.Funcs {
				if art.Funcs[i].Name != c.fn {
					continue
				}
				found = true
				if got := art.Funcs[i].UsesArguments; got != c.want {
					t.Errorf("%s\n%s: UsesArguments = %v, want %v", c.src, c.fn, got, c.want)
				}
			}
			if !found {
				t.Fatalf("%s\nno FuncProto named %q in the artifact", c.src, c.fn)
			}
		})
	}
}

// runParamScope compiles and runs src on a fresh VM at the given tier and returns ToString of the
// completion value, or "ERR:<constructor name>" for an uncaught throw — the same normalisation the
// node/bun differential harness uses, so a row can be pasted straight into either.
func runParamScope(t *testing.T, src string, opts []Option) string {
	t.Helper()
	prog, err := parser.Parse("test.js", src)
	if err != nil {
		t.Fatalf("parse(%q): %v", src, err)
	}
	art, err := compiler.Compile(prog)
	if err != nil {
		t.Fatalf("compile(%q): %v", src, err)
	}
	v := New(mem.New(8<<20, 1<<17), opts...)
	if err := v.LoadByteCode(art); err != nil {
		t.Fatalf("load(%q): %v", src, err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatalf("builtins: %v", err)
	}
	got, err := v.Run()
	if err != nil {
		var te *ThrownError
		if errors.As(err, &te) {
			ctor, gerr := v.GetProperty(te.Value, "constructor")
			if gerr == nil {
				if name, nerr := v.GetProperty(ctor, "name"); nerr == nil {
					return "ERR:" + v.ToString(name)
				}
			}
			return "ERR:?"
		}
		t.Fatalf("run(%q): %v", src, err)
	}
	return v.ToString(got)
}
