//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
	"github.com/samyfodil/warp/internal/value"
)

// A kernel the arena has no room for collects and runs again when it resumed past a callback too: a
// push onto an old array resumes past its barrier, and its 4 MB grow needs the room of strings that
// died after they grew old, which only a full collection gives back, though nothing was allocated
// since the last one. That leaves the array to be barriered again, and the run past that callback
// asks for room anew, as the young budget's ceiling is back: not for twice the first request, which
// the arena does not have.
func TestResumedKernelCollectsForRoom(t *testing.T) {
	defer mem.SetYoungBudgetForTest(64 << 10)()
	prog, err := parser.Parse("test.js", `
		var a = [], junk = [];
		for (var i = 0; i < 1 << 17; i++) a.push(i);
		for (var j = 0; j < 11; j++) junk.push("x".repeat(1 << 20));
		age();
		junk.length = 5;
		a.push(1);
		a.length`)
	if err != nil {
		t.Fatal(err)
	}
	art, err := compiler.Compile(prog)
	if err != nil {
		t.Fatal(err)
	}
	v := New(mem.New(16<<20, 1<<18), WithNative(), WithGenerational())
	defer v.Close()
	if err := v.LoadProgram(art); err != nil {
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
		return value.Undefined, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := v.DefineGlobal("age", age); err != nil {
		t.Fatal(err)
	}
	got, err := v.Run()
	if err != nil {
		t.Fatal(err)
	}
	if s := v.ToString(got); s != "131073" {
		t.Fatalf("length %s, want 131073", s)
	}
}
