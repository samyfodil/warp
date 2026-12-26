//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
)

// TestRememberedStores: a reference stored into a builtin (tenured) object takes mem.Barrier on the
// bytecode tier once; with the object in the remembered set, later stores stay in machine code.
func TestRememberedStores(t *testing.T) {
	for _, c := range []struct {
		name, src string
		ops       []bytecode.Op
		handoffs  int
	}{
		{"setprop", `function f(o, v) { o.zzk = v; } var O = WeakRef.prototype; O.zzk = 0; var r = 0; for (var i = 0; i < 50; i++) { f(O, {i: i}); r += O.zzk.i; } r`,
			[]bytecode.Op{bytecode.OpSetProp}, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, c.src)
			want := runGetPropProgram(t, p, false)
			n := 0
			ZZBaselineStepHook = func(op bytecode.Op) {
				for _, o := range c.ops {
					if op == o {
						n++
					}
				}
			}
			got := runGetPropProgram(t, p, true)
			ZZBaselineStepHook = nil
			if got != want {
				t.Fatalf("native %q, bytecode %q", got, want)
			}
			if n > c.handoffs {
				t.Fatalf("%d handoffs, want at most %d", n, c.handoffs)
			}
		})
	}
}

// TestKernelRemembersOldCell: machine code storing a young object into an old object, in an entry the
// object has or appended to its direct block, puts the object in the remembered set itself (docs/95)
// instead of handing off, and the minor collection at the next back edge keeps what it stored: the
// sweep poisons what it frees, so a store the set missed reads garbage.
func TestKernelRemembersOldCell(t *testing.T) {
	// Each object is read back an iteration after its store, once the register that held what it was
	// given holds the next one.
	const loop = ` var s = 0;
	for (var i = 0; i < 300; i++) { os[i].q = {i: i}; var junk = [i, i, i]; if (i > 0) s += os[i - 1].q.i; }
	s`
	for _, c := range []struct{ name, src string }{
		{"write", `var os = []; for (var i = 0; i < 300; i++) os.push({a: i, q: 0});`},
		{"append", `var os = []; for (var i = 0; i < 300; i++) os.push({a: i});`},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, c.src+loop)
			run := func(native bool) (string, int) {
				m := mem.New(1<<24, 1<<18)
				m.SetGenerational(true)
				m.SetSweepPoison(true)
				v := New(m, boolOpt(native)...)
				if err := v.LoadProgram(p); err != nil {
					t.Fatal(err)
				}
				if err := v.InstallBuiltins(); err != nil {
					t.Fatal(err)
				}
				m.SetGCStress(true)
				n := 0
				ZZBaselineStepHook = func(op bytecode.Op) {
					if op == bytecode.OpSetProp {
						n++
					}
				}
				r, err := v.Run()
				ZZBaselineStepHook = nil
				if err != nil {
					return "THROW: " + err.Error(), n
				}
				return v.ToString(r), n
			}
			want, _ := run(false)
			got, n := run(true)
			if got != want {
				t.Fatalf("native %q, bytecode %q", got, want)
			}
			if n > 1 {
				t.Fatalf("%d SETPROP handoffs, want at most 1 (the remembered set's first buffer)", n)
			}
		})
	}
}
