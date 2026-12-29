//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// TestArrayFromPendingRoots: a run of Array.from's kernel that machine code made again past a
// callback, and that leaves the call to Go (the store into an array a collection aged needs Go's
// barrier), holds the new array and the callback's answer only in the header words until Go takes
// the run (docs/94). A collection at the host call's entry keeps both. age() is a full collection
// from the callback, which ages the array, and asks for another one at the next safe point: the
// host call. A freed cell is poisoned, so an element the collection lost reads wrong.
func TestArrayFromPendingRoots(t *testing.T) {
	p := compileProgram(t, `class P { constructor(i) { this.i = i; this.s = "s" + i; } }
		function f(n, k) { return Array.from({length: n}, (v, i) => { const p = new P(i); if (i === k) age(); return p; }); }
		f(4, -1);
		var bad = 0, n = 0;
		for (var r = 0; r < 4; r++) {
			var a = f(300, 100 + r);
			for (var j = 0; j < 3000; j++) new P(j);
			for (var i = 0; i < a.length; i++) if (!(a[i] instanceof P) || a[i].i !== i || a[i].s !== "s" + i) bad++;
			n += a.length;
		}
		n + ":" + bad`)
	v := New(mem.New(1<<24, 1<<18), WithNative(), WithGenerational())
	if err := v.LoadProgram(p); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	age, err := v.DefineHostFunc(func(vm *VM, _ value.Value, _ []value.Value) (value.Value, error) {
		full := vm.gcFull
		vm.gcFull = true
		vm.collect()
		vm.gcFull = full
		vm.mem.RequestCollection()
		return value.Undefined, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := v.DefineGlobal("age", age); err != nil {
		t.Fatal(err)
	}
	v.mem.SetSweepPoison(true)
	r, err := v.Run()
	if err != nil {
		t.Fatal(err)
	}
	if got := v.ToString(value.Value(r)); got != "1200:0" {
		t.Fatalf("got %q, want %q", got, "1200:0")
	}
}
