//go:build amd64 || arm64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// Script top-level bindings in lowered code. A script-level `let`/`const`/`class` lives in the global
// lexical record and a `var`/function declaration is a property of the global object; lowered code
// reaches both through the module's gen-guarded global box cache (lowerGlobalPair, lowerGetGlobalLex,
// emitGlobalBoxStore), and a declared var's entry is seeded at load (vm.seedGlobalCache).
//
// Each row runs a main program and then, in the same VM, any further scripts through EvalScript (a
// separate Script sharing the global environment, as $262.evalScript does), on the bytecode tier,
// the native tier, and the native tier under collect-at-every-safepoint GC stress. Every tier must
// produce want, the spec answer.
//
// Ablations (each makes the rows named fail):
//   - boxStoreValue without the kind==Number check on a dynamic value (store bv.payload under
//     KindNumber regardless): ref_values_in_loop on the native tiers.
//   - emitGlobalBoxStore without the generation/writable guard (branch to hitBlk always):
//     var_writable_flip_*, accessor_setter_undeclared.
//   - lowerGlobalPair with an unguarded GlobalBoxConst read for a declared var:
//     var_over_configurable_deleted (native reads the stale box: "undefined").
//   - declStoreMode returning 0 for a var (a define initializer): var_init_* rows, on every tier.
//   - lowerSetGlobal storing a declared var's C=2 hoist into its box:
//     var_hoist_keeps_builtin (native: "undefined").
//
// emitGlobalBoxStore's TDZ check cannot be ablated by any row: no path caches a lexical box that is
// still in its dead zone (see its doc).
type topLevelRow struct {
	name    string
	scripts []string // scripts[0] is the main program; the rest run through EvalScript in order
	want    string   // the last script's completion value, stringified
	native  bool     // the main program must run on the native tier (a silent refusal would pass otherwise)
}

