//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestArrayFromCallback: Array.from(arrayLike, mapfn) calls mapfn from machine code, the builtin's
// kernel resumed past each call in a continuation frame (docs/94), and agrees with the bytecode tier
// under GC stress: thisArg, a throw out of the callback, a prototype index the callback adds, nested
// calls, callbacks machine code does not enter (a host function, a bound function, a generator, a
// class), the callback's arguments and caller, a trace through the builtin and arrays the collection
// ages mid-way. A call left to Go is a CALL handoff of its site: the cases machine code runs take at
// most max (the first call, which makes the continuation's function, and in two cases a builtin
// call of their own), the others at least min.
func TestArrayFromCallback(t *testing.T) {
	for _, c := range []struct {
		name, src string
		max, min  int
	}{
		{"map", `function f(n) { return Array.from({length: n}, (v, i) => i * 2 + (v === undefined)); } var r = "";
			for (var i = 0; i < 30; i++) r = f(i % 7) + ";" + f(40).length + f(0).length; r`, 2, 0},
		{"this", `var o = {m: 7}; function f() { return Array.from({length: 4}, function (v, k) { return this.m * k; }, o); } var r = "";
			for (var i = 0; i < 30; i++) r = f().join(); r + Array.from({length: 2}, function () { "use strict"; return typeof this; }).join()`, 1, 0},
		{"throw", `function f(n) { try { return Array.from({length: 5}, (v, k) => { if (k === n) throw new Error("at " + k); return k; }).join(); } catch (e) { return e.message; } }
			var r = ""; for (var i = 0; i < 30; i++) r += f(i % 7) + "|"; r`, 1, 0},
		{"prototype index", `function f() { return Array.from({length: 5}, (v, k) => { if (k === 1) Object.prototype[3] = "P"; return v === undefined ? k : v; }); }
			var r = ""; for (var i = 0; i < 20; i++) { r = f().join(); delete Object.prototype[3]; } r`, -1, 0},
		{"nested", `function f(n) { return Array.from({length: n}, (v, i) => Array.from({length: i}, (w, j) => i * j).join("+")).join("|"); }
			var r = ""; for (var i = 0; i < 20; i++) r = f(6); r`, 1, 0},
		{"left to Go", `function* g(v, k) { yield k; } class C { constructor(v, k) { this.k = k; } } var b = function (x, v, k) { return x + k; }.bind(null, 10);
			var r = ""; for (var i = 0; i < 10; i++) r = Array.from({length: 3}, String).join() + Array.from({length: 3}, b).join() +
				Array.from({length: 2}, g).map(x => x.next().value).join() + (function () { try { Array.from({length: 1}, C); } catch (e) { return e.constructor.name; } })(); r`, -1, 10},
		{"arguments", `function cb(v, k) { return arguments.length + ":" + cb.arguments[1] + (cb.caller === null); } var r = "";
			for (var i = 0; i < 20; i++) r = Array.from({length: 3}, cb).join(); r`, -1, 0},
		{"trace", `function f() { return Array.from({length: 2}, function cb(v, k) { if (k) throw new Error("x"); return k; }); }
			var r = ""; for (var i = 0; i < 10; i++) try { f(); } catch (e) { r = e.stack.split("\n").slice(0, 4).join("/"); } r`, 2, 0},
		{"aged", `function f(n) { return Array.from({length: n}, (v, i) => ({i, s: "s" + i})); } var r = 0;
			for (var i = 0; i < 6; i++) { var a = f(3000); r += a[2999].i + a[1500].s.length; } r`, 1, 0},
		{"length once", `var o = {length: 3}; var r = Array.from(o, (v, k) => { o.length = 10; return k; }).join() + ":" + o.length; r`, 1, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, c.src)
			want := runStressed(t, p, false)
			if got := runStressed(t, p, true); got != want {
				t.Fatalf("native %q, bytecode %q", got, want)
			}
			n, paced := 0, 0
			ZZPacingHandoffHook = func() { paced++ }
			ZZBaselineStepHook = func(op bytecode.Op) {
				if op == bytecode.OpCall {
					n++
				}
			}
			got := runGetPropProgram(t, p, true)
			ZZBaselineStepHook, ZZPacingHandoffHook = nil, nil
			if got != want {
				t.Fatalf("native %q unstressed, bytecode %q", got, want)
			}
			calls := n
			if bound, ok := pacingBound[c.name]; ok {
				// A kernel short of room for its result leaves the call to Go to make it (the pacing exit).
				calls -= paced
				if paced > bound && boundsHold() {
					t.Fatalf("%d pacing handoffs, want at most %d", paced, bound)
				}
			}
			if c.max >= 0 && calls > c.max && boundsHold() {
				t.Fatalf("%d CALL handoffs (%d for room), want at most %d", n, paced, c.max)
			}
			if n < c.min {
				t.Fatalf("%d CALL handoffs, want at least %d", n, c.min)
			}
			t.Logf("%s: %q, %d CALL handoffs, %d for room", c.name, got, n, paced)
		})
	}
}

// pacingBound: aged's 48 KB results outgrow the heap's tail twice, 3 handoffs in all as before.
var pacingBound = map[string]int{"aged": 2}

// TestArrayFromRoomOnce: a kernel that asks Go for room after its callback ran for some elements
// leaves the rest to Go, which calls the callback once for each element left, never again for one
// already seen.
func TestArrayFromRoomOnce(t *testing.T) {
	p := compileProgram(t, `var log = {n: 0, last: -1, bad: 0};
		function f(n) { return Array.from({length: n}, (v, i) => { if (i !== log.last + 1) log.bad++; log.last = i; log.n++; return {i, s: "s" + i}; }); }
		var r = 0; for (var k = 0; k < 6; k++) { log.last = -1; var a = f(3000); r += a[2999].i; } r + ":" + log.n + ":" + log.bad`)
	want := runStressed(t, p, false)
	if got := runStressed(t, p, true); got != want {
		t.Fatalf("native %q, bytecode %q", got, want)
	}
	paced := 0
	ZZPacingHandoffHook = func() { paced++ }
	ZZBaselineStepHook = func(bytecode.Op) {}
	got := runGetPropProgram(t, p, true)
	ZZBaselineStepHook, ZZPacingHandoffHook = nil, nil
	if got != want || want != "17994:18000:0" {
		t.Fatalf("native %q, bytecode %q, want %q", got, want, "17994:18000:0")
	}
	if paced == 0 && boundsHold() {
		t.Fatalf("no room handoff: the test does not reach a resumed run asking for room")
	}
	t.Logf("%q, %d room handoffs", got, paced)
}
