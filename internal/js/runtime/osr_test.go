//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// runJIT runs the String(...) program p under WithJIT and returns the string, or "THROW: <err>", and
// the VM.
func runJIT(t *testing.T, p *bytecode.Artifact, stress bool) (string, *VM) {
	t.Helper()
	v := New(mem.New(1<<24, 1<<18), WithJIT())
	if err := v.LoadProgram(p); err != nil {
		t.Fatalf("LoadProgram: %v", err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatalf("InstallBuiltins: %v", err)
	}
	if stress {
		v.mem.SetGCStress(true)
	}
	got, err := v.Run()
	if err != nil {
		return "THROW: " + err.Error(), v
	}
	s, serr := v.toStringErr(value.Value(got))
	if serr != nil {
		t.Fatalf("toString: %v", serr)
	}
	return s, v
}

// TestOSR: under WithJIT a hot loop moves its running activation onto baseline code at the back edge
// (osrEnter), and the program ends as it does on the bytecode tier: returns to a bytecode caller or
// to Go, throws caught in the moved frame or past it, stack traces and the legacy caller walk through
// it, and moves nested in moves.
func TestOSR(t *testing.T) {
	defer SetJITThresholdForTest(5)()
	for _, c := range []struct{ name, src string }{
		{"main loop", `let s = 0; for (let i = 0; i < 100; i++) s += i; String(s)`},
		{"returns to a bytecode caller", `function f(n) { let s = 0; for (let i = 0; i < n; i++) s += i * 2; return s; } String(f(100) + 1)`},
		{"throw caught in the frame", `function f() { let s = 0; for (let i = 0; i < 50; i++) { try { if (i % 7 == 0) throw i; s += i; } catch (e) { s -= e; } } return s; } String(f())`},
		{"throw caught by the caller", `function f() { for (let i = 0; ; i++) { if (i == 40) throw new Error("x" + i); } } let r; try { f(); } catch (e) { r = e.message; } String(r)`},
		{"handler pushed before the loop", `function f() { let s = 0; try { for (let i = 0; i < 60; i++) { s += i; if (i == 50) throw s; } } catch (e) { return "c" + e; } return s; } String(f())`},
		{"finally around the loop", `let o = 0; function f() { let s = 0; try { for (let i = 0; i < 60; i++) { s += i; if (i == 55) return s; } } finally { o = -1; } } String(f() + o)`},
		{"stack through the moved frame", `function g() { return new Error("e").stack.split("\n").length; } function f() { let n = 0; for (let i = 0; i < 30; i++) n = g(); return n; } function h() { return f(); } String(h())`},
		{"legacy caller", `function g() { return g.caller === f && f.caller === h; } function f() { let ok; for (let i = 0; i < 30; i++) ok = g(); return ok; } function h() { return f(); } String(h())`},
		{"nested moves", `function inner(n) { let s = 0; for (let i = 0; i < n; i++) s += i; return s; } function outer() { let t = 0; for (let j = 0; j < 20; j++) t += inner(j); return t; } String(outer())`},
		{"generator loop", `function* g() { for (let i = 0; i < 40; i++) yield i; } let s = 0; for (const v of g()) s += v; String(s)`},
		{"closures in the loop", `function f() { const fs = []; for (let i = 0; i < 30; i++) fs.push(() => i); return fs.map(g => g()).join(","); } String(f())`},
		{"arguments", `function f() { let s = 0; for (let i = 0; i < arguments.length * 10; i++) s += arguments[i % arguments.length]; return s; } String(f(1, 2, 3))`},
		{"strict frame grows", `"use strict"; function f(n) { let s = 0; for (let i = 0; i < n; i++) s += i; return s; } String(f(50))`},
		{"recursion through moved frames", `function r(d) { let s = 0; for (let i = 0; i < 6; i++) s += i; return d == 0 ? s : s + r(d - 1); } String(r(50))`},
		{"do while", `function f() { let i = 0, s = 0; do { s += i; i++; } while (i < 40); return s; } String(f())`},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, c.src)
			want := runStrProgram(t, p, false)
			for _, stress := range []bool{false, true} {
				got, v := runJIT(t, p, stress)
				if got != want {
					t.Fatalf("stress=%v: jit %q, bytecode %q", stress, got, want)
				}
				if v.osrEntries == 0 {
					t.Fatalf("stress=%v: no loop moved onto baseline code", stress)
				}
			}
		})
	}
}

// TestJITLinksHot: under WithJIT a function links once its calls reach jitThreshold, not before;
// without it every function of the unit links as the unit runs, a function never called too.
func TestJITLinksHot(t *testing.T) {
	defer SetJITThresholdForTest(5)()
	p := compileProgram(t, `function cold() { return 1; } function warm() { return 2; } function hot() { return 3; }
for (const f of [warm, warm, hot, hot, hot, hot, hot, hot]) f(); 0`)
	idx := map[string]int{}
	for i, f := range p.Funcs {
		idx[f.Name] = i
	}
	_, v := runJIT(t, p, false)
	for name, linked := range map[string]bool{"cold": false, "warm": false, "hot": true} {
		if got := v.nativeFn(idx[name]) != nil; got != linked {
			t.Errorf("jit: %s linked %v, want %v", name, got, linked)
		}
	}
	a := New(mem.New(1<<24, 1<<18), WithNative())
	if err := a.LoadProgram(p); err != nil {
		t.Fatal(err)
	}
	if err := a.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Run(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"cold", "warm", "hot"} {
		if a.nativeFn(idx[name]) == nil {
			t.Errorf("aot: %s not linked", name)
		}
	}
}
