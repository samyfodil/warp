//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// TestShapeAppendHandoffs counts what appends in machine code hand to the bytecode tier with shapes
// on. Objects gaining keys their shapes have edges for hand off only the first object's edges; once a
// tree's budget is spent and its root closed, an append the root has no edge for demotes in machine
// code instead of handing off for every object.
func TestShapeAppendHandoffs(t *testing.T) {
	defer SetShapesForTest(true)()
	for _, c := range []struct {
		name, setup, src string
		most             int
	}{
		{"known edges", `0`,
			`function mk(i) { var o = new Object(); o.x = i; o.y = i; o.z = i; return o; }
			 var s = 0; for (var i = 0; i < 300; i++) s += mk(i).z; s`, 3},
		{"closed root", `for (var i = 0; i < 4200; i++) { var o = new Object(); o["k" + i] = i; }`,
			`function mk(i) { var o = new Object(); o.fresh = i; return o; }
			 var s = 0; for (var j = 0; j < 300; j++) s += mk(j).fresh; s`, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			v := New(mem.New(1<<24, 1<<18), WithNative())
			if err := v.LoadProgram(compileProgram(t, c.setup+"; count();\n"+c.src)); err != nil {
				t.Fatal(err)
			}
			if err := v.InstallBuiltins(); err != nil {
				t.Fatal(err)
			}
			n, counting := 0, false
			count, err := v.DefineHostFunc(func(*VM, value.Value, []value.Value) (value.Value, error) {
				counting = true
				return value.Undefined, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := v.DefineGlobal("count", count); err != nil {
				t.Fatal(err)
			}
			ZZBaselineStepHook = func(op bytecode.Op) {
				if counting && op == bytecode.OpSetProp {
					n++
				}
			}
			got, err := v.Run()
			ZZBaselineStepHook = nil
			if err != nil {
				t.Fatal(err)
			}
			if want := 300 * 299 / 2; c.name == "closed root" && got.Number() != float64(want) {
				t.Fatalf("sum %v, want %d", got, want)
			}
			if n > c.most {
				t.Fatalf("%d appends handed off, want at most %d", n, c.most)
			}
		})
	}
}
