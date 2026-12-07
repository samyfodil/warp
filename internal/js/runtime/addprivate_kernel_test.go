//go:build arm64 || amd64

package runtime

import "testing"

// addPrivateSrc installs private elements as node does: instance fields of one class, past the direct
// block, between public ones and on two levels of a subclass; stamped through a return override on a
// literal (whose shape steps), on objects the kernel hands off (a hash index, a non-extensible or
// frozen one, a function, an array) and twice (the TypeError, on objects the kernel scans too); and
// on objects made many collections before and on JSON, a builtin and so tenured, whose element's
// young box only a remembered JSON keeps alive, read back across collections.
const addPrivateSrc = `var out = "";
class A { #x = 1; #y; constructor(y) { this.#y = y; } sum() { return this.#x + this.#y; } }
class W { #a = 1; #b = 2; #c = 3; #d = 4; #e = 5; #f = 6; #g = 7; #h = 8; #i = 9; #j = 10; #k = 11; #l = 12;
  sum() { return this.#a + this.#b + this.#c + this.#d + this.#e + this.#f + this.#g + this.#h + this.#i + this.#j + this.#k + this.#l; } }
class M { a = 1; #b = 2; c = 3; #d = 4; sum() { return this.a + this.#b + this.c + this.#d; } keys() { return Object.keys(this).join(""); } }
class B extends A { #z = 7; w = 1; z() { return this.#z + this.sum() + this.w; } }
class R { constructor(o) { return o; } }
class S extends R { #t; constructor(o, v) { super(o); this.#t = v; } static t(o) { return o.#t; } static has(o) { return #t in o; } }
const keep = [];
let n = 0;
for (let i = 0; i < N; i++) {
  const a = new A(i), w = new W(), m = new M(), b = new B(i);
  if (i % 50 === 0) keep.push(a, w, m, b);
  n += a.sum() + w.sum() + m.sum() + b.z();
  const lit = {}; new S(lit, i); n += S.t(lit);
  if (i % 7 === 0) { const garbage = []; for (let j = 0; j < 30; j++) garbage.push({ j }); }
}
let kept = 0;
for (const o of keep) kept += o instanceof B ? o.z() : o.sum();
const r = [n, kept, new M().keys()];
const big = {}; for (let i = 0; i < 40; i++) big["p" + i] = i;
new S(big, "big"); r.push(S.t(big), Object.keys(big).length);
const ne = Object.preventExtensions({ q: 1 }); new S(ne, "ne"); r.push(S.t(ne));
const fr = Object.freeze({ q: 1 }); new S(fr, "fr"); r.push(S.t(fr));
const fn = function () {}; new S(fn, "fn"); r.push(S.t(fn));
const arr = [1, 2]; new S(arr, "arr"); r.push(S.t(arr), arr.length);
try { new S(big, "again"); r.push("no"); } catch (e) { r.push(e.constructor.name); }
class D extends R { #u = 1; static u(o) { return o.#u; } }
for (const o of [{}, new A(1), new M()]) { new D(o); try { new D(o); r.push("no"); } catch (e) { r.push(e.constructor.name, D.u(o)); } }
const old = []; for (let i = 0; i < 200; i++) old.push({ i });
for (let k = 0; k < G; k++) { const g = []; for (let j = 0; j < 2000; j++) g.push({ j, s: "x" + j }); }
for (const o of old) new S(o, { v: o.i });
new S(JSON, { v: 7 });
for (let k = 0; k < G; k++) { const g = []; for (let j = 0; j < 2000; j++) g.push({ j, s: "y" + j }); }
let os = 0; for (const o of old) os += S.t(o).v;
r.push(os, S.t(JSON).v, S.has(JSON), S.has(old[5]), S.has({}), JSON.stringify(old[1]), Reflect.ownKeys(new M()).join(""));
out = r.join();`

// addPrivateWant is node's answer to addPrivateSrc after the prefix that sets its N iterations and G
// rounds of garbage: a full run and the short one GC stress takes.
var addPrivateWant = map[string]string{
	"var N = 20000, G = 40;\n": `601930000,8019200,ac,big,40,ne,fr,fn,arr,2,TypeError,TypeError,1,TypeError,1,TypeError,1,19900,7,true,true,false,{"i":1},ac`,
	"var N = 300, G = 2;\n":    `163950,2088,ac,big,40,ne,fr,fn,arr,2,TypeError,TypeError,1,TypeError,1,TypeError,1,19900,7,true,true,false,{"i":1},ac`,
}

// TestAddPrivateKernel: private elements install in machine code (handAddPrivate) on every tier and
// shape setting, with the heap's layouts checked at each collection when shapes are on. Of the full
// run's 400,000 adds, the objects the kernel leaves to the bytecode tier (JSON among them: tenured
// and not remembered) hand off, with the allocation buffer's refills and each shape edge's first
// object.
func TestAddPrivateKernel(t *testing.T) {
	const full, short = "var N = 20000, G = 40;\n", "var N = 300, G = 2;\n"
	if got, want := runToOut(t, full+addPrivateSrc, false), addPrivateWant[full]; got != want {
		t.Fatalf("bytecode %q\nnode     %q", got, want)
	}
	for _, shapes := range []bool{false, true} {
		restore := SetShapesForTest(shapes)
		restoreCheck := SetLayoutCheckForTest(shapes)
		got, census := runCensused(t, full+addPrivateSrc)
		if want := addPrivateWant[full]; got != want {
			t.Errorf("native shapes=%v %q\nnode %q", shapes, got, want)
		}
		if n := census["ADDPRIVATE"]; n > 600 && boundsHold() {
			t.Errorf("shapes=%v: %d ADDPRIVATE handed off, want at most 600", shapes, n)
		}
		if got, want := runToOutStress(t, short+addPrivateSrc), addPrivateWant[short]; got != want {
			t.Errorf("native GC stress shapes=%v %q\nnode %q", shapes, got, want)
		}
		restoreCheck()
		restore()
	}
}
