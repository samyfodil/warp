//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestForOfFastPathInAsyncBodies: a for-of over an Array or a Map in an async body takes the fast path,
// whose elided iterator lives across the awaits, and answers as node does on both tiers: the length
// re-read live, holes read through the prototype, IteratorClose on a break, on a return and on a
// rejection thrown in at an await (caught there or not) once a `return` became reachable, none on
// exhaustion, and a patched next taking the protocol. A generator, which return() resumes, keeps the
// protocol.
func TestForOfFastPathInAsyncBodies(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		{"sum across awaits", `var out; (async () => { let s = 0; for (const x of [1, 2, 3, 4]) { s += await x; } for (let i = 0; i < 3; i++) for (const y of [i, i]) s += y; out = s; })();`, "16"},
		{"live length", `var out; (async () => { const a = [1, 2, 3], seen = []; for (const x of a) { seen.push(x); await null; if (x === 1) a.push(9); if (x === 3) a.length = 3; } out = seen.join(); })();`, "1,2,3"},
		{"holes through proto", `var out; (async () => { Array.prototype[1] = "P"; const seen = []; try { for (const x of [0, , 2]) { await 0; seen.push(x); } } finally { delete Array.prototype[1]; } out = seen.join(); })();`, "0,P,2"},
		{"break and return", `var out = []; async function b() { for (const x of [1, 2, 3]) { await x; if (x === 2) break; out.push(x); } out.push("b"); } async function r() { for (const x of [5, 6]) { await x; return x; } } b().then(() => r()).then(v => { out.push(v); out = out.join(); });`, "1,b,5"},
		{"close on break after await", `var out = []; const AIP = Object.getPrototypeOf([][Symbol.iterator]()); (async () => { for (const x of [1, 2, 3]) { await x; if (x === 1) AIP.return = function () { out.push("closed"); return {}; }; if (x === 2) break; } delete AIP.return; out.push("done"); out = out.join(); })();`, "closed,done"},
		{"close on rejected await", `var out = []; const AIP = Object.getPrototypeOf([][Symbol.iterator]()); async function f() { for (const x of [1, 2, 3]) { if (x === 2) { AIP.return = function () { out.push("closed:" + x); return {}; }; await Promise.reject(new Error("rej")); } await 0; } } f().catch(e => { delete AIP.return; out.push("caught:" + e.message); out = out.join(); });`, "closed:2,caught:rej"},
		{"close on rejected await with outer try", `var out = []; const AIP = Object.getPrototypeOf([][Symbol.iterator]()); (async () => { try { for (const x of [1, 2]) { AIP.return = function () { out.push("closed"); return {}; }; await Promise.reject("r" + x); } } catch (e) { out.push("caught:" + e); } delete AIP.return; out = out.join(); })();`, "closed,caught:r1"},
		{"no close on exhaustion", `var out = []; const AIP = Object.getPrototypeOf([][Symbol.iterator]()); (async () => { for (const x of [1, 2]) { AIP.return = function () { out.push("closed"); return {}; }; await x; } delete AIP.return; out.push("end"); out = out.join(); })();`, "end"},
		{"map entries", `var out; (async () => { const m = new Map([["a", 1], ["b", 2]]); let s = ""; for (const [k, v] of m) { s += k + await v; if (k === "a") m.set("c", 3); } out = s; })();`, "a1b2c3"},
		{"patched next deopts", `var out = []; const AIP = Object.getPrototypeOf([][Symbol.iterator]()), n = AIP.next; (async () => { AIP.next = function () { out.push("N"); return n.call(this); }; try { for (const x of [1]) await x; } finally { AIP.next = n; } out = out.join(); })();`, "N,N"},
		{"generator keeps the protocol", `var out = []; const AIP = Object.getPrototypeOf([][Symbol.iterator]()); function* g() { for (const x of [1, 2, 3]) yield x; } const it = g(); it.next(); AIP.return = function () { out.push("closed"); return {}; }; it.return(7); delete AIP.return; out.push("r"); out = out.join();`, "closed,r"},
		{"awaited elements", `var out = []; (async () => { for (const p of [Promise.resolve(1), Promise.resolve(2)]) out.push(await p); out = out.join(); })();`, "1,2"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if bc, nat := runToOut(t, c.src, false), runToOut(t, c.src, true); bc != c.want || nat != c.want {
				t.Fatalf("bytecode %q, native %q, want %q", bc, nat, c.want)
			}
		})
	}
	// ...with no iterator: an Array's and a Map's for-of in an async body make no iterator step.
	n := 0
	ZZBaselineStepHook = func(op bytecode.Op) {
		if op == bytecode.OpGetIterator || op == bytecode.OpIterNext {
			n++
		}
	}
	got := runToOut(t, `var out = 0; async function f(a) { const m = new Map([[1, 2]]); for (const x of a) { const v = await x; out += v; } for (const [k, v] of m) out += k * v; }
		for (let i = 0; i < 10; i++) f([i, 1]);`, true)
	ZZBaselineStepHook = nil
	if got != "75" || n != 0 {
		t.Fatalf("got %q with %d iterator steps", got, n)
	}
}
