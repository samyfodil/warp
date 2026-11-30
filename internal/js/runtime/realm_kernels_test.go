package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/mem"
)

// TestCrossRealmKernelResults: a builtin of another realm called from machine code, warmed so the call
// site runs its kernel, makes its objects of its own realm and throws its own realm's errors (10.3.1:
// a built-in runs in its [[Realm]]), as when Go runs it.
func TestCrossRealmKernelResults(t *testing.T) {
	src := `(function () {
var O = other.Object, A = other.Array;
var checks = {
  gopd: function () { return O.getPrototypeOf(O.getOwnPropertyDescriptor({x: 1}, 'x')) === O.prototype; },
  reflectGopd: function () { return O.getPrototypeOf(other.Reflect.getOwnPropertyDescriptor({x: 1}, 'x')) === O.prototype; },
  split: function () { return O.getPrototypeOf(other.String.prototype.split.call('a,b', ',')) === A.prototype; },
  setFromHex: function () { return O.getPrototypeOf(new other.Uint8Array(4).setFromHex('ab')) === O.prototype; },
  fromHex: function () { return O.getPrototypeOf(other.Uint8Array.fromHex('ab')) === other.Uint8Array.prototype; },
  concat: function () { return O.getPrototypeOf(A.prototype.concat.call([1], [2])) === A.prototype; },
  slice: function () { return O.getPrototypeOf(A.prototype.slice.call(new A(1, 2, 3), 1)) === A.prototype; },
  typedArray: function () { return O.getPrototypeOf(new other.Uint8Array(4)) === other.Uint8Array.prototype; },
  keys: function () { return O.getPrototypeOf(O.keys({x: 1})) === A.prototype; },
  raise: function () { try { other.Reflect.getPrototypeOf(1); } catch (e) { return e instanceof other.TypeError; } return false; },
  push: function () { var a = [1]; A.prototype.push.call(a, 2, 3); return a.length === 3 && a[2] === 3; }
};
var out = [];
for (var k in checks) {
  var ok = true;
  for (var i = 0; i < 3000; i++) ok = checks[k]() && ok;
  if (!ok) out.push(k);
}
return out.join() || 'ok';
})()`
	p := compileProgram(t, src)
	for _, c := range []struct {
		name string
		opts []Option
	}{{"bytecode", nil}, {"native", []Option{WithNative()}}, {"native shapes", []Option{WithNative(), WithShapes()}}} {
		v := New(mem.New(1<<24, 1<<18), c.opts...)
		if err := v.LoadProgram(p); err != nil {
			t.Fatal(err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		g, err := v.CreateRealm()
		if err != nil {
			t.Fatal(err)
		}
		if err := v.DefineGlobal("other", g); err != nil {
			t.Fatal(err)
		}
		got, err := v.Run()
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if s := v.ToString(got); s != "ok" {
			t.Errorf("%s: wrong realm: %s", c.name, s)
		}
	}
}

// TestKernelsOwnRealm: a kernel that reads the running realm's words to make objects or raise of its
// realm checks the call is of its realm; push and unshift read them only for a chain proof that holds
// in any realm, and take no check on their hot path.
func TestKernelsOwnRealm(t *testing.T) {
	for name, want := range map[string]bool{
		"ObjectGetOwnPropertyDescriptor": true, "StringSplit": true, "ArrayConcat": true, "Uint8ArrayNew": true,
		"Uint8ArraySetFromHex": true, "ArrayPush": false, "ArrayUnshift": false, "ObjectIsExtensible": false,
	} {
		d, ok := kbuild.Lookup(name)
		if !ok {
			t.Fatalf("no kernel %s", name)
		}
		if got := d.OwnRealm(); got != want {
			t.Errorf("%s: own realm check %v, want %v", name, got, want)
		}
	}
}
