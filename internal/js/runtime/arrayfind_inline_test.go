//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestArrayFindInline: recv.find(cb[, thisArg]) on a genuine array compiles to the guarded loop, whose
// predicate calls stay in machine code, and gives what the bytecode tier gives, and node: the first
// match, none, holes read through the prototype chain, thisArg, the predicate's three arguments, a
// predicate that grows or shrinks the array, a non-callable predicate; a patched Array.prototype.find,
// a subclass, a typed array and a plain object with a find of its own take the ordinary call. The
// `want` is what node v26.0.0 prints; calls bounds the calls a case hands off (loop's are its joins;
// -1: it calls builtins throughout).
func TestArrayFindInline(t *testing.T) {
	for _, c := range []struct {
		name, src, want string
		calls           int
	}{
		{"loop", `var out = ""; function f(n) { const a = []; for (let i = 0; i < n; i++) a.push({i}); const t = {t: 2};
				const r1 = a.find(o => o.i === n - 1), r2 = a.find(o => o.i < 0), r3 = a.find(function (o) { return o.i === this.t; }, t);
				let seen = 0; const r4 = a.find((v, k, arr) => { seen += k; return arr !== a; });
				return [r1 && r1.i, r2, r3 && r3.i, seen, r4].join(); } for (let n = 0; n < 6; n++) out += f(n) + ";";`,
			",,,0,;0,,,0,;1,,,1,;2,,2,3,;3,,2,6,;4,,2,10,;", 6},
		{"holes and mutation", `var out = ""; function f() { const h = [1, , 3]; let visits = []; const r1 = h.find((v, k) => { visits.push(k + ":" + v); return false; });
				Array.prototype[1] = "p"; const r2 = h.find(v => v === "p"); delete Array.prototype[1];
				const g = [1, 2]; const r3 = g.find(v => { g.push(v); return v > 5; }); const s = [1, 2, 3, 4]; const seen = [];
				s.find(v => { seen.push(v); s.length = 2; return false; });
				let e = ""; try { [1].find(5); } catch (err) { e = err.constructor.name; }
				return [visits.join(" "), r1, r2, r3, g.length, seen.join(), e].join("|"); } for (let i = 0; i < 3; i++) out = f();`,
			"0:1 1:undefined 2:3||p||4|1,2,,|TypeError", -1},
		{"ordinary calls", `var out = ""; class Sub extends Array {} function f() { const sub = Sub.from([1, 2, 3]); const u = new Uint8Array([4, 5]);
				const own = {find(cb) { return "own" + cb(1); }}; const r = [sub.find(v => v === 2), u.find(v => v === 5), own.find(v => v)];
				const saved = Array.prototype.find; Array.prototype.find = function () { return "patched"; }; r.push([1].find(v => true)); Array.prototype.find = saved;
				r.push([7].find(v => v === 7)); return r.join(); } for (let i = 0; i < 3; i++) out = f();`,
			"2,5,own1,patched,7", -1},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := runToOut(t, c.src, false); got != c.want {
				t.Fatalf("bytecode %q\nnode %q", got, c.want)
			}
			n := 0
			ZZBaselineStepHook = func(op bytecode.Op) {
				if op == bytecode.OpCall {
					n++
				}
			}
			got := runToOut(t, c.src, true)
			ZZBaselineStepHook = nil
			if got != c.want {
				t.Fatalf("native %q\nnode %q", got, c.want)
			}
			if c.calls >= 0 && n > c.calls {
				t.Fatalf("%d calls handed off, want at most %d", n, c.calls)
			}
		})
	}
}
