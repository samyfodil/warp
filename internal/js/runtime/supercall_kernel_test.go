//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestSuperCallKernel: super(args) in a derived constructor runs its kernel for a JavaScript base
// constructor and for a builtin base that constructs in machine code (Map, Set, WeakMap), binding
// this to what the base returned or to the instance of new.target's prototype: an object returned,
// a primitive ignored, a second super() (a ReferenceError after the base ran), a throwing base
// leaving this unbound, new.target through levels and Reflect.construct, and the cases that hand
// off (an iterable, Error, field initializers, a this box, eval, a function base, a changed
// prototype). A hot super() needs no handoff. The want is what node v26.0.0 prints.
func TestSuperCallKernel(t *testing.T) {
	runTierStringCases(t, []tierStringCase{{"supercall", `(function () {
var out = [], i, n = 0;
class A { constructor(x) { this.x = x; n++; } }
class B extends A { constructor(x) { super(x, 9); this.y = 2; } }
for (i = 0; i < 50; i++) { var b = new B(i); n += b.x + b.y; }
out.push(n, b instanceof B, b instanceof A, Object.getPrototypeOf(b) === B.prototype, Object.keys(b).join());
class R { constructor() { return {r: 1}; } }
class S extends R { constructor() { var v = super(); this.s = v === this; } }
var s = new S(); out.push(JSON.stringify(s), s instanceof S);
class P0 { constructor() { this.p = 1; return 5; } }
class P1 extends P0 { constructor() { super(); } }
out.push(JSON.stringify(new P1()), new P1() instanceof P1);
var cnt = 0;
class T0 { constructor() { cnt++; } }
class T1 extends T0 { constructor() { super(); try { super(); } catch (e) { out.push(e.constructor.name); } } }
new T1(); out.push(cnt);
class E0 { constructor(t) { if (t) throw new Error("boom"); this.e = 1; } }
class E1 extends E0 { constructor() { try { super(true); } catch (e) { out.push(e.message); } try { this.z = 1; } catch (e) { out.push(e.constructor.name); } super(false); } }
out.push(JSON.stringify(new E1()));
class N { constructor() { this.nt = new.target.name; } }
class M extends N { constructor() { super(); } }
class L extends M { constructor(a) { super(a); this.l = a; } }
out.push(new M().nt, JSON.stringify(new L(4)), new L(1) instanceof N);
function Other() {}
var r = Reflect.construct(B, [7], Other); out.push(Object.getPrototypeOf(r) === Other.prototype, r.x, r.y);
class SM extends Map { constructor(i) { super(i); } }
var m = new SM(); m.set("k", 1); out.push(m instanceof SM, m instanceof Map, m.size, m.get("k"), new SM([[1, 2], [3, 4]]).size, new SM(null).size);
class SS extends Set { constructor() { super(); } }
var ss = new SS(); ss.add(1).add(1); out.push(ss.size, ss instanceof SS);
class WM extends WeakMap { constructor() { super(); } }
var wm = new WM(), key = {}; wm.set(key, 3); out.push(wm.get(key), wm instanceof WM);
class ER extends Error { constructor(msg) { super(msg); } }
var er = new ER("bad"); out.push(er.message, er instanceof ER, er instanceof Error);
class F extends A { f = 1; constructor() { super(1); } }
out.push(JSON.stringify(new F()));
class G extends A { constructor() { const f = () => this; super(3); this.g = f() === this; } }
out.push(JSON.stringify(new G()));
class P { constructor(...a) { this.a = a; } }
class Q extends P { constructor() { super(1, 2, 3); } }
out.push(JSON.stringify(new Q()));
class D0 { constructor(a = 5, b) { this.v = a + (b === undefined ? 0 : b); } }
class D1 extends D0 { constructor(k) { if (k) super(k, 1); else super(); } }
out.push(new D1(2).v, new D1(0).v);
class X extends A { constructor() { super(eval("1")); } }
out.push(new X().x);
var Base = function (v) { this.v = v; };
class FB extends Base { constructor() { super(8); } }
out.push(new FB().v, new FB() instanceof Base);
class NoSuper extends A { constructor() { } }
try { new NoSuper(); } catch (e) { out.push(e.constructor.name); }
class Nul extends null { constructor() { super(); } }
try { new Nul(); } catch (e) { out.push(e.constructor.name); }
class Ch extends A { constructor() { super(1); } }
Object.setPrototypeOf(Ch, function (v) { this.changed = true; });
out.push(JSON.stringify(new Ch()));
return JSON.stringify(out);
})()`,
		`[1375,true,true,true,"x,y","{\"r\":1,\"s\":true}",false,"{\"p\":1}",true,"ReferenceError",2,"boom","ReferenceError","{\"e\":1}","M","{\"nt\":\"L\",\"l\":4}",true,true,7,2,true,true,1,1,2,0,1,true,3,true,"bad",true,true,"{\"x\":1,\"f\":1}","{\"x\":3,\"g\":true}","{\"a\":[1,2,3]}",3,5,1,8,true,"ReferenceError","TypeError","{\"changed\":true}"]`}})
	p := compileProgram(t, `class A { constructor(x) { this.x = x; } }
class B extends A { constructor(x) { super(x); } }
class SM extends Map { constructor() { super(); } }
function run() { var n = 0; for (var i = 0; i < 200; i++) { n += new B(i).x + new SM().size; } return n; } run()`)
	want := runGetPropProgram(t, p, false)
	n := 0
	ZZBaselineStepHook = func(op bytecode.Op) {
		if op == bytecode.OpSuperCall {
			n++
		}
	}
	got := runGetPropProgram(t, p, true)
	ZZBaselineStepHook = nil
	if got != want || n > 4 {
		t.Fatalf("native %q, bytecode %q, %d super calls handed off", got, want, n)
	}
}
