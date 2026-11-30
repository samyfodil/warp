//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestDerivedConstructKernel: new of a derived class runs in machine code after its first construct
// marks it (markDerivedEnter): new.target, an object, a primitive (a TypeError) or nothing returned,
// a missing super() (a ReferenceError), a throw, and the classes that keep the Go construct (a try,
// arguments, a this box) give what node gives; a hot derived construct needs no handoff. Each class
// is constructed three times, so the later constructs take the kernel. The want is what node v26.0.0
// prints.
func TestDerivedConstructKernel(t *testing.T) {
	runTierStringCases(t, []tierStringCase{{"derived", `(function () {
var out = [], i;
function many(f) { var r = []; for (var k = 0; k < 3; k++) { try { r.push(f(k)); } catch (e) { r.push(e.constructor.name); } } return r.join("/"); }
class A { constructor(x) { this.x = x; } }
class B extends A { constructor(x) { super(x); this.nt = new.target === B; } }
out.push(many(function (k) { var b = new B(k); return JSON.stringify(b) + (b instanceof B) + (Object.getPrototypeOf(b) === B.prototype); }));
class RO extends A { constructor(k) { super(1); if (k == 1) return {o: k}; } }
out.push(many(function (k) { return JSON.stringify(new RO(k)); }));
class RP extends A { constructor(k) { super(1); if (k == 1) return 5; } }
out.push(many(function (k) { return JSON.stringify(new RP(k)); }));
class NS extends A { constructor(k) { if (k == 2) super(2); } }
out.push(many(function (k) { return JSON.stringify(new NS(k)); }));
class NO extends A { constructor(k) { if (k == 1) return {n: 1}; } }
out.push(many(function (k) { return JSON.stringify(new NO(k)); }));
class TC extends A { constructor(k) { try { super(k); } finally { this.f = 1; } } }
out.push(many(function (k) { return JSON.stringify(new TC(k)); }));
class AR extends A { constructor() { super(arguments.length); this.a = arguments[0]; } }
out.push(many(function (k) { return JSON.stringify(new AR(k, 2)); }));
class DF extends A { }
out.push(many(function (k) { return JSON.stringify(new DF(k)); }));
class C3 extends B { constructor(k) { super(k + 10); this.c = 3; } }
out.push(many(function (k) { var c = new C3(k); return JSON.stringify(c) + (c instanceof A); }));
class SM extends Map { constructor(e) { super(e); } }
out.push(many(function (k) { var m = new SM(k == 1 ? [[1, 2]] : undefined); m.set("a", k); return m.size + ":" + (m instanceof SM); }));
var E = class extends A { constructor() { super("e"); } };
out.push(many(function () { return new E().x; }));
class TH extends A { constructor(k) { super(k); if (k == 1) throw new Error("t" + k); } }
out.push(many(function (k) { return new TH(k).x; }));
class OB extends A { constructor() { super(1); return null; } }
out.push(many(function () { return new OB(); }));
class FN extends A { constructor(k) { super(k); return k == 0 ? function f() {} : undefined; } }
out.push(many(function (k) { return typeof new FN(k); }));
function Plain(v) { this.v = v; }
class PB extends Plain { constructor(v) { super(v * 2); } }
out.push(many(function (k) { return new PB(k).v; }));
class NT extends A { constructor() { super(new.target.name); } }
class NT2 extends NT { }
out.push(many(function (k) { return (k ? new NT2() : new NT()).x; }));
return JSON.stringify(out);
})()`,
		`["{\"x\":0,\"nt\":true}truetrue/{\"x\":1,\"nt\":true}truetrue/{\"x\":2,\"nt\":true}truetrue","{\"x\":1}/{\"o\":1}/{\"x\":1}","{\"x\":1}/TypeError/{\"x\":1}","ReferenceError/ReferenceError/{\"x\":2}","ReferenceError/{\"n\":1}/ReferenceError","{\"x\":0,\"f\":1}/{\"x\":1,\"f\":1}/{\"x\":2,\"f\":1}","{\"x\":2,\"a\":0}/{\"x\":2,\"a\":1}/{\"x\":2,\"a\":2}","{\"x\":0}/{\"x\":1}/{\"x\":2}","{\"x\":10,\"nt\":false,\"c\":3}true/{\"x\":11,\"nt\":false,\"c\":3}true/{\"x\":12,\"nt\":false,\"c\":3}true","1:true/2:true/1:true","e/e/e","0/Error/2","TypeError/TypeError/TypeError","function/object/object","0/2/4","NT/NT2/NT2"]`}})
	p := compileProgram(t, `class A { constructor(x) { this.x = x; } }
class B extends A { constructor(x) { super(x); this.y = 1; } }
class SM extends Map { constructor() { super(); } }
function run() { var n = 0; for (var i = 0; i < 200; i++) { n += new B(i).x + new SM().size; } return n; } run()`)
	want := runGetPropProgram(t, p, false)
	n := 0
	ZZBaselineStepHook = func(op bytecode.Op) {
		if op == bytecode.OpConstruct || op == bytecode.OpReturn {
			n++
		}
	}
	got := runGetPropProgram(t, p, true)
	ZZBaselineStepHook = nil
	if got != want || n > 8 {
		t.Fatalf("native %q, bytecode %q, %d constructs or returns handed off", got, want, n)
	}
}
