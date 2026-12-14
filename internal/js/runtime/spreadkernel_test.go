//go:build amd64 || arm64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

// TestSpreadKernelFromGo: Go's CopyDataProperties runs a literal's spread kernel for a plain source
// into a young plain target Go made (NewObject's full cell), a key the target has taking the value
// in place; a source or target the kernel hands off (a canonical index key, a string, more keys than
// it appends, a literal's smaller cell) is left as it was, and opSpread copies it. Every row ends as
// { ...target, ...source } does.
//
// Ablate: spreadKernel returns false; the kernel rows fail.
func TestSpreadKernelFromGo(t *testing.T) {
	v := runShapes(t, `var fresh = (o) => o, hasA = (o) => { o.a = 0; o.z = 9; return o; }, literal = () => ({});
var shape = (o) => Reflect.ownKeys(o).map((k) => String(k) + "=" + String(o[k])).join();
var s0 = {a: 1, b: "x", c: null}, s1 = {}, s2 = {a: 2, d: 4}, s3 = {g: 1, 5: 2}, s4 = "hi", s5 = 42;
var s6 = Object.fromEntries(Array.from({length: 40}, (_, i) => ["k" + i, i]));
var s7 = Object.defineProperty({p: 1}, "q", {value: 2, enumerable: false});
var want6 = shape({...s6});`)
	global := func(name string) value.Value {
		g, err := v.getMember(v.globalObj, name)
		if err != nil {
			t.Fatal(err)
		}
		return g
	}
	str := func(x value.Value) string {
		if !x.IsString() {
			t.Fatalf("not a string: %v", x)
		}
		return v.mem.ReadString(x.Ref())
	}
	shape := global("shape")
	for _, c := range []struct {
		src, target string
		kernel      bool
		want        string
	}{
		{"s0", "fresh", true, "a=1,b=x,c=null"},
		{"s1", "fresh", true, ""},
		{"s2", "hasA", true, "a=2,z=9,d=4"},
		{"s3", "fresh", false, "5=2,g=1"},
		{"s4", "fresh", false, "0=h,1=i"},
		{"s5", "hasA", true, "a=0,z=9"},
		{"s6", "fresh", false, str(global("want6"))},
		{"s7", "fresh", true, "p=1"},
		{"s0", "literal", false, "a=1,b=x,c=null"},
	} {
		made, err := v.newObject()
		if err != nil {
			t.Fatal(err)
		}
		target, err := v.Call(global(c.target), value.Undefined, []value.Value{made})
		if err != nil {
			t.Fatal(err)
		}
		src := global(c.src)
		if v.spreadKernel(target, src) {
			if !c.kernel {
				t.Fatalf("%s into %s: the kernel answered a source it hands off", c.src, c.target)
			}
		} else {
			if c.kernel {
				t.Fatalf("%s into %s: the kernel handed off", c.src, c.target)
			}
			if err := v.CopyDataProperties(target, src); err != nil {
				t.Fatal(err)
			}
		}
		got, err := v.Call(shape, value.Undefined, []value.Value{target})
		if err != nil {
			t.Fatal(err)
		}
		if s := str(got); s != c.want {
			t.Fatalf("%s into %s: %q, want %q", c.src, c.target, s, c.want)
		}
	}
}
