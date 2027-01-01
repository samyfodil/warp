package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
	"github.com/samyfodil/warp/internal/value"
)

// TestNativeAllocMovesOn: machine code whose allocation buffer runs out moves it on to the refill
// batch's next block itself (jitcore labRefill), so a loop that allocates through the holes a
// collection left hands off to Go once per batch, not once per hole: the NEWOBJECT kernel's births
// ({}) and a planned literal's template births ({a: i, b: 2}).
func TestNativeAllocMovesOn(t *testing.T) {
	// The second tier's births do not pass the NEWOBJECT kernel.
	defer SetTier2ForTest("", 0)()
	const src = `
	var keep = [];
	function churn(n) {
		for (var i = 0; i < n; i++) {
			var o = {};
			if (i % 10 == 9) keep.push(o);
		}
	}
	function make(n) {
		var last;
		for (var i = 0; i < n; i++) last = {};
		return last;
	}
	function makeLit(n) {
		var last;
		for (var i = 0; i < n; i++) last = {a: i, b: 2};
		return last;
	}
	`
	ast, err := parser.Parse("refill.js", src)
	if err != nil {
		t.Fatal(err)
	}
	art, err := compiler.Compile(ast)
	if err != nil {
		t.Fatal(err)
	}
	handoffs := func(fn string, batch bool) int {
		defer mem.SetLABBatchForTest(batch)()
		vm := New(mem.New(1<<26, 1<<20), WithNative())
		defer vm.Close()
		if err := vm.LoadProgram(art); err != nil {
			t.Fatal(err)
		}
		if err := vm.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		if _, err := vm.Run(); err != nil {
			t.Fatal(err)
		}
		call := func(name string, n float64) {
			if _, err := vm.Call(ctxGlobal(t, vm, name), value.Undefined, []value.Value{value.Number(n)}); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
		}
		call("churn", 50000)
		vm.collect()
		n := 0
		ZZBaselineStepHook = func(op bytecode.Op) {
			if op == bytecode.OpNewObject {
				n++
			}
		}
		defer func() { ZZBaselineStepHook = nil }()
		call(fn, 20000)
		return n
	}
	for _, fn := range []string{"make", "makeLit"} {
		on, off := handoffs(fn, true), handoffs(fn, false)
		t.Logf("%s: NEWOBJECT handoffs: %d with the batch, %d without", fn, on, off)
		if boundsHold() && (off < 100 || on*4 > off) {
			t.Errorf("%s: NEWOBJECT handoffs: %d with the batch, %d without; want under a quarter", fn, on, off)
		}
	}
}
