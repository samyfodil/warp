//go:build arm64 || amd64

package runtime

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// forwardIC is node's contextify getter over a sandbox object, declared as a ForwardingInterceptor:
// the sandbox's property, else the realm's own global's, the sandbox reading as the global. Every
// other operation declines, so stores and declarations land on the realm's own global.
type forwardIC struct {
	vm *VM
	sb value.Value
}

func (c *forwardIC) Forward(global value.Value) value.Value { return c.sb }

func (c *forwardIC) Get(global, key value.Value) (value.Value, bool, error) {
	v, found, err := c.vm.RealGet(c.sb, key)
	if err != nil {
		return value.Undefined, false, err
	}
	if !found {
		if v, found, err = c.vm.RealGet(global, key); err != nil || !found {
			return value.Undefined, false, err
		}
	}
	if v == c.sb {
		v = global
	}
	return v, true, nil
}

func (c *forwardIC) Set(global, key, v value.Value, contextual, throwOnError bool) (bool, error) {
	return false, nil
}

func (c *forwardIC) Query(global, key value.Value) (uint32, bool, error) { return 0, false, nil }

func (c *forwardIC) Delete(global, key value.Value) (bool, bool, error) { return false, false, nil }

func (c *forwardIC) Define(global, key, desc value.Value) (bool, error) { return false, nil }

func (c *forwardIC) Descriptor(global, key value.Value) (value.Value, bool, error) {
	return value.Undefined, false, nil
}

func (c *forwardIC) Keys(global value.Value) ([]value.Value, error) { return nil, nil }

// forwardSteps are the TestForwardedGlobals script: each runs in the main realm ("main") or in a
// context over sb ("ctx") or over sb2 ("ctx2"); a ctx step's result is part of the output.
var forwardSteps = [][2]string{
	{"ctx", `var loop = function (f) { let o; for (let i = 0; i < 200; i++) o = f(); return o; };
		var readA = function () { let o; for (let i = 0; i < 200; i++) o = a; return o; }; readA()`},
	{"main", `sb.a = 2`},
	{"ctx", `readA()`},
	{"main", `Object.defineProperty(sb, "a", { get() { return this === sb; }, configurable: true })`},
	{"ctx", `readA()`},
	{"main", `Object.defineProperty(sb, "a", { value: "data", writable: false, configurable: true })`},
	{"ctx", `readA()`},
	{"main", `delete sb.a`},
	{"ctx", `try { readA() } catch (e) { e.name }`},
	{"ctx", `var readMap = function () { let o; for (let i = 0; i < 200; i++) o = Map; return typeof o === "function" ? o.name : o; }; readMap()`},
	{"main", `sb.Map = "shadow"`},
	{"ctx", `readMap()`},
	{"main", `delete sb.Map`},
	{"ctx", `readMap()`},
	{"main", `Object.prototype.Map = "objectPrototype"`},
	{"ctx", `readMap()`},
	{"main", `delete Object.prototype.Map`},
	{"ctx", `readMap()`},
	{"main", `Object.setPrototypeOf(sb, { Map: "newProto" })`},
	{"ctx", `readMap()`},
	{"main", `Object.getPrototypeOf(sb).Set = "protoSet"`},
	{"ctx", `loop(function () { return typeof Set; })`},
	{"main", `Object.setPrototypeOf(sb, Object.prototype)`},
	{"ctx", `readMap() + loop(function () { return typeof Set; })`},
	{"main", `sb.self = sb`},
	{"ctx", `var readSelf = function () { let o; for (let i = 0; i < 200; i++) o = self; return o === globalThis && o === this; }; readSelf()`},
	{"main", `sb.self = 5`},
	{"ctx", `readSelf()`},
	{"ctx", `var readGT = function () { let o; for (let i = 0; i < 200; i++) o = globalThis; return o === this; }; readGT()`},
	{"main", `for (let i = 0; i < 40; i++) sb["p" + i] = i`},
	{"ctx", `var readP = function () { let s; for (let i = 0; i < 200; i++) s = p30 + p5 + p39; return s; }; readP()`},
	{"main", `for (let i = 0; i < 25; i++) if (i !== 5) delete sb["p" + i]`},
	{"ctx", `readP()`},
	{"main", `sb.p30 = 100; for (let i = 40; i < 60; i++) sb["p" + i] = i`},
	{"ctx", `readP()`},
	{"ctx2", `var readQ = function () { let s; for (let i = 0; i < 200; i++) s = q3 + q2; return s; }; readQ()`},
	{"main", `delete sb2.q1`},
	{"ctx2", `readQ()`},
	{"main", `sb2.q4 = 40; delete sb2.q2; sb2.q2 = 20`},
	{"ctx2", `readQ()`},
	{"ctx", `var readStr = function () { let o; for (let i = 0; i < 200; i++) o = String("s") + String(i) + Number("1"); return o; }; readStr()`},
	{"main", `sb.String = function (x) { return "sb:" + x; }; sb.Number = function () { return 2; }`},
	{"ctx", `readStr()`},
	{"main", `delete sb.String; delete sb.Number`},
	{"ctx", `readStr()`},
	{"ctx", `var readNum = function () { let o; for (let i = 0; i < 200; i++) o = typeof Number; return o; }; readNum()`},
	{"ctx", `delete globalThis.Number; readNum()`},
	{"ctx", `Object.defineProperty(globalThis, "Number", { get() { return 1; }, configurable: true }); readNum()`},
	{"ctx", `var readLex = function () { let o; for (let i = 0; i < 200; i++) o = typeof Lx === "undefined" ? "none" : Lx; return o; }; readLex()`},
	{"main", `sb.Lx = "sandbox"`},
	{"ctx", `readLex()`},
	{"ctx", `let Lx = "lexical"; readLex()`},
	{"main", `Object.freeze(sb2)`},
	{"ctx2", `readQ()`},
	{"ctx", `var readS = function () { let o; for (let i = 0; i < 200; i++) o = String("s" + i); return o; }; readP() + loop(function () { return typeof p5; }) + readS()`},
}