var topLevelRows = []topLevelRow{
	{name: "let_loop", native: true,
		scripts: []string{`let s = 0; for (let i = 0; i < 1000; i++) s += i & 1023; s`}, want: "499500"},
	{name: "var_loop", native: true,
		scripts: []string{`var s = 0; for (var i = 0; i < 1000; i++) s += i & 1023; s`}, want: "499500"},
	{name: "const_read_in_loop", native: true,
		scripts: []string{`const K = 3; let s = 0; for (let i = 0; i < 100; i++) s += K; s`}, want: "300"},
	{name: "class_and_function_decls", native: true,
		scripts: []string{`function f(x) { return x + 1 } class C { static g(x) { return x * 2 } }
			var s = 0; for (var i = 0; i < 100; i++) s = f(s) + C.g(0); s`}, want: "100"},
	{name: "write_only_var_in_loop", native: true,
		scripts: []string{`var w; for (var i = 0; i < 100; i++) w = i; w`}, want: "99"},
	{name: "ref_values_in_loop", native: true,
		scripts: []string{`let s = ""; var t = ""; let o = null; var b; var m = 0;
			for (let i = 0; i < 10; i++) { s += i; t = t + i; o = { v: i }; b = i > 5; m = (i % 2) ? "x" + i : i; }
			[s, t, o.v, b, m].join()`}, want: "0123456789,0123456789,9,true,x9"},

	// Several scripts sharing the global environment.
	{name: "second_script_reads_and_writes", native: true,
		scripts: []string{`let a = 1; const b = 2; var c = 3; 0`,
			`for (let i = 0; i < 100; i++) { a += b; c += a; } a + "," + c`}, want: "201,10203"},
	{name: "second_script_function_loops_over_first_bindings", native: true,
		scripts: []string{`let a = 0; var c = 0; 0`,
			`function step(i) { a += i; c = c + a; } for (let i = 0; i < 100; i++) step(i); a + "," + c + "," + globalThis.c`},
		want: "4950,166650,166650"},
	{name: "tdz_across_scripts", native: true,
		scripts: []string{`var r = []; function readZ() { try { return z } catch (e) { return e.name } }
			function bump() { z = z + 1 } 0`,
			`r.push(readZ()); try { bump() } catch (e) { r.push(e.name) } let z = 0;
			for (let i = 0; i < 100; i++) bump(); r.push(readZ()); r.join()`},
		want: "ReferenceError,ReferenceError,100"},
	{name: "lexical_shadows_global_property", native: true,
		scripts: []string{`globalThis.z = 1; function getZ() { return z } function setZ(v) { z = v }
			for (var i = 0; i < 50; i++) { setZ(i); getZ(); } 0`,
			`let z = 100; setZ(7); [getZ(), globalThis.z, z].join()`},
		want: "7,49,7"},
	{name: "const_assignment_throws", // the compiler throws statically; the main does not lower (OpThrowTypeError in a try)
		scripts: []string{`const K = 1; var r; try { for (var i = 0; i < 3; i++) K = i; } catch (e) { r = e.name } r + K`},
		want:    "TypeError1"},
	{name: "const_assignment_from_another_script", native: true,
		scripts: []string{`const K = 1; 0`,
			`function setK(v) { K = v } var r2 = "none"; for (var i = 0; i < 3; i++) { try { setK(i) } catch (e) { r2 = e.name } } r2 + K`},
		want: "TypeError1"},
	{name: "redeclaration_across_scripts", native: true,
		scripts: []string{`let a = 1; var v = 2; 0`,
			`var r = []; for (const src of ["let a = 3", "var a = 3", "let v = 3"]) { try { $evalScript(src) } catch (e) { r.push(e.name) } } r.join() + "," + a + "," + v`},
		want: "SyntaxError,SyntaxError,SyntaxError,1,2"},

	// The global object side of a var.
	{name: "var_updated_through_globalthis_mid_loop", native: true,
		scripts: []string{`var s = 0; function w() { globalThis.s = 1000 }
			for (var i = 0; i < 100; i++) { s += 1; if (i == 50) w(); }
			s + "," + globalThis.s + "," + Object.getOwnPropertyDescriptor(globalThis, "s").configurable`},
		want: "1049,1049,false"},
	{name: "let_is_not_a_global_property", native: true,
		scripts: []string{`let s = 0; for (let i = 0; i < 10; i++) s += i; [s, "s" in globalThis, globalThis.s].join()`},
		want:    "45,false,"},
	{name: "var_delete_is_false", native: true,
		scripts: []string{`var v = 1; var r1 = delete globalThis.v; for (var i = 0; i < 10; i++) v += 1; r1 + "," + v`},
		want:    "false,11"},
	{name: "eval_var_is_deletable", // a top-level direct eval keeps the main body on the bytecode tier
		scripts: []string{`eval("var ev = 1"); for (var i = 0; i < 10; i++) ev += 1;
			var d = delete globalThis.ev; var r; try { ev } catch (e) { r = e.name } d + "," + r`},
		want: "true,ReferenceError"},
	{name: "var_over_configurable_deleted", native: true,
		scripts: []string{`var Array; delete globalThis.Array; var r; try { r = String(Array) } catch (e) { r = e.name } r`},
		want:    "ReferenceError"},
	{name: "var_over_configurable_deleted_then_assigned", native: true,
		scripts: []string{`var Array; delete globalThis.Array; for (var i = 0; i < 5; i++) Array = i;
			Array + "," + Object.getOwnPropertyDescriptor(globalThis, "Array").configurable`},
		want: "4,true"},
	{name: "var_hoist_keeps_builtin", native: true,
		scripts: []string{`var Array; var parseInt; var NaN; typeof Array + typeof parseInt + String(NaN)`},
		want:    "functionfunctionNaN"},
	{name: "var_writable_flip_mid_loop", native: true,
		scripts: []string{`var s = 0; for (var i = 0; i < 100; i++) { s += 1; if (i == 9) Object.defineProperty(globalThis, "s", { writable: false }); } s`},
		want:    "10"},
	{name: "var_writable_flip_strict", native: true,
		scripts: []string{`"use strict"; var s = 0; var r = "none";
			try { for (var i = 0; i < 100; i++) { s += 1; if (i == 9) Object.defineProperty(globalThis, "s", { writable: false }); } } catch (e) { r = e.name } r + s`},
		want: "TypeError10"},
	{name: "var_writable_flip_constant_store", native: true,
		scripts: []string{`var s = 0; for (var i = 0; i < 20; i++) { if (i == 9) Object.defineProperty(globalThis, "s", { writable: false }); if (i < 9) s = 1; else s = 2; } s`},
		want:    "1"},
	{name: "var_writable_flip_constant_store_strict", native: true,
		scripts: []string{`"use strict"; var s = 0; var r = "none";
			try { for (var i = 0; i < 20; i++) { if (i == 9) Object.defineProperty(globalThis, "s", { writable: false }); if (i < 9) s = 1; else s = 2; } } catch (e) { r = e.name + i } r + s`},
		want: "TypeError91"},
	{name: "var_accessor_redefine_refused", native: true,
		scripts: []string{`var q = 1; var r; try { Object.defineProperty(globalThis, "q", { get() { return 5 } }) } catch (e) { r = e.name }
			for (var i = 0; i < 3; i++) q += 1; r + q`},
		want: "TypeError4"},
	{name: "accessor_getter_undeclared", native: true,
		scripts: []string{`var n = 0; Object.defineProperty(globalThis, "g", { get() { n++; return 2 }, configurable: true });
			var s = 0; for (var i = 0; i < 100; i++) s += g; s + "," + n`},
		want: "200,100"},
	{name: "accessor_setter_undeclared", native: true,
		scripts: []string{`var log = 0; Object.defineProperty(globalThis, "h", { set(v) { log += v }, get() { return -1 }, configurable: true });
			for (var i = 0; i < 10; i++) h = i; log + "," + h`},
		want: "45,-1"},
	{name: "accessor_becomes_data_mid_loop", native: true,
		scripts: []string{`var calls = 0; globalThis.k = 1;
			function flip() { Object.defineProperty(globalThis, "k", { get() { calls++; return 10 }, set(v) {}, configurable: true }) }
			var s = 0; for (var i = 0; i < 20; i++) { k = i; s += k; if (i == 9) flip(); } s + "," + calls`},
		want: "145,10"},

	// with / eval in the main program: these may not lower, but must stay right.
	{name: "with_shadows_var",
		scripts: []string{`var s = 0; var o = { s: 100 }; with (o) { for (var i = 0; i < 10; i++) s += 1; } s + "," + o.s + "," + i`},
		want:    "0,110,10"},
	{name: "eval_writes_var_mid_loop",
		scripts: []string{`var s = 0; for (var i = 0; i < 10; i++) { s += 1; if (i == 4) eval("s = 100"); } s`},
		want:    "105"},
	{name: "eval_creates_var",
		scripts: []string{`for (var i = 0; i < 3; i++) eval("var t = " + i); t`}, want: "2"},

	// Strict and sloppy implicit globals.
	{name: "sloppy_implicit_global", native: true,
		scripts: []string{`for (var i = 0; i < 10; i++) imp = i; imp + "," + Object.getOwnPropertyDescriptor(globalThis, "imp").configurable`},
		want:    "9,true"},
	{name: "strict_unresolvable_assignment", native: true,
		scripts: []string{`"use strict"; var r; try { for (var i = 0; i < 10; i++) undeclared1 = i; } catch (e) { r = e.name } r`},
		want:    "ReferenceError"},

	// A var initializer is PutValue (VariableDeclaration evaluation), not a define.
	{name: "var_init_nan_unchanged", native: true,
		scripts: []string{`var NaN = 5; var undefined = 1; String(NaN) + typeof undefined`}, want: "NaNundefined"},
	{name: "var_init_strict_non_writable", native: true,
		scripts: []string{`"use strict"; var r = "none"; try { var NaN = 5; } catch (e) { r = e.name } r`}, want: "TypeError"},
	{name: "var_init_keeps_builtin_attributes", native: true,
		scripts: []string{`var Array = 5; JSON.stringify(Object.getOwnPropertyDescriptor(globalThis, "Array"))`},
		want:    `{"value":5,"writable":true,"enumerable":false,"configurable":true}`},
	{name: "var_init_runs_setter", native: true,
		scripts: []string{`Object.defineProperty(globalThis, "acc", { get() { return 1 }, set(v) { globalThis.seen = v }, configurable: true }); 0`,
			`var acc = 7; seen + "," + acc`},
		want: "7,1"},
	{name: "var_init_heads", // a top-level for-in does not lower (its handler spill)
		scripts: []string{`for (var k in { a: 1, b: 2 }); for (var x of [1, 2, 3]); [k, x].join()`},
		want:    "b,3"},
	{name: "var_init_pattern_and_loop_body", native: true,
		scripts: []string{`var { p, q } = { p: 1, q: 2 }; for (var j = 0; j < 100; j++) { var t = j * 2; } [p + q, t].join()`},
		want:    "3,198"},
}

