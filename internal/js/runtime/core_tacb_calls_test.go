//go:build amd64 || arm64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// TestTypedArrayCallbackCount: the kernels make the callbacks the specification needs and no more,
// one for each call of the callback and one for each conversion of its answer they cannot make, and a
// filter whose species constructor changed makes one for the new array.
func TestTypedArrayCallbackCount(t *testing.T) {
	vm := New(mem.New(64<<20, 1<<18))
	if err := vm.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	if _, err := vm.EvalScript(`new Uint8Array(1).map(x => x); new Uint8Array(1).filter(x => x)`); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		arr, src, want string
		calls          uint64
	}{
		{`new Uint8Array([1, 2, 3])`, `a.map(x => x + 1).join()`, "2,3,4", 3},
		{`new Uint8Array([1, 2, 3])`, `a.map(x => x == 2 ? '9' : x).join()`, "1,9,3", 4},
		{`new Uint8Array([1, 2, 3])`, `a.filter(x => x > 1).join()`, "2,3", 3},
		{`new Uint8Array([1, 2, 3])`, `a.filter(x => true).join()`, "1,2,3", 3},
		{`new Uint8Array([1, 2, 3])`, `a.filter((x, i) => (a.constructor = Int16Array, true)).constructor.name`, "Int16Array", 4},
		{`new Uint8Array([1, 2, 3])`, `a.some(x => x > 0)`, "true", 1},
		{`new Uint8Array([1, 2, 3])`, `a.every(x => x > 0)`, "true", 3},
		{`new Uint8Array([1, 2, 3])`, `a.find(x => x == 2)`, "2", 2},
		{`new Uint8Array([1, 2, 3])`, `a.findIndex(x => x == 2)`, "1", 2},
		{`new Uint8Array([1, 2, 3])`, `a.findLast(x => x == 2)`, "2", 2},
		{`new Uint8Array([1, 2, 3])`, `a.findLastIndex(x => x == 3)`, "2", 1},
		{`new Uint8Array([1, 2, 3])`, `a.reduce((p, c) => p + c)`, "6", 2},
		{`new Uint8Array([1, 2, 3])`, `a.reduceRight((p, c) => p + c, 10)`, "16", 3},
		{`new Uint8Array(0)`, `a.map(x => x).length`, "0", 0},
		{`new Uint8Array([1, 2, 3])`, `a.forEach(x => x)`, "undefined", 3},
		{`new BigInt64Array([1n, 2n])`, `a.map(x => x * 2n).join()`, "2,4", 1},
	} {
		if _, err := vm.EvalScript("var a = " + c.arr); err != nil {
			t.Fatalf("%s: %v", c.arr, err)
		}
		before := vm.coreCalls
		v, err := vm.EvalScript(c.src)
		if err != nil {
			t.Fatalf("%s: %v", c.src, err)
		}
		if got := vm.toString(v); got != c.want {
			t.Errorf("%s: %q, want %q", c.src, got, c.want)
		}
		if got := vm.coreCalls - before; got != c.calls {
			t.Errorf("%s: %d callbacks, want %d", c.src, got, c.calls)
		}
	}
}

// TestTypedArrayCallbackRoots: every callback collects and allocates, so what the kernels carry from
// one run to the next (map's and filter's new array, reduce's accumulator, find's element) must be
// the roots the caller keeps.
func TestTypedArrayCallbackRoots(t *testing.T) {
	vm := kbuildVM(t)
	if err := vm.defineMethods(value.NewObject(vm.globalObj), map[string]HostFunc{
		"__gc": func(vm *VM, _ value.Value, _ []value.Value) (value.Value, error) {
			vm.collect()
			return value.Undefined, nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	coreEval(t, vm, `var a = new Uint8Array(40); for (var i = 0; i < 40; i++) a[i] = i; var junk;
		function churn(x) { __gc(); junk = []; for (var k = 0; k < 200; k++) junk.push(new Array(20).fill(x)); return x }
		new Uint8Array(1).map(x => x); new Uint8Array(1).filter(x => x)`)
	for _, c := range []struct{ src, want string }{
		{`a.map(x => churn(x) + 1).join()`, "1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,16,17,18,19,20,21,22,23,24,25,26,27,28,29,30,31,32,33,34,35,36,37,38,39,40"},
		{`a.filter((x, i) => churn(x) % 3 == 0).join()`, "0,3,6,9,12,15,18,21,24,27,30,33,36,39"},
		{`a.reduce((p, c) => (churn(c), p + c), 0)`, "780"},
		{`a.find(x => churn(x) == 39)`, "39"},
		{`a.findLastIndex(x => churn(x) == 3)`, "3"},
	} {
		if got := vm.toString(coreEval(t, vm, c.src)); got != c.want {
			t.Errorf("%s: %q, want %q", c.src, got, c.want)
		}
	}
}
