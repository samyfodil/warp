//go:build amd64 || arm64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// A derived constructor runs its baseline code when constructed from native code: super() binds the
// `this` the frame holds, with a JS parent's arguments and a host parent's (Map), field initializers
// run, an arrow sees `this`, new.target is the class new named, an object returned overrides `this`,
// and the TypeError of a primitive returned, the ReferenceError of no super(), of a second super()
// and of `this` read before super() (in a super[super()] key's order too) are thrown as on the
// bytecode tier. (A constructor whose arrow sees `this` links no
// baseline code yet; it runs on the bytecode tier.)
//
// Ablate: drop construct's derived arm; no derived constructor runs on baseline code. Or drop
// baseline's readsThis; `this` read before super() reads undefined.
func TestBaselineDerivedConstructors(t *testing.T) {
	const src = `
class A { constructor(v) { this.v = v; } }
class B extends A { constructor(v) { super(v + 1); this.w = this.v * 2; } }
class Frame extends Map { constructor(k, v) { super(); this.set(k, v); } }
class F extends A { x = 3; constructor() { super(1); this.y = this.x + this.v; } }
class Arrow extends A { constructor() { var f = () => this.v; super(5); this.z = f(); } }
class NT extends A { constructor() { super(0); this.nt = new.target === NT; } }
class Obj extends A { constructor() { super(1); return { o: 9 }; } }
class Prim extends A { constructor() { super(1); return 3; } }
class None extends A { constructor() { } }
class Twice extends A { constructor() { super(1); super(2); } }
class Early extends A { constructor() { this.x = 1; super(1); } }
class Key extends A { constructor() { super[super(1)] = 2; } }
function err(C) { try { new C(); return "none"; } catch (e) { return e.constructor.name; } }
function once() {
  var b = new B(4), m = new Frame("k", 7), f = new F(), a = new Arrow(), n = new NT(), o = new Obj();
  return [b.v, b.w, m.get("k"), m instanceof Map, f.y, a.z, n.nt, o.o, err(Prim), err(None), err(Twice), err(Early), err(Key)].join(",");
}
function all() { var r; for (var i = 0; i < 20; i++) r = once(); return r; }
all`
	run := func(t *testing.T, native bool) (string, uint64) {
		t.Helper()
		var opts []Option
		if native {
			opts = append(opts, WithNative())
		}
		p := compileProgram(t, src)
		v := New(mem.New(1<<24, 1<<18), opts...)
		if native {
			if err := v.LoadProgram(p); err != nil {
				t.Fatal(err)
			}
		} else if err := v.LoadProgram(p); err != nil {
			t.Fatal(err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		all, err := v.Run()
		if err != nil {
			t.Fatal(err)
		}
		r, err := v.Call(all, all, nil)
		if err != nil {
			t.Fatal(err)
		}
		return v.ToString(r), v.derivedBaselineRuns
	}
	want, _ := run(t, false)
	if want != "5,10,7,true,4,5,true,9,TypeError,ReferenceError,ReferenceError,ReferenceError,ReferenceError" {
		t.Fatalf("the bytecode tier answers %q", want)
	}
	defer SetBaselineForTest(true)()
	got, runs := run(t, true)
	if got != want {
		t.Fatalf("baseline answers %q; the bytecode tier %q", got, want)
	}
	// Twenty rounds of the eleven derived constructions, Arrow's among them: every baseline frame
	// has its function's metadata reserve, the slot of `this` an arrow captures included. Go enters
	// Arrow's every time (its this box keeps it off handConstruct, markDerivedEnter) and each other's
	// at its first construct only: machine code's construct enters the other nineteen.
	if runs != 20+10 {
		t.Fatalf("%d derived constructors ran on baseline code from Go, want %d", runs, 20+10)
	}
}