func TestTopLevelBindings(t *testing.T) {
	tiers := []struct {
		name   string
		opts   []Option
		stress bool
	}{
		{"bytecode", nil, false},
		{"native", []Option{WithNative()}, false},
		{"native+gcstress", []Option{WithNative()}, true},
	}
	for _, row := range topLevelRows {
		for _, tier := range tiers {
			got, ranNative := runTopLevelRow(t, row, tier.opts, tier.stress)
			if got != row.want {
				t.Errorf("%s/%s = %q, want %q", row.name, tier.name, got, row.want)
			}
			if tier.opts != nil && row.native && !ranNative {
				t.Errorf("%s/%s: the main program did not run natively", row.name, tier.name)
			}
		}
	}
}

// runTopLevelRow runs row's scripts in one VM and returns the last completion value as a string (or
// "throw: <error>" if a script threw out) and whether the main program ran natively.
func runTopLevelRow(t *testing.T, row topLevelRow, opts []Option, stress bool) (string, bool) {
	t.Helper()
	p := compileProgram(t, row.scripts[0])
	m := mem.New(1<<26, 1<<20)
	v := New(m, opts...)
	if err := v.LoadProgram(p); err != nil {
		t.Fatalf("%s: LoadProgram: %v", row.name, err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatalf("%s: InstallBuiltins: %v", row.name, err)
	}
	// $evalScript(src) lets a row run a further Script from inside JS (a redeclaration's SyntaxError
	// is then catchable).
	evalFn, err := v.DefineHostFunc(func(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
		return vm.EvalScript(vm.ToString(args[0]))
	})
	if err == nil {
		err = v.DefineGlobal("$evalScript", evalFn)
	}
	if err != nil {
		t.Fatalf("%s: define $evalScript: %v", row.name, err)
	}
	m.SetGCStress(stress)
	res, err := v.Run()
	ranNative := v.lastRanNative
	for _, src := range row.scripts[1:] {
		if err != nil {
			break
		}
		res, err = v.EvalScript(src)
	}
	if err != nil {
		return "throw: " + err.Error(), ranNative
	}
	return v.ToString(res), ranNative
}
