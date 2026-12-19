//go:build arm64 || amd64

package runtime

import (
	"strconv"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

// TestDrainCollectsUnderHostCall: an await's resume machine code drains runs in its generator's heap
// frame, which only the reaction the drain took off the queue reaches. A host call the body makes in
// place, or forwards through Reflect.apply, that lets the collector run while it calls JS collects with
// that reaction a root, and the body goes on in its own frame.
func TestDrainCollectsUnderHostCall(t *testing.T) {
	for _, c := range []struct{ name, call string }{
		{"call", `around(churn, s)`},
		{"forward", `Reflect.apply(around, null, [churn, s, 0, 0, 0])`},
	} {
		t.Run(c.name, func(t *testing.T) {
			v := drainVM(t, `var out = [];
function churn() { var o; for (var n = 0; n < 4000; n++) o = { k: "x" + n }; return o.k }
globalThis.run = async function () {
	for (var i = 0; i < 100; i++) { var s = "v" + i, t = { i: i }; out.push(`+c.call+` + ":" + t.i); await null }
	out.push("end");
};`, true, false)
			around, err := v.DefineHostFunc(func(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
				vm.LeaveHostCall()
				inner, err := vm.Call(args[0], value.Undefined, nil)
				vm.ReenterHostCall()
				if err != nil {
					return value.Undefined, err
				}
				return vm.AllocString(vm.ToString(args[1]) + "|" + vm.ToString(inner))
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := v.DefineGlobal("around", around); err != nil {
				t.Fatal(err)
			}
			drained := 0
			v.SetGCObserver(func(start bool, _ GCType) {
				if start && len(v.drains) > 0 {
					drained++
				}
			})
			run, err := v.getMember(v.GlobalThis().Ref(), "run")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := v.Call(run, value.Undefined, nil); err != nil {
				t.Fatal(err)
			}
			if err := v.RunJobs(); err != nil {
				t.Fatal(err)
			}
			want := make([]string, 0, 101)
			for i := range 100 {
				want = append(want, "v"+strconv.Itoa(i)+"|x3999:"+strconv.Itoa(i))
			}
			want = append(want, "end")
			got, err := v.EvalScript(`out.join()`)
			if err != nil || v.ToString(got) != strings.Join(want, ",") {
				t.Fatalf("out = %.300s (%v)", v.ToString(got), err)
			}
			if drained == 0 {
				t.Fatal("no collection ran under the drain")
			}
		})
	}
}
