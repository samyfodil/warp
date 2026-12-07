//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestFieldInitConstruct: a base class with instance elements runs them from its own body
// (FuncProto.FieldInitsInBody), so its construct is a plain one the construct kernel enters with the
// object it allocates. The fields run in order before a parameter default reads them, private fields
// and methods, new.target undefined in an initializer, an arrow capturing this, a throwing initializer,
// a base under super() before the derived class's fields, and Reflect.construct with another
// new.target give what node v26.0.0 prints, in the bytecode tier and in machine code, where the
// constructs of the base class are not handed off.
func TestFieldInitConstruct(t *testing.T) {
	src := `var out = ""; var log = [];
class A { x = (log.push("x"), 1); #p = 2; y = this.x + this.#p; static s = 9; nt = new.target; f = () => this.x;
  constructor(a = (log.push("default:" + this.y), 7)) { this.a = a; log.push("body"); }
  #m() { return this.#p * 10; } get pm() { return this.#m(); } }
class T { t = (() => { if (globalThis.boom) throw new Error("boom"); return 1; })(); }
class D extends A { z = this.y * 2; constructor() { super(3); log.push("derived"); } }
function Other() {}
Other.prototype = Object.create(A.prototype);
function f(n) { let s = 0, last;
  for (let i = 0; i < n; i++) { last = new A(); s += last.x + last.y + last.a + last.pm + last.f(); }
  log.length = 0; const a = new A(); const r = [log.join("|")]; log.length = 0;
  const d = new D(); r.push(log.join("|"), d.z, d.a, Object.getPrototypeOf(d) === D.prototype, d.nt === undefined);
  const o = Reflect.construct(A, [5], Other); r.push(Object.getPrototypeOf(o) === Other.prototype, o.a, o.y, o.pm);
  globalThis.boom = true; try { new T(); r.push("no"); } catch (e) { r.push(e.message); } globalThis.boom = false;
  r.push(new T().t, s, Object.keys(a).join(","), a.nt === undefined, A.s);
  return r.join(); }
for (var i = 0; i < 3; i++) out = f(5000);
`
	const want = "x|default:3|body,x|body|derived,6,3,true,true,true,5,3,20,boom,1,160000,x,y,nt,f,a,true,9"
	if got := runToOut(t, src, false); got != want {
		t.Fatalf("bytecode %q\nnode %q", got, want)
	}
	n := 0
	ZZBaselineStepHook = func(op bytecode.Op) {
		if op == bytecode.OpConstruct {
			n++
		}
	}
	got := runToOut(t, src, true)
	ZZBaselineStepHook = nil
	if got != want {
		t.Fatalf("native %q\nnode %q", got, want)
	}
	if n > 60 && boundsHold() {
		t.Fatalf("%d constructs handed off, want at most 60", n)
	}
}
