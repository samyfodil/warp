package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestArraySortCallback runs sort(comparefn) through the ArraySort kernel (docs/94) against a stable
// insertion sort written in the script, and the compiled run against the interpreter's under GC stress:
// lengths around each merge width, a stable compound key (comprehensions'), answers that are no Number
// (ToNumber in Go), undefined elements, a comparator that throws, one that changes or freezes the array
// (the write-back left to Go), a nested sort, a trace through the builtin and arrays the collection ages
// mid-way. A comparison left to Go is a CALL handoff of its site: the cases machine code runs take at
// most max.
func TestArraySortCallback(t *testing.T) {
	const ref = `function ref(a, c) { a = a.slice(); for (var i = 1; i < a.length; i++) { var x = a[i], j = i - 1;
			while (j >= 0 && c(x, a[j]) < 0) { a[j + 1] = a[j]; j--; } a[j + 1] = x; } return a; }
		function same(a, b) { if (a.length !== b.length) return false; for (var i = 0; i < a.length; i++) if (a[i] !== b[i]) return false; return true; }
		function data(n, s) { var a = []; for (var i = 0; i < n; i++) { s = (s * 1103515245 + 12345) % 2147483648; a.push(s % 50); } return a; }
		`
	for _, c := range []struct {
		name, src, expect string
		max               int
	}{
		{"numbers", ref + `var r = ""; for (var n = 0; n < 70; n++) { var a = data(n, n + 1), c = (x, y) => x - y, w = ref(a, c);
			if (!same(a.sort(c), w)) r += "bad " + n + ";"; } r + "ok"`, "ok", 3},
		{"stable", ref + `var r = ""; for (var k = 0; k < 8; k++) { var a = data(80, k).map((x, i) => [x, i]),
			c = (p, q) => (p[0] % 13 - q[0] % 13) || (q[1] - p[1]), w = ref(a, c); if (!same(a.sort(c), w)) r += "bad " + k; } r + "ok"`, "ok", 3},
		{"answers", ref + `var o = {valueOf() { return -1; }}, outs = [-1, 1, 0, NaN, "-2", "3", true, false, null, undefined, o, -0, 2.5, -0.5];
			var r = ""; for (var k = 0; k < outs.length; k++) { var a = data(40, k), q = 0, c = function (x, y) { q++; return x < y ? outs[k] : x > y ? -outs[k] : 0; };
			var got = a.slice().sort(c).join(); r += got === ref(a, function (x, y) { return +c(x, y) || 0; }).join() ? "." : "x" + k; } r`, "..............", -1},
		{"undefined", ref + `var r = ""; for (var k = 0; k < 20; k++) { var a = [3, undefined, 1, undefined, 2, 0]; r = a.sort((x, y) => y - x).join("/") + a.length; } r`, "3/2/1/0//6", 2},
		{"throw", ref + `var r = ""; for (var k = 0; k < 30; k++) { var a = data(30, k), b = a.slice(), m = 0;
			try { a.sort((x, y) => { if (++m === k) throw new Error("at " + m); return x - y; }); r += "done;"; } catch (e) { r += (same(a, b) ? "kept " : "changed ") + e.message + ";"; } } r`, "", -1},
		{"mutate", ref + `var r = ""; for (var k = 0; k < 10; k++) { var a = data(20, k), m = 0;
			a.sort((x, y) => { if (++m === 5) a.length = 3; return x - y; }); r += a.join() + ";";
			var b = data(20, k); m = 0; b.sort((x, y) => { if (++m === 5) b.push(99, 98); return x - y; }); r += b.join() + ";";
			var c = data(9, k); m = 0; try { c.sort((x, y) => { if (++m === 3) Object.freeze(c); return x - y; }); } catch (e) { r += e.constructor.name; } r += c.join() + ";"; } r`, "", -1},
		{"nested", ref + `var r = ""; for (var k = 0; k < 10; k++) { var a = data(30, k), inner = 0;
			a.sort((x, y) => { inner += data(5, x + y).sort((p, q) => q - p)[0]; return x - y; }); r = a.join() + ":" + inner; } r`, "", 2},
		{"trace", `function f() { return [3, 1, 2].sort(function cb(x, y) { if (x === 2) throw new Error("x"); return x - y; }); }
			var r = ""; for (var i = 0; i < 10; i++) try { f(); } catch (e) { r = e.stack.split("\n").slice(0, 3).join("/"); } r`, "", -1},
		{"aged", ref + `var r = 0; for (var k = 0; k < 4; k++) { var a = data(4000, k).map((x, i) => ({x, s: "s" + i}));
			a.sort((p, q) => { if (p.x === 7 && q.x === 9) p.t = {y: [1, 2]}; return p.x - q.x; });
			for (var i = 1; i < a.length; i++) if (a[i - 1].x > a[i].x) r = -1e9; r += a[3999].x + a[0].s.length; } r`, "", 2},
		{"not a function", `var r = ""; try { [2, 1].sort(5); } catch (e) { r = e.constructor.name; } r + [2, 1, 10].sort() + [2, 1, 10].sort(undefined)`, "TypeError1,10,21,10,2", -1},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, c.src)
			want := runStressed(t, p, false)
			if c.expect != "" && want != c.expect {
				t.Fatalf("bytecode %q, want %q", want, c.expect)
			}
			if got := runStressed(t, p, true); got != want {
				t.Fatalf("native %q, bytecode %q", got, want)
			}
			n := 0
			ZZBaselineStepHook = func(op bytecode.Op) {
				if op == bytecode.OpCall {
					n++
				}
			}
			got := runGetPropProgram(t, p, true)
			ZZBaselineStepHook = nil
			if got != want {
				t.Fatalf("native %q unstressed, bytecode %q", got, want)
			}
			if c.max >= 0 && n > c.max && boundsHold() {
				t.Fatalf("%d CALL handoffs, want at most %d", n, c.max)
			}
			t.Logf("%s: %q, %d CALL handoffs", c.name, got, n)
		})
	}
}
