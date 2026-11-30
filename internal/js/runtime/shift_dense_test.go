package runtime

import "testing"

// shift on a dense array with every element present moves its store directly (denseFrom); holes,
// attributes, a non-writable length and array-likes take the spec's path. Results and the arrays
// left behind match node.
func TestShiftDense(t *testing.T) {
	show := `function show(a) { const r = []; for (let i = 0; i < a.length; i++) r.push(i in a ? String(a[i]) : "_"); return a.length + "[" + r.join(",") + "]"; }`
	for _, c := range []struct{ name, src, want string }{
		{"objects", `(function () { ` + show + ` const a = [{ k: 1 }, "b", null]; const f = a.shift(); return f.k + show(a); })()`, "12[b,null]"},
		{"numbers", `(function () { ` + show + ` const a = [1, 2, 3]; const f = a.shift(); a.push(4.5); return f + show(a) + a.indexOf(4.5); })()`, "13[2,3,4.5]2"},
		{"empty", `(function () { ` + show + ` const a = []; return String(a.shift()) + show(a); })()`, "undefined0[]"},
		{"single", `(function () { ` + show + ` const a = ["x"]; const f = a.shift(); a.length = 2; return f + show(a); })()`, "x2[_,_]"},
		{"hole", `(function () { ` + show + ` const a = [1, , 3]; const f = a.shift(); return f + show(a); })()`, "12[_,3]"},
		{"inherited hole", `(function () { ` + show + ` const a = [1, , 3]; Array.prototype[1] = "P"; const f = a.shift(); delete Array.prototype[1]; return f + show(a); })()`, "12[P,3]"},
		{"accessor", `(function () { const a = [1, 2, 3]; let n = 0; Object.defineProperty(a, 1, { get() { n++; return "g"; }, configurable: true }); try { a.shift(); } catch (e) { return e.constructor.name + ":" + a.length + ":" + a[0] + ":" + n; } return "no throw"; })()`, "TypeError:3:g:1"},
		{"frozen", `(function () { const a = Object.freeze([1, 2]); try { a.shift(); } catch (e) { return e.constructor.name + " " + a.join(","); } return "no throw"; })()`, "TypeError 1,2"},
		{"non-writable length", `(function () { const a = [1, 2]; Object.defineProperty(a, "length", { writable: false }); try { a.shift(); } catch (e) { return e.constructor.name + " " + a.join(","); } return "no throw"; })()`, "TypeError 2,"},
		{"array-like", `(function () { const o = { 0: "a", 1: "b", length: 2 }; const f = Array.prototype.shift.call(o); return f + ":" + o.length + ":" + o[0] + ":" + (1 in o); })()`, "a:1:b:false"},
		{"hot queue", `(function () {
			const q = [];
			let n = 0;
			for (let i = 0; i < 20000; i++) { q.push(i); if (q.length > 8) n += q.shift(); }
			return n + ":" + q.length + ":" + q[0];
		})()`, "199830036:8:19992"},
	} {
		t.Run(c.name, func(t *testing.T) {
			bc, nat := runStringTiers(t, c.src)
			if bc != c.want || nat != c.want {
				t.Fatalf("bytecode=%q native=%q, want %q", bc, nat, c.want)
			}
		})
	}
}
