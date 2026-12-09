//go:build amd64 || arm64

package runtime

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// TestCoreNewTarget: new.target is machine code's read of the frame's slot, in a plain call, a
// construct, a class's and a derived class's constructor, Reflect.construct's third argument and an
// arrow function inside a constructor.
//
// Ablate: make OpLoadNewTarget's template hand off; every read is Go's.
func TestCoreNewTarget(t *testing.T) {
	v := New(mem.New(1<<24, 1<<18), WithNative(), WithHandoffCensus())
	if err := v.LoadProgram(compileProgram(t, `function F() { return new.target === undefined ? 'call' : new.target === F ? 'F' : 'other'; }
function G() { this.t = new.target; }
class A { constructor() { this.t = new.target; } }
class B extends A { constructor() { super(); this.u = new.target; } }
function H() { var f = () => new.target; this.t = f(); }
var out = [F(), new F() instanceof F, String(new G().t === G), new A().t === A, new B().t === B, new B().u === B,
  Reflect.construct(G, [], A).t === A, new H().t === H, F.call({})];
var n = 0;
for (var i = 0; i < 300; i++) if (new G().t === G) n++;
out.join() + '|' + n`)); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	got, err := v.Run()
	if err != nil {
		t.Fatal(err)
	}
	if s, want := v.ToString(got), "call,true,true,true,true,true,true,true,call|300"; s != want {
		t.Fatalf("got %q, want %q", s, want)
	}
	reads := 0
	for k, c := range v.HandoffCensus() {
		if strings.HasPrefix(k, "LOADNEWTARGET") {
			reads += c
		}
	}
	if reads > 20 {
		t.Errorf("%d new.target reads left to Go", reads)
	}
}
