package runtime

import (
	"fmt"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// TestPrivateEntryAt: private reads and writes through one hint per key answer what the lookup does
// on objects that hold the keys at different indexes: in another order, past many public properties
// (extension cells and a hash table), on a function object, and after a delete compacts the entries
// below one. A write of a key an object lacks adds it.
func TestPrivateEntryAt(t *testing.T) {
	v := New(mem.New(1<<24, 1<<18))
	if err := v.LoadProgram(compileProgram(t, `0`)); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	keys := make([]uint32, 3)
	for i := range keys {
		k, err := v.PrivateKey(fmt.Sprintf("test.k%d", i))
		if err != nil {
			t.Fatal(err)
		}
		keys[i] = k
	}
	at := make([][2]uint32, len(keys))
	set := func(o value.Value, k int, x float64) {
		t.Helper()
		if err := v.SetPrivateAt(o, keys[k], value.Number(x), &at[k]); err != nil {
			t.Fatal(err)
		}
	}
	obj := func(publics int, order ...int) value.Value {
		t.Helper()
		o, err := v.newObject()
		if err != nil {
			t.Fatal(err)
		}
		for i := range publics {
			if err := v.setMember(o.Ref(), fmt.Sprintf("p%d", i), value.Number(float64(i))); err != nil {
				t.Fatal(err)
			}
		}
		for _, k := range order {
			set(o, k, float64(100*publics+k))
		}
		return o
	}
	fn, err := v.DefineHostFunc(func(*VM, value.Value, []value.Value) (value.Value, error) { return value.Undefined, nil })
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []int{2, 0} {
		set(fn, k, float64(7000+k))
	}
	objs := []value.Value{obj(0, 0, 1, 2), obj(0, 2, 1, 0), obj(30, 1, 0, 2), obj(5, 0, 2), fn}
	want := func(o value.Value, k int) (float64, bool) {
		box, ok := v.privateEntry(o.Ref(), keys[k])
		if !ok {
			return 0, false
		}
		return v.readBox(box).Number(), true
	}
	check := func(round string) {
		t.Helper()
		for i := range 4 {
			for oi, o := range objs {
				for k := range keys {
					w, wok := want(o, (k+i)%3)
					g, gok := v.GetPrivateAt(o, keys[(k+i)%3], &at[(k+i)%3])
					if gok != wok || (gok && g.Number() != w) {
						t.Fatalf("%s: object %d key %d: got %v %v, want %v %v", round, oi, (k+i)%3, g, gok, w, wok)
					}
				}
			}
		}
	}
	check("first")
	if !v.deleteProp(objs[3].Ref(), v.internKeyRef(t, "p1")) {
		t.Fatal("delete p1 failed")
	}
	check("after a delete")
	set(objs[3], 1, 42)
	if g, ok := v.GetPrivateAt(objs[3], keys[1], &at[1]); !ok || g.Number() != 42 {
		t.Fatalf("an added key reads %v %v", g, ok)
	}
	check("after an add")
}

func (vm *VM) internKeyRef(t *testing.T, s string) uint32 {
	t.Helper()
	k, err := vm.internPropKey(s)
	if err != nil {
		t.Fatal(err)
	}
	return k
}
