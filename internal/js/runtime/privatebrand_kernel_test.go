//go:build arm64 || amd64

package runtime

import "testing"

// TestPrivateBrandKernel: #x in o and a private method's read answer in machine code (handHasPrivate,
// handGetPrivateMethod) as node does: a field, a method, an accessor and a static's brand, true on an
// instance of the class or a subclass and false on other objects, an empty one, the class and a
// function; a method called on an instance, a static one on the class and a private getter's read;
// and the objects the kernels leave to the bytecode tier: one whose element lies past the scan's 64
// entries, a primitive and null (the TypeErrors). The want is what node v24.21.0 prints.
func TestPrivateBrandKernel(t *testing.T) {
	src := `var out = "";
class P {
  #x = 1; #m() { return this.#x + 1; } get #g() { return this.#x + 2; } static #sm() { return 40; } static #sx = 2;
  static isP(o) { return #x in o; } static hasM(o) { return #m in o; } static hasG(o) { return #g in o; } static hasS(o) { return #sx in o; }
  m() { return this.#m(); } g() { return this.#g; } static sm() { return P.#sm(); } static call(o) { return o.#m(); }
}
class Q extends P { #y = 3; static isQ(o) { return #y in o; } }
const ps = [], others = [];
for (let i = 0; i < 64; i++) { ps.push(i % 2 ? new P() : new Q()); others.push({ i }); }
const big = new P(); for (let i = 0; i < 80; i++) big["k" + i] = i;
let t = 0, f = 0, m = 0, s = 0;
for (let i = 0; i < 30000; i++) {
  const p = ps[i & 63], o = others[i & 63];
  t += P.isP(p) + P.hasM(p) + P.hasG(p) + Q.isQ(p) + P.hasS(P);
  f += P.isP(o) + P.isP({}) + P.hasM(o) + Q.isQ(o) + P.hasS(p) + P.isP(P);
  m += p.m() + p.g() + P.sm();
  if (i % 1000 === 0) s += P.isP(big) + P.hasM(big) + big.m();
}
class R { constructor(o) { return o; } }
class T extends R { #t = 1; static has(o) { return #t in o; } }
const late = {}; for (let i = 0; i < 80; i++) late["q" + i] = i;
new T(late);
let l = 0; for (let i = 0; i < 20; i++) l += T.has(late);
const r = [t, f, m, s, l, P.isP(function () {}), Q.isQ(new P())];
for (const v of [1, "s", null, undefined, Symbol("x")]) { try { P.isP(v); r.push("no"); } catch (e) { r.push(e.constructor.name); } }
for (const v of [{}, new Q(), null]) { try { r.push(P.call(v)); } catch (e) { r.push(e.constructor.name); } }
try { P.hasM(1); r.push("no"); } catch (e) { r.push(e.constructor.name); }
out = r.join();`
	const want = "135000,0,1350000,120,20,false,false,TypeError,TypeError,TypeError,TypeError,TypeError,TypeError,2,TypeError,TypeError"
	if got := runToOut(t, src, false); got != want {
		t.Fatalf("bytecode %q\nnode     %q", got, want)
	}
	got, census := runCensused(t, src)
	if got != want {
		t.Fatalf("native %q\nnode %q", got, want)
	}
	for _, op := range []string{"HASPRIVATE", "HASPRIVATEMETHOD", "GETPRIVATEMETHOD"} {
		if n := census[op]; n > 100 {
			t.Errorf("%d %s handed off, want at most 100", n, op)
		}
	}
}
