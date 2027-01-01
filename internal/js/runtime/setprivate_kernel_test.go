//go:build arm64 || amd64

package runtime

import "testing"

// TestSetPrivateKernel: writes of private fields go into their boxes in machine code
// (handSetPrivate) as node does: a counter's this.#n++, objects stored on an instance that outlives a
// collection, a static field, fields stamped on a plain object and on a function through a return
// override, one past 80 public properties (the scan's bound, handed off), and the TypeErrors of an
// object or undefined without the field. The want is what node v24.21.0 prints.
func TestSetPrivateKernel(t *testing.T) {
	src := `var out = ""; class C { #n = 0; #o = null; static #s = 0; inc() { this.#n++; return this; } put(o) { this.#o = o; } get() { return this.#o; } n() { return this.#n; } static bump(k) { C.#s += k; return C.#s; } static poke(o, v) { o.#n = v; } }
class R { constructor(o) { return o; } } class S extends R { #t = 0; constructor(o) { super(o); } static set(o, v) { o.#t = v; } static get(o) { return o.#t; } }
const keep = new C(); let sum = 0; const cs = [];
for (let i = 0; i < 3000; i++) { const c = new C(); c.inc().inc(); cs.push(c); keep.put({v: i, s: "s" + i}); sum += C.bump(1) + c.n(); }
let junk = []; for (let i = 0; i < 20000; i++) junk.push({i}); junk = null;
const host = {}; new S(host); const fn = function () {}; new S(fn);
for (let i = 0; i < 100; i++) { S.set(host, i); S.set(fn, "f" + i); }
const big = new C(); for (let i = 0; i < 80; i++) big["p" + i] = i; big.inc(); C.poke(big, 41); big.inc();
const r = [sum, keep.get().v, keep.get().s, cs[5].n(), S.get(host), S.get(fn), big.n()];
try { C.poke({}, 1); } catch (e) { r.push(e.constructor.name); }
try { C.poke(undefined, 1); } catch (e) { r.push(e.constructor.name); }
out = r.join();`
	const want = "4507500,2999,s2999,2,99,f99,42,TypeError,TypeError"
	if got := runToOut(t, src, false); got != want {
		t.Fatalf("bytecode %q\nnode %q", got, want)
	}
	got, census := runCensused(t, src)
	if got != want {
		t.Fatalf("baseline %q\nnode %q", got, want)
	}
	if n := census["SETPRIVATE"]; n > 20 && boundsHold() {
		t.Fatalf("%d SETPRIVATE handed off, want at most 20", n)
	}
}