// runForwardSteps runs forwardSteps on a VM of the given tier, with the collector optionally run at
// every safe point, and returns the ctx steps' results and the GETGLOBAL and STRCALL handoffs of the
// last step.
func runForwardSteps(t *testing.T, native, stress bool) (string, int) {
	t.Helper()
	v := New(mem.New(1<<24, 1<<18), boolOpt(native)...)
	if err := v.LoadProgram(compileProgram(t, `globalThis.sb = { a: 1 }; globalThis.sb2 = { q1: 1, q2: 2, q3: 3 }; 0`)); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Run(); err != nil {
		t.Fatal(err)
	}
	main := v.globalObj
	realm := func(name string) uint32 {
		sb, err := v.readGlobalResolved(name)
		if err != nil {
			t.Fatal(err)
		}
		g, err := v.CreateInterceptedRealm(&forwardIC{vm: v, sb: sb})
		if err != nil {
			t.Fatal(err)
		}
		v.SetHostRoot(len(v.hostRoots), g) // a realm lives while its global is held
		return g.Ref()
	}
	globals := map[string]uint32{"main": main, "ctx": realm("sb"), "ctx2": realm("sb2")}
	v.mem.SetGCStress(stress)
	defer v.mem.SetGCStress(false)
	var out []string
	handoffs := 0
	for i, s := range forwardSteps {
		if i == len(forwardSteps)-1 {
			ZZBaselineStepHook = func(op bytecode.Op) {
				if op == bytecode.OpGetGlobal || op == bytecode.OpStrCall {
					handoffs++
				}
			}
		}
		r, _, err := v.EvalInRealmHostDefined(globals[s[0]], "step.js", s[1], value.Undefined)
		ZZBaselineStepHook = nil
		if te, ok := err.(*ThrownError); ok {
			t.Fatalf("step %d %q: throws %s", i, s[1], v.ToString(te.Value))
		}
		if err != nil {
			t.Fatalf("step %d %q: %v", i, s[1], err)
		}
		if s[0] != "main" {
			out = append(out, v.ToString(r))
		}
	}
	return strings.Join(out, " "), handoffs
}

// TestForwardedGlobals: a context whose global forwards its reads to a sandbox (node's vm contexts)
// reads the sandbox's properties and the context's own globals from the global box cache in machine
// code, and gives what the bytecode tier gives as the sandbox's properties change value, become
// getters, are deleted (moving the entries after them), shadow a builtin on the sandbox, on its
// prototype or on Object.prototype, as the sandbox's prototype changes, as the context's own global
// loses a builtin or gets an accessor, as a script-level let shadows a name, and when a value is the
// sandbox itself, which reads as the global; String(x) and Number(x) resolve their binding the same
// way. A loop of global reads hands off only its first read of each name.
func TestForwardedGlobals(t *testing.T) {
	want := "1 2 true data ReferenceError Map shadow Map objectPrototype Map newProto string Mapfunction true false true 74 74 144 5 5 23 s1991 sb:ssb:1992 s1991 function undefined number none sandbox lexical 23 144numbers199"
	got, _ := runForwardSteps(t, false, false)
	if got != want {
		t.Fatalf("bytecode tier:\n got %s\nwant %s", got, want)
	}
	for _, stress := range []bool{false, true} {
		got, handoffs := runForwardSteps(t, true, stress)
		if got != want {
			t.Fatalf("native, stress %v:\n got %s\nwant %s", stress, got, want)
		}
		// The last step's 1000 reads: the first read of each of its eight names hands off.
		if !stress && handoffs > 8 {
			t.Errorf("%d GETGLOBAL and STRCALL handoffs in the last step, want at most 8", handoffs)
		}
	}
}
