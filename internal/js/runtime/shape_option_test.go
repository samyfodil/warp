package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// TestWithShapesPerVM: WithShapes turns hidden classes on for its VM only; a VM made beside it
// without the option shapes nothing, on both tiers.
func TestWithShapesPerVM(t *testing.T) {
	defer SetShapesForTest(false)()
	for _, native := range []bool{false, true} {
		shape := func(opts ...Option) (root, s uint32) {
			v := New(mem.New(1<<24, 1<<18), append(boolOpt(native), opts...)...)
			if err := v.LoadProgram(compileProgram(t, `var o = new Object(); o.x = 1; o.y = 2;`)); err != nil {
				t.Fatal(err)
			}
			if err := v.InstallBuiltins(); err != nil {
				t.Fatal(err)
			}
			if _, err := v.Run(); err != nil {
				t.Fatal(err)
			}
			return v.objectRoot, v.globalShape(t, "o")
		}
		onRoot, on := shape(WithShapes())
		offRoot, off := shape()
		if onRoot == 0 || on == 0 {
			t.Errorf("native=%v: WithShapes VM: root %#x, o's shape %#x; want both set", native, onRoot, on)
		}
		if offRoot != 0 || off != 0 {
			t.Errorf("native=%v: default VM: root %#x, o's shape %#x; want 0", native, offRoot, off)
		}
	}
}
