//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// runGlobalProgram is runGetPropProgram with the collector optionally run at every safe point.
func runGlobalProgram(t *testing.T, p *bytecode.Artifact, native, stress bool) string {
	t.Helper()
	v := New(mem.New(1<<24, 1<<18), boolOpt(native)...)
	if err := v.LoadProgram(p); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	v.mem.SetGCStress(stress)
	defer v.mem.SetGCStress(false)
	r, err := v.Run()
	if err != nil {
		return "THROW: " + err.Error()
	}
	return v.ToString(value.Value(r))
}

// TestGlobalGetterCalls: a global read that names an accessor of the global object calls its getter
// in machine code, this the global object in sloppy and strict code alike, and gives what the
// bytecode tier gives as the binding is redefined (data to accessor and back, a new getter), deleted,
// read through typeof, or redefined by its own getter, and when the getter throws or recurses. After
// the first read caches the entry, a getter the call kernel can enter needs no handoff; a host getter
// or one that takes an argument count hands off every read. A redefinition or delete invalidates
// every cached global, so each costs a handoff of every global read after it.
func TestGlobalGetterCalls(t *testing.T) {
	for _, c := range []struct {
		name, src string
		handoffs  int
	}{
		{"getter", `var v = 0; Object.defineProperty(globalThis, "g", {configurable: true, get() { return v; }});
			function f() { return g; } var r = 0; for (var i = 0; i < 50; i++) { v = i; r += f(); } r`, 1},
		{"sloppy this", `Object.defineProperty(globalThis, "g", {configurable: true, get: function () { return this === globalThis; }});
			function f() { return g; } var r = 0; for (var i = 0; i < 50; i++) r += f() ? 1 : 0; r`, 1},
		{"strict this", `Object.defineProperty(globalThis, "g", {configurable: true, get: function () { "use strict"; return this === globalThis; }});
			function f() { "use strict"; return g; } var r = 0; for (var i = 0; i < 50; i++) r += f() ? 1 : 0; r`, 1},
		{"no getter", `Object.defineProperty(globalThis, "g", {configurable: true, set(x) {}});
			function f() { return g; } var r = []; for (var i = 0; i < 20; i++) r.push(f()); r.join()`, 1},
		{"typeof", `Object.defineProperty(globalThis, "g", {configurable: true, get() { return 1; }});
			function f() { return typeof g; } var r = []; for (var i = 0; i < 20; i++) r.push(f()); r.join()`, 1},
		{"accessor to data and back", `var v = 1; function f() { return g; } var r = [];
			Object.defineProperty(globalThis, "g", {configurable: true, writable: true, value: 0});
			for (var i = 0; i < 60; i++) {
				if (i == 20) Object.defineProperty(globalThis, "g", {configurable: true, get() { return "acc" + v; }});
				if (i == 40) Object.defineProperty(globalThis, "g", {configurable: true, writable: true, value: "data"});
				v = i; r.push(f());
			} r.join()`, 12},
		{"new getter", `function f() { return g; } var r = [];
			for (var i = 0; i < 40; i++) {
				if (i % 10 == 0) { var k = i; Object.defineProperty(globalThis, "g", {configurable: true, get() { return k; }}); }
				r.push(f());
			} r.join()`, 20},
		{"delete", `Object.defineProperty(globalThis, "g", {configurable: true, get() { return 1; }});
			function f() { try { return g; } catch (e) { return e.constructor.name; } } var r = [];
			for (var i = 0; i < 30; i++) { if (i == 15) delete globalThis.g; r.push(f()); } r.join()`, 18},
		{"assignment", `var v = 0; Object.defineProperty(globalThis, "g", {configurable: true, get() { return v; }, set(x) { v = x * 2; }});
			function f(i) { g = i; return g; } var r = 0; for (var i = 0; i < 30; i++) r += f(i); r`, 1},
		{"strict assignment without a setter", `Object.defineProperty(globalThis, "g", {configurable: true, get() { return 1; }});
			function f() { "use strict"; try { g = 2; return g; } catch (e) { return e.constructor.name; } } var r = [];
			for (var i = 0; i < 10; i++) r.push(f()); r.join()`, 1},
		{"throwing getter", `var n = 0; Object.defineProperty(globalThis, "g", {configurable: true, get() { throw new Error("boom " + n++); }});
			function f() { try { return g; } catch (e) { return e.message; } } var r = []; for (var i = 0; i < 20; i++) r.push(f()); r.join()`, 1},
		{"getter redefines itself", `var n = 0; function f() { return g; } var r = [];
			for (var i = 0; i < 30; i++) {
				if (i % 10 == 0) Object.defineProperty(globalThis, "g", {configurable: true, get() {
					Object.defineProperty(globalThis, "g", {configurable: true, writable: true, value: "data" + n++}); return "acc"; }});
				r.push(f());
			} r.join()`, 28},
		{"recursion", `var d = 0; Object.defineProperty(globalThis, "g", {configurable: true, get() { return d-- > 0 ? g + 1 : 0; }});
			function f(n) { d = n; return g; } var r = 0; for (var i = 0; i < 5; i++) r += f(300); r`, 1},
		{"stack through a getter", `Object.defineProperty(globalThis, "g", {configurable: true, get() { return new Error("e").stack.split("\n").slice(1, 3).join("|"); }});
			function f() { return g; } var r; for (var i = 0; i < 20; i++) r = f(); r`, 1},
		{"getter with arguments", `Object.defineProperty(globalThis, "g", {configurable: true, get() { return arguments.length; }});
			function f() { return g; } var r = 0; for (var i = 0; i < 10; i++) r += f(); r`, 10},
		{"host getter", `Object.defineProperty(globalThis, "g", {configurable: true, get: Object.prototype.valueOf});
			function f() { return g === globalThis; } var r = 0; for (var i = 0; i < 10; i++) r += f() ? 1 : 0; r`, 10},
		{"replaced getters collected", `function f() { return g; } var r = 0;
			for (var i = 0; i < 200; i++) {
				let o = {pad: [i, i + 1, i]}; Object.defineProperty(globalThis, "g", {configurable: true, get() { return o.pad[1]; }});
				r += f() + f();
			} r`, 1196},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, c.src)
			want := runGlobalProgram(t, p, false, false)
			for _, stress := range []bool{false, true} {
				n := 0
				ZZBaselineStepHook = func(op bytecode.Op) {
					if op == bytecode.OpGetGlobal {
						n++
					}
				}
				got := runGlobalProgram(t, p, true, stress)
				ZZBaselineStepHook = nil
				if got != want {
					t.Fatalf("stress %v: native %q, bytecode %q", stress, got, want)
				}
				// Past the reads of g, the program's first reads of Object, globalThis, f and Error.
				if n > c.handoffs+4 {
					t.Fatalf("stress %v: %d GETGLOBAL handoffs, want at most %d", stress, n, c.handoffs+4)
				}
			}
		})
	}
}

