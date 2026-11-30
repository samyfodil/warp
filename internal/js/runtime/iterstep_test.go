//go:build arm64 || amd64

package runtime

import "testing"

// TestSteppedIteration: the iteration, spread, for-in and global-read instructions machine code hands
// to the bytecode tier as direct steps give what the bytecode tier gives, their throws (and the sites
// their messages name) and the iterator closes they owe included.
func TestSteppedIteration(t *testing.T) {
	for _, c := range []struct{ name, src string }{
		{"custom iterators", `function mk(n, failAt) { let i = 0, closed = 0; return { closed: () => closed, [Symbol.iterator]() { return this; },
				next() { if (i === failAt) throw new Error("next " + i); return i < n ? {value: i++, done: false} : {value: -1, done: true}; },
				return() { closed++; return {}; } }; }
			function f(n, failAt, stop) { const it = mk(n, failAt); let s = 0; try { for (const x of it) { if (x === stop) break; s += x; } } catch (e) { s = e.message; } return s + "/" + it.closed(); }
			var out = []; for (var i = 0; i < 3; i++) out.push(f(5, -1, -1), f(5, 2, -1), f(5, -1, 3)); out = out.join();`},
		{"destructuring", `function g(it) { try { const [a, b = 7, ...r] = it; return [a, b, r.length].join(":"); } catch (e) { return e.message; } }
			var closes = 0, bad = { [Symbol.iterator]() { return { next() { throw new Error("step"); }, return() { closes++; throw new Error("no close"); } }; } };
			var out = []; for (var i = 0; i < 3; i++) out.push(g([1]), g([1, 2, 3, 4]), g(bad), g(new Set([9, 8]))); out = out.join() + "/" + closes;`},
		{"spreads", `function s(x) { try { return [...x].length; } catch (e) { return e.message; } }
			function o(x) { const r = {...x}; return Object.keys(r).join(""); }
			var g = { get a() { return 1; }, b: 2 }; var out = []; for (var i = 0; i < 3; i++) out.push(s([1, 2]), s("abc"), s(5), s(null), o(g), o(null), Math.max(...[1, 9, 3]));
			out = out.join();`},
		{"for-in", `function k(o) { let r = ""; for (const p in o) { r += p; if (p === "b") delete o.c; } return r; }
			var out = []; for (var i = 0; i < 3; i++) { var p = {x: 1}; var o = Object.create(p); o.a = 1; o.b = 2; o.c = 3; out.push(k(o), k([5, 6]), k(null)); } out = out.join();`},
		{"globals", `function f() { try { return typeof undeclaredThing + ":" + undeclaredThing; } catch (e) { return e.name + " " + e.message; } }
			function h() { return typeof Math + typeof globalThis.Array; } var out = []; for (var i = 0; i < 3; i++) out.push(f(), h()); out = out.join();`},
	} {
		t.Run(c.name, func(t *testing.T) {
			want, got := runToOut(t, c.src, false), runToOut(t, c.src, true)
			if got != want {
				t.Fatalf("native %q, bytecode %q", got, want)
			}
		})
	}
}
