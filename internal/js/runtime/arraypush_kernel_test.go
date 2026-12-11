//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// TestArrayPushKernel: arr.push(x) in machine code (handArrayPush) gives what the bytecode tier gives:
// the new length, the elements as later reads and spreads see them through a regrowth, a packed, holey
// or unboxed-double cell, a prototype array's new element read through the arrays above it, and the
// collector seeing every regrown cell; frozen arrays, a non-writable length, an indexed setter on the
// chain, subclasses, several arguments and array-likes hand off.
func TestArrayPushKernel(t *testing.T) {
	for _, c := range []struct {
		name, src string
		pushes    int
	}{
		{"growth from empty", `var out = ""; function f(n) { const a = [], o = []; let r = 0; for (let i = 0; i < n; i++) { r += a.push(i * 1.5); o.push({i}); }
				const j = a.join(); a.length += 2; o.length += 2; return r + ":" + a.length + ":" + j + ":" + ((a.length - 1) in a) + ((o.length - 2) in o) + o.length; }
			for (let n = 0; n < 20; n++) out += f(n) + ";";`, 0},
		{"formats", `var out = ""; function f() { const p = [1, 2], h = [{}, 2], d = [1.5, 2.5], e = [], s = [];
			p.push(3); p.push("x"); h.push(null); d.push(3.25); e.push(undefined); e.push(e.length); for (let i = 0; i < 9; i++) s.push("s" + i);
			const k = []; k.push({a: 1}); k.push("s"); k.length = 0; k.length = 2;
			return [p, h.length, d, e, s, p.indexOf("x"), JSON.stringify(h), 0 in k, 1 in k].join("|"); } for (let i = 0; i < 3; i++) out += f() + ";";`, 3},
		{"holes and length writes", `var out = ""; function f() { const a = [1, , 3]; a.push(4); const b = [1, 2, 3]; b.length = 1; b.push(9); const c = []; c.length = 3; c.push(7);
			return [a.length, 1 in a, a[3], b.join(), c.length, 0 in c, c[3]].join(); } for (let i = 0; i < 3; i++) out += f() + ";";`, 3},
		{"double then other", `var out = ""; function f() { const d = [0.5]; d.push(1.5); d.push("s"); d.push(2.5); return d.join() + "/" + d.length; } for (let i = 0; i < 3; i++) out += f() + ";";`, 3},
		{"prototype array", `var out = ""; function f() { const p = [], q = []; Object.setPrototypeOf(q, p); q.length = 1; const before = q[0]; p.push(7); const r = [];
			r.push(1); return before + "," + q[0] + "," + r[0]; } for (let i = 0; i < 3; i++) out += f() + ";";`, 3},
		{"handed off", `var out = ""; function f() { const z = Object.freeze([1]); let e1 = ""; try { z.push(2); } catch (e) { e1 = e.constructor.name; }
			const w = [1]; Object.defineProperty(w, "length", {writable: false}); let e2 = ""; try { w.push(2); } catch (e) { e2 = e.constructor.name; }
			class S extends Array {} const s = new S(); s.push(1); const m = []; m.push(1, 2); const l = {length: 1}; Array.prototype.push.call(l, 5);
			return [e1, e2, s.length, m.join(), l.length, l[1]].join(); } for (let i = 0; i < 3; i++) out += f() + ";";`, 9},
		{"indexed setter on the chain", `var out = "", sets = 0; Object.defineProperty(Array.prototype, 1, {set(v) { sets += v; }, configurable: true});
			function f() { const a = [0]; a.push(5); return a.length + ":" + (1 in a); } for (let i = 0; i < 3; i++) out += f() + ";"; delete Array.prototype[1]; out += sets;`, 3},
		{"collections", `var out = 0; function f() { const a = []; for (let i = 0; i < 3000; i++) a.push({i, s: "v" + i}); let s = 0; for (const o of a) s += o.i; return s; }
			for (let i = 0; i < 30; i++) out += f();`, 10},
	} {
		t.Run(c.name, func(t *testing.T) {
			want := runToOut(t, c.src, false)
			got, n := nativeHandoffs(t, c.src, bytecode.OpArrayPush)
			if got != want {
				t.Fatalf("native %q\nbytecode %q", got, want)
			}
			if n > c.pushes && boundsHold() {
				t.Fatalf("%d push handoffs, want at most %d", n, c.pushes)
			}
		})
	}
	// A store at the length is the same append (handAppend), whatever the array's state.
	src := `var out = ""; function f(n) { const a = [], d = [0.5], o = []; for (let i = 0; i < n; i++) { a[a.length] = i; d[d.length] = i + 0.5; o[o.length] = {i}; }
		const s = []; s.length = 2; s[s.length] = 1; return [a.join(), d.join(), o.length, s.length, 0 in s].join("/"); } for (let n = 0; n < 12; n++) out += f(n) + ";";`
	want := runToOut(t, src, false)
	got, n := nativeHandoffs(t, src, bytecode.OpSetIndex)
	if got != want || n > 12 {
		t.Fatalf("native %q\nbytecode %q\n%d index stores handed off", got, want, n)
	}
	// A value other than a Number marks a packed cell holey, the bit every packed-trusting reader
	// relies on, in place and through a regrowth alike.
	v := New(mem.New(1<<24, 1<<18), WithNative())
	if err := v.LoadProgram(compileProgram(t, `var e = [], g = [1, 2, 3, 4]; e.length = 0; function f() { e.push({}); g.push("s"); } f();`)); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Run(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"e", "g"} {
		arr, err := v.getMember(v.GlobalThis().Ref(), name)
		if err != nil {
			t.Fatal(err)
		}
		if elems := v.objInternal(value.Value(arr).Ref()); v.elemFmt(elems) != value.ElemFmtHoley {
			t.Fatalf("%s: format %d, want holey", name, v.elemFmt(elems))
		}
	}
}

// nativeHandoffs runs src in machine code, as runToOut does, and counts the instructions of op it
// handed to the bytecode tier, less a kernel's request for room: the pacing exit that lets Go
// collect, which lands on whichever allocation finds the buffer full (Python's roomHandoff). The
// request is taken off the header, so a later handoff does not read it again.
func nativeHandoffs(t *testing.T, src string, op bytecode.Op) (string, int) {
	t.Helper()
	v := New(mem.New(1<<24, 1<<18), WithNative())
	n := 0
	ZZBaselineStepHook = func(o bytecode.Op) {
		if w := v.mem.ReadUint64(mem.HdrCoreOut); coreout.Out(uint32(w)) == coreout.OutRoom {
			v.mem.WriteUint64(mem.HdrCoreOut, 0)
			return
		}
		if o == op {
			n++
		}
	}
	defer func() { ZZBaselineStepHook = nil }()
	return runOutOn(t, v, src), n
}
