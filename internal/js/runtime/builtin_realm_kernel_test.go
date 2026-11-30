package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// TestNativeBuiltinsOtherRealm: native builtins that make an array make it in their own realm when
// another realm's code calls them (CreateArrayFromList and ArraySpeciesCreate run in the function's
// realm): another realm's Object.keys answers an array of that realm's Array.prototype, and its
// Array.prototype.splice on its own array a removed array of its own realm, on the bytecode tier and
// in machine code alike.
func TestNativeBuiltinsOtherRealm(t *testing.T) {
	const src = `(function () {
var keys = other[0], make = other[1], OtherArray = other[2], out = [], i, k, r, a;
for (i = 0; i < 100; i++) {
  k = keys({p: 1, q: 2});
  a = make();
  r = a.splice(0, 1);
}
out.push(Object.getPrototypeOf(k) === OtherArray.prototype, Object.getPrototypeOf(k) === Array.prototype, k.join());
out.push(Object.getPrototypeOf(r) === OtherArray.prototype, Object.getPrototypeOf(r) === Array.prototype, r[0].x, a.length);
k = Object.keys({s: 1}); r = [{y: 1}, {z: 2}].splice(1, 1);
out.push(Object.getPrototypeOf(k) === Array.prototype, Object.getPrototypeOf(r) === Array.prototype, r[0].z);
return out.join();
})()`
	const want = "true,false,p,q,true,false,1,2,true,true,2"
	for _, native := range []bool{false, true} {
		var opts []Option
		if native {
			opts = append(opts, WithNative())
		}
		v := New(mem.New(1<<24, 1<<18), opts...)
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		g, err := v.CreateRealm()
		if err != nil {
			t.Fatalf("CreateRealm: %v", err)
		}
		other, err := v.EvalInRealm(g.Ref(), "[Object.keys, function () { return [{x: 1}, {x: 2}, {x: 3}]; }, Array]")
		if err != nil {
			t.Fatalf("EvalInRealm: %v", err)
		}
		if err := v.DefineGlobal("other", other); err != nil {
			t.Fatal(err)
		}
		got, err := v.EvalScript(src)
		if err != nil {
			t.Fatalf("native=%v: %v", native, err)
		}
		if s := v.ToString(got); s != want {
			t.Fatalf("native=%v: got %q, want %q", native, s, want)
		}
	}
}
