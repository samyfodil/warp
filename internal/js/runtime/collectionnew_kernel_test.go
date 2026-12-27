//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestCollectionNew: new Map() and new Set() born in machine code behave as the bytecode tier's; an
// iterable, a call without new and every other constructor give the bytecode tier's answers. grow
// allocates enough to meet the allocation buffer's paced ceiling, whose birth hands off once,
// wherever the heap the builtins leave puts it.
func TestCollectionNew(t *testing.T) {
	for _, c := range []struct {
		name, src string
		handoffs  int
	}{
		{"map", `function f() { return new Map(); } var r = ""; for (var i = 0; i < 50; i++) { var m = f(); m.set("a", i).set(i, "b"); r = m.size + ":" + m.get("a") + ":" + [...m.keys()].join() + (Object.getPrototypeOf(m) === Map.prototype); } r`, 0},
		{"set", `function f() { return new Set(undefined); } var r = 0; for (var i = 0; i < 50; i++) { var s = f(); s.add(i); s.add(i); r += s.size + (s.has(i) ? 1 : 0); } r + String(new Set() instanceof Set)`, 0},
		{"grow", `function f() { return new Map(); } var m; for (var i = 0; i < 50; i++) { m = f(); for (var j = 0; j < 20; j++) m.set(j, j); } m.size + ":" + m.get(19)`, 1},
		{"iterable", `function f(x) { return new Map(x); } var r = 0; for (var i = 0; i < 10; i++) r += f([[1, 2]]).get(1); r`, 10},
		{"call", `function f() { try { return Map(); } catch (e) { return e.constructor.name; } } var r = ""; for (var i = 0; i < 5; i++) r += f(); r`, 5},
		{"other ctor", `function f() { return new Date(0); } var r = 0; for (var i = 0; i < 10; i++) r += f().getTime(); r`, 10},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, c.src)
			want := runGetPropProgram(t, p, false)
			n := 0
			ZZBaselineStepHook = func(op bytecode.Op) {
				if op == bytecode.OpConstruct || op == bytecode.OpCall && c.name == "call" {
					n++
				}
			}
			got := runGetPropProgram(t, p, true)
			ZZBaselineStepHook = nil
			if got != want {
				t.Fatalf("native %q, bytecode %q", got, want)
			}
			if n > c.handoffs && boundsHold() {
				t.Fatalf("%d handoffs, want at most %d", n, c.handoffs)
			}
		})
	}
}

