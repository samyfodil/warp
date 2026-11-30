//go:build amd64 || arm64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// TestJSCoreArrayBarrier runs push, fill and unshift on an array whose cells lie below the tenure
// boundary the machine code reads (a user array is young in a test VM, so the boundary is moved above
// it): a store of a reference into the elements cell, and the new elements cell a push past the
// capacity gives the array, ask for mem.Barrier of the cell it lands in (CallBarrier) before they
// write, and then run through the builtin's host function to the same array as without it.
func TestJSCoreArrayBarrier(t *testing.T) {
	const slack = "var a = [1, 2, 3, 'x']; a.push(5); a.pop(); a.pop()"
	const full = "var a = [1, 2, 3, 'x']"
	for _, c := range []struct {
		name, setup string
		k           jitcore.HandKernel
		host        HostFunc
		args        []string
		object      bool
		want        string
	}{
		{"push", slack, jitcore.GenArrayPush, arrayPrototypePushFn, []string{"'young'"}, false, "1|2|3|young"},
		{"fill", slack, jitcore.GenArrayFill, arrayPrototypeFillFn, []string{"'young'", "1", "2"}, false, "1|young|3"},
		{"push past the capacity", full, jitcore.GenArrayPush, arrayPrototypePushFn, []string{"'young'"}, true, "1|2|3|x|young"},
		{"unshift", slack, jitcore.GenArrayUnshift, arrayPrototypeUnshiftFn, []string{"'young'"}, false, "young|1|2|3"},
	} {
		vm := kbuildVM(t)
		coreEval(t, vm, c.setup)
		get := func(name string) value.Value {
			v, err := vm.getMember(vm.globalObj, name)
			if err != nil {
				t.Fatal(err)
			}
			return v
		}
		a := get("a")
		var args []value.Value
		for _, src := range c.args {
			args = append(args, coreEval(t, vm, src))
		}
		cell := mem.Ref(vm.arrayElements(a.Ref()))
		if c.object {
			cell = mem.Ref(a.Ref())
		}
		mirror := mem.Ref(vm.sweepMirrorRef)
		boundary := vm.mem.ReadU32(mirror, 8)
		vm.mem.WriteU32(mirror, 8, 1<<31-1)
		region := append([]value.Value{a, value.Undefined}, args...)
		vm.mem.WriteUint64(mem.HdrCoreOut, uint64(coreout.InGo))
		vm.mem.WriteUint64(mem.HdrCoreResume, 0)
		declined := jitcore.Call(c.k, vm.mem.Bytes(), region, len(args))
		w := vm.mem.ReadUint64(mem.HdrCoreOut)
		if !declined || coreout.Out(uint32(w)) != coreout.OutCall || coreout.Call(w>>32) != coreout.CallBarrier {
			t.Fatalf("%s: the machine code did not ask for the barrier (declined %v, outcome %#x)", c.name, declined, w)
		}
		if got := mem.Ref(vm.mem.ReadUint64(mem.HdrCoreCallY + 8)); got != cell {
			t.Fatalf("%s: the barrier is asked of cell %d, want %d", c.name, got, cell)
		}
		vm.mem.WriteU32(mirror, 8, boundary)
		if _, err := c.host(vm, a, args); err != nil {
			t.Fatal(err)
		}
		if got := vm.toString(coreEval(t, vm, "a.join('|')")); got != c.want {
			t.Fatalf("%s: a is %q, want %q", c.name, got, c.want)
		}
	}
}
