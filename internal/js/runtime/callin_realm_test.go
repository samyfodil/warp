package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// callInRealmVM is a VM with builtins and a second realm, other holding that realm's sort
// comparator, a function telling whose realm its array literals are made in, and its Array.
func callInRealmVM(t testing.TB, native bool) *VM {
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
	other, err := v.EvalInRealm(g.Ref(), `[function (x, y) { return x - y; },
		function () { return (this === globalThis) + ':' + (Object.getPrototypeOf([]) === Array.prototype); }, Array]`)
	if err != nil {
		t.Fatalf("EvalInRealm: %v", err)
	}
	if err := v.DefineGlobal("other", other); err != nil {
		t.Fatal(err)
	}
	return v
}

// TestCallInOtherRealm: builtins that call back into script, with another realm made, run a callback
// of the running realm and one of the other each in its own realm, hot or not: the other's array
// literals are its own and its this, left undefined, its own global object.
func TestCallInOtherRealm(t *testing.T) {
	const src = `(function () {
var otherCmp = other[0], otherProbe = other[1], out = [], i, a, b;
var mine = function (x, y) { return x - y; };
var mineProbe = function () { return (this === globalThis) + ':' + (Object.getPrototypeOf([]) === Array.prototype); };
for (i = 0; i < 300; i++) {
  a = [3, 1, 2]; a.sort(mine);
  b = [6, 4, 5]; b.sort(otherCmp);
  out[0] = [1].map(otherProbe)[0];
  out[1] = [1].map(mineProbe)[0];
}
out.push(a.join(), b.join());
return out.join();
})()`
	const want = "true:true,true:true,1,2,3,4,5,6"
	for _, native := range []bool{false, true} {
		v := callInRealmVM(t, native)
		got, err := v.EvalScript(src)
		if err != nil {
			t.Fatalf("native=%v: %v", native, err)
		}
		if s := v.ToString(got); s != want {
			t.Fatalf("native=%v: got %q, want %q", native, s, want)
		}
	}
}

// BenchmarkSortComparatorTwoRealms sorts with a comparator of the running realm while another realm
// exists.
func BenchmarkSortComparatorTwoRealms(b *testing.B) {
	v := callInRealmVM(b, true)
	if _, err := v.EvalScript(`var cmp = function (x, y) { return x - y; }, base = [];
for (var i = 0; i < 1000; i++) base.push((i * 7919) % 1000);`); err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for range b.N {
		if _, err := v.EvalScript(`base.slice().sort(cmp)`); err != nil {
			b.Fatal(err)
		}
	}
}
