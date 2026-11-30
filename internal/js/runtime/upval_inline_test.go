//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestUpvalueAndBoxReadsInMachineCode: a closure's upvalue and a boxed local read inline give what the
// bytecode tier gives: writes through either side of a shared box, nested captures, a loop's fresh
// binding per iteration, and a read in the TDZ, which throws. Live bindings read without the kernel.
func TestUpvalueAndBoxReadsInMachineCode(t *testing.T) {
	p := compileProgram(t, `var out = [];
		function counter() { let n = 0; return { inc: () => ++n, get: () => n, set: v => { n = v; } }; }
		const c = counter(); c.inc(); c.inc(); c.set(c.get() * 10); out.push(c.get());
		function outer(a) { let b = a * 2; return function mid() { let d = b + 1; return () => a + b + d; }; }
		out.push(outer(3)()());
		const fs = []; for (let i = 0; i < 4; i++) fs.push(() => i * i); out.push(fs.map(f => f()).join());
		function call(f) { return f(); } // a call through a value, which no splice inlines: read's own code runs
		function tdz() { const read = () => x; try { call(read); } catch (e) { out.push(e.constructor.name); } let x = 5; return call(read); }
		function tdzBox() { let r; try { r = (() => { const g = () => y; return call(g); })(); } catch (e) { r = e.constructor.name; } let y = 1; return r; }
		out.push(tdz(), tdzBox());
		function boxed() { let s = 0; const add = v => { s += v; }; for (let i = 1; i <= 5; i++) add(i); return s; } out.push(boxed());
		out = out.join("|");`)
	if got, want := runGetPropProgram(t, p, true), runGetPropProgram(t, p, false); got != want {
		t.Fatalf("native %q\nbytecode %q", got, want)
	}
	p = compileProgram(t, `function mk() { let a = 1, b = 2; const f = () => a + b; a = 3; return f; }
		var f = mk(), s = 0; function run() { let k = 0; const g = () => k; for (let i = 0; i < 50; i++) { k = i; s += f() + g(); } } run(); s`)
	want := runGetPropProgram(t, p, false)
	n := 0
	ZZBaselineStepHook = func(op bytecode.Op) {
		if op == bytecode.OpGetUpval || op == bytecode.OpGetBox {
			n++
		}
	}
	got := runGetPropProgram(t, p, true)
	ZZBaselineStepHook = nil
	if got != want || n != 0 {
		t.Fatalf("native %q, bytecode %q, %d reads handed off", got, want, n)
	}
	// A birth the kernel hands off (its allocation runs out) is the bytecode tier's, whose cells lie
	// apart: reads of its upvalues take the chain of refs, inline too.
	p = compileProgram(t, `function mk(i) { let a = i; const b = 1; return () => a + b; }
		var s = 0; function run() { for (let i = 0; i < 20000; i++) s += mk(i)(); } run(); s`)
	want = runGetPropProgram(t, p, false)
	n = 0
	ZZBaselineStepHook = func(op bytecode.Op) {
		if op == bytecode.OpGetUpval {
			n++
		}
	}
	got = runGetPropProgram(t, p, true)
	ZZBaselineStepHook = nil
	if got != want || want != "200010000" || n != 0 {
		t.Fatalf("native %q, bytecode %q, %d reads handed off", got, want, n)
	}
}
