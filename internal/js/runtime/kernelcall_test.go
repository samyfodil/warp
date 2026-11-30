package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// A jitcore call keeps the caller's registers, and what an exit would rebuild after it is rebuilt
// after the call too: a rematerialized constant's home holds another value up to the call (a
// prototype read's kernel call, then the store of its result to a global).
func TestKernelCallKeepsCallerState(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		{"proto_data_to_global", `var o = Object.create({g: "G"}); var r = o.g; r`, "G"},
		{"proto_getter_to_global", `var o = Object.create({get g() { return "G" }}); var r; r = o.g; r`, "G"},
		{"error_stack_type", `var e = new Error("x"); var r = e.stack; typeof r`, "string"},
		{"proto_reads_in_a_loop", `var p = {k: 2}, s = 0; for (var i = 0; i < 50; i++) { var o = Object.create(p); s += o.k } s`, "100"},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, c.src)
			for _, native := range []bool{false, true} {
				var opts []Option
				if native {
					opts = append(opts, WithNative())
				}
				v := New(mem.New(1<<24, 1<<18), opts...)
				if err := v.LoadProgram(p); err != nil {
					t.Fatal(err)
				}
				if err := v.InstallBuiltins(); err != nil {
					t.Fatal(err)
				}
				got, err := v.Run()
				if err != nil {
					t.Fatalf("native %v: %v", native, err)
				}
				if s := v.ToString(got); s != c.want {
					t.Fatalf("native %v: got %q, want %q", native, s, c.want)
				}
			}
		})
	}
}