// TestUpvalueGetters: a getter whose code only returns an upvalue (get() { return v; }, node's
// accessors for process and Buffer) is answered with the upvalue's value and no frame, by a global
// read and a property read alike, with no handoff; one whose upvalue is still in its dead zone is
// called, and throws.
func TestUpvalueGetters(t *testing.T) {
	for _, c := range []struct {
		name, src string
		op        bytecode.Op
		handoffs  int
	}{
		{"global", `function mk(v) { return {get() { return v; }, set(x) { v = x; }}; } var p = mk(0);
			Object.defineProperty(globalThis, "g", {configurable: true, get: p.get, set: p.set});
			function f() { return g; } var r = 0; for (var i = 0; i < 50; i++) { g = i; r += f(); } r`, bytecode.OpGetGlobal, 5},
		{"property", `function mk(v) { return {get() { return v; }, set(x) { v = x; }}; } var p = mk(0); var o = {};
			Object.defineProperty(o, "x", {get: p.get});
			function f(o) { return o.x; } var r = 0; for (var i = 0; i < 50; i++) { p.set(i); r += f(o); } r`, bytecode.OpGetProp, 0},
		{"identity", `function mk(v) { return function () { return v; }; } var obj = {k: 1}; var o = {};
			Object.defineProperty(o, "x", {get: mk(obj)});
			function f(o) { return o.x; } var r = 0; for (var i = 0; i < 50; i++) r += f(o) === obj ? 1 : 0; r`, bytecode.OpGetProp, 0},
		{"dead zone", `function mk() { var o = {get x() { return v; }}; var r = [];
				for (var i = 0; i < 10; i++) { try { r.push(o.x); } catch (e) { r.push(e.name); } }
				let v = 5; r.push(o.x); return r.join(); } mk()`, bytecode.OpGetProp, 0},
		{"called as a function", `function mk(v) { return function () { return v; }; } var get = mk(3);
			function f() { return get(); } var r = 0; for (var i = 0; i < 50; i++) r += f(); r`, bytecode.OpCall, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, c.src)
			want := runGlobalProgram(t, p, false, false)
			for _, stress := range []bool{false, true} {
				n := 0
				ZZBaselineStepHook = func(op bytecode.Op) {
					if op == c.op {
						n++
					}
				}
				got := runGlobalProgram(t, p, true, stress)
				ZZBaselineStepHook = nil
				if got != want {
					t.Fatalf("stress %v: native %q, bytecode %q", stress, got, want)
				}
				if n > c.handoffs {
					t.Fatalf("stress %v: %d %s handoffs, want at most %d", stress, n, c.op, c.handoffs)
				}
			}
		})
	}
}

// TestGlobalGetterInSuspendables: a global getter read in a generator or an async function body,
// whose frame parks between reads, is called as it is from a plain function, a throwing one included.
func TestGlobalGetterInSuspendables(t *testing.T) {
	for _, src := range []string{
		`var v = 0; Object.defineProperty(globalThis, "g", {configurable: true, get() { return v++; }});
		function* gen() { for (var i = 0; i < 30; i++) yield g; } var r = 0; for (var x of gen()) r += x; r`,
		`function mk(v) { return function () { return v; }; } Object.defineProperty(globalThis, "g", {configurable: true, get: mk(7)});
		function* gen() { for (var i = 0; i < 30; i++) yield g; } var r = 0; for (var x of gen()) r += x; r`,
		`var log = []; Object.defineProperty(globalThis, "g", {configurable: true, get() { return log.length; }});
		async function f() { for (var i = 0; i < 20; i++) { await 0; log.push(g); } } f(); log.length`,
		`var n = 0; Object.defineProperty(globalThis, "g", {configurable: true, get() { if (n++ % 3 == 2) throw new Error("x" + n); return n; }});
		function* gen() { for (var i = 0; i < 30; i++) { try { yield g; } catch (e) { yield e.message; } } }
		var r = []; for (var x of gen()) r.push(x); r.join()`,
	} {
		p := compileProgram(t, src)
		want := runGlobalProgram(t, p, false, false)
		for _, stress := range []bool{false, true} {
			if got := runGlobalProgram(t, p, true, stress); got != want {
				t.Fatalf("stress %v: native %q, bytecode %q", stress, got, want)
			}
		}
	}
}