// TestCollectionNewCopy: new Map(m) and new Set(s) copy the table of a plain Map (Set) in machine code
// and agree with the bytecode tier under GC stress, the copy a table of its own that grows, shrinks and
// iterates as one built by adding. Every source whose iteration or adder could be observed hands off:
// a table with a deleted entry, an own @@iterator, a patched @@iterator, next or adder, a subclass, the
// other kind of collection. handoffs counts the CONSTRUCTs that hand off with no stress. map allocates
// enough to meet the end of the memory's backing, and the bump that meets it hands off: one CONSTRUCT
// at most, wherever the heap the builtins leave puts it.
func TestCollectionNewCopy(t *testing.T) {
	for _, c := range []struct {
		name, src string
		handoffs  int
	}{
		{"map", `function f(m) { return new Map(m); } var o = {v: 2}, src = new Map([[1, "a"], ["k", o], [NaN, 3], [-0, 4]]), r = "";
			for (var i = 0; i < 50; i++) { var m = f(src); m.set("i", i); r = m.size + ":" + [...m.keys()].join("|") + ":" + (m.get("k") === o) + m.get(NaN) + m.get(0) + (m !== src) + src.size + src.has("i"); } r`, 1},
		{"set", `function f(s) { return new Set(s); } var src = new Set(["a", 1, 1.5, null, undefined]), r = "";
			for (var i = 0; i < 50; i++) { var s = f(src); s.add(i); s.delete("a"); r = s.size + ":" + [...s].join("|") + src.has("a") + src.size + (Object.getPrototypeOf(s) === Set.prototype); } r`, 0},
		{"empty", `function f(m) { return new Map(m); } var src = new Map(), r = 0; for (var i = 0; i < 50; i++) r += f(src).size + new Set(new Set()).size; r`, 0},
		{"grow and delete", `function f(m) { return new Map(m); } var src = new Map(), r = "";
			for (var k = 0; k < 100; k++) src.set("k" + k, k);
			for (var i = 0; i < 20; i++) { var m = f(src); for (var k = 0; k < 300; k++) m.set(k, k); for (var k = 0; k < 100; k += 2) m.delete("k" + k);
				var t = 0; m.forEach(function (v) { t += v; }); r = m.size + ":" + t + ":" + src.size + ":" + m.get("k99") + m.has("k0"); } r`, 0},
		{"iterated source", `function f(m) { return new Map(m); } var src = new Map([[1, 1], [2, 2]]), r = 0;
			for (var i = 0; i < 20; i++) { for (var e of src) r += e[0]; var m = f(src); for (var k = 3; k < 40; k++) m.set(k, k); for (var e of m) r += e[1]; } r`, 1},
		{"deleted entry", `function f(m) { return new Map(m); } var src = new Map([[1, 1], [2, 2], [3, 3]]); src.delete(2); var r = "";
			for (var i = 0; i < 20; i++) r = [...f(src).keys()].join(); r`, 20},
		{"own iterator", `function f(m) { return new Map(m); } var src = new Map([[1, 1]]); src[Symbol.iterator] = function* () { yield [7, 7]; };
			var r = ""; for (var i = 0; i < 20; i++) r = [...f(src)].join(); r`, 20},
		{"patched iterator", `function f(m) { return new Map(m); } var src = new Map([[1, 1]]), r = "";
			for (var i = 0; i < 20; i++) r += f(src).size;
			Map.prototype[Symbol.iterator] = function* () { yield [8, 8]; }; r + [...Map.prototype.entries.call(f(src))].join()`, 2},
		{"patched next", `function f(s) { return new Set(s); } var src = new Set([1, 2]), r = "";
			for (var i = 0; i < 20; i++) r += f(src).size;
			var it = Object.getPrototypeOf(new Set()[Symbol.iterator]()), next = it.next, n = 0;
			it.next = function () { n++; return next.call(this); }; r + f(src).size + n`, 2},
		{"patched adder", `function f(m) { return new Map(m); } var src = new Map([[1, 1], [2, 2]]), r = "", calls = 0;
			for (var i = 0; i < 20; i++) r += f(src).size;
			var set = Map.prototype.set; Map.prototype.set = function (k, v) { calls++; return set.call(this, k, v); }; r + f(src).size + calls`, 3},
		{"subclass", `class M extends Map { set(k, v) { return super.set(k, v * 10); } } function f(m) { return new M(m); }
			var src = new Map([[1, 1], [2, 2]]), r = ""; for (var i = 0; i < 10; i++) r = [...f(src).values()].join(); r`, 30},
		{"other kind", `function f(x) { return new Set(x); } function g(x) { try { return new Map(x).size; } catch (e) { return e.constructor.name; } }
			var m = new Map([[1, 2]]), s = new Set([3]), r = ""; for (var i = 0; i < 10; i++) r = [...f(m)].join("|") + g(s); r`, 23},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, c.src)
			want := runStressed(t, p, false)
			if got := runStressed(t, p, true); got != want {
				t.Fatalf("native %q, bytecode %q", got, want)
			}
			n := 0
			ZZBaselineStepHook = func(op bytecode.Op) {
				if op == bytecode.OpConstruct {
					n++
				}
			}
			got := runGetPropProgram(t, p, true)
			ZZBaselineStepHook = nil
			if got != want {
				t.Fatalf("native %q unstressed, bytecode %q", got, want)
			}
			if n > c.handoffs && boundsHold() {
				t.Fatalf("%d CONSTRUCT handoffs, want at most %d", n, c.handoffs)
			}
		})
	}
}
