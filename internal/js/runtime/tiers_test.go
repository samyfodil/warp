package runtime

import (
	"errors"
	"fmt"
	"os"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

func boolOpt(native bool) []Option {
	if native {
		return []Option{WithNative()}
	}
	return nil
}

// runToOut runs program src, drains its jobs, and renders globalThis.out.
func runToOut(t *testing.T, src string, native bool) string {
	t.Helper()
	return runOutOn(t, New(mem.New(1<<24, 1<<18), boolOpt(native)...), src)
}

// runOutOn is runToOut on VM v.
func runOutOn(t *testing.T, v *VM, src string) string {
	t.Helper()
	if err := v.LoadProgram(compileProgram(t, src)); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Run(); err != nil {
		return "THROW: " + err.Error()
	}
	if err := v.RunJobs(); err != nil {
		return "JOBS: " + err.Error()
	}
	out, err := v.getMember(v.GlobalThis().Ref(), "out")
	if err != nil {
		t.Fatal(err)
	}
	return v.ToString(value.Value(out))
}

// testTierOpts returns the vm tier options ZZ_TIER selects, as the corpus runner's tierOpts does:
// unset is the bytecode VM, `native` baseline code, `jit` baseline code where hot. evalStr honors it,
// so a table can be run on each tier and the outputs diffed.
func testTierOpts() []Option {
	switch os.Getenv("ZZ_TIER") {
	case "native":
		return []Option{WithNative()}
	case "jit":
		return []Option{WithJIT()}
	}
	return nil
}

// runStrProgram runs a compiled String(...) program on one tier (opts) and returns the string, or
// "THROW: <err>" for an uncaught throw. stress collects at every safe point.
func runStrProgram(t *testing.T, p *bytecode.Artifact, stress bool, opts ...Option) string {
	t.Helper()
	v := New(mem.New(1<<24, 1<<18), opts...)
	if err := v.LoadProgram(p); err != nil {
		t.Fatalf("LoadProgram: %v", err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatalf("InstallBuiltins: %v", err)
	}
	if stress {
		v.mem.SetGCStress(true)
	}
	got, err := v.Run()
	if err != nil {
		return "THROW: " + err.Error()
	}
	s, serr := v.toStringErr(value.Value(got))
	if serr != nil {
		t.Fatalf("toString: %v", serr)
	}
	return s
}

// runStringTiers runs String(src) on the bytecode tier and on baseline code and returns each
// rendered result.
func runStringTiers(t *testing.T, src string) (bc, nat string) {
	t.Helper()
	p := compileProgram(t, "String("+src+")")
	run := func(opts ...Option) string {
		v := New(mem.New(1<<25, 1<<19), opts...)
		if err := v.LoadProgram(p); err != nil {
			t.Fatalf("LoadProgram: %v", err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatalf("InstallBuiltins: %v", err)
		}
		got, err := v.Run()
		if err != nil {
			t.Fatalf("run: %v", err)
		}
		s, serr := v.toStringErr(value.Value(got))
		if serr != nil {
			t.Fatalf("toString: %v", serr)
		}
		return s
	}
	return run(), run(WithNative())
}

// runBothTiers compiles src and runs it on the bytecode tier and on baseline code, returning both
// results.
func runBothTiers(t *testing.T, src string) [2]value.Value {
	t.Helper()
	p := compileProgram(t, src)
	var got [2]value.Value
	for ti, native := range []bool{false, true} {
		v := New(mem.New(1<<24, 1<<18), boolOpt(native)...)
		if err := v.LoadProgram(p); err != nil {
			t.Fatalf("LoadProgram: %v", err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatalf("InstallBuiltins: %v", err)
		}
		r, err := v.Run()
		if err != nil {
			t.Fatalf("run (native=%v): %v", native, err)
		}
		got[ti] = r
	}
	return got
}

// A reportCase is a program that hands its outcome to $report, and the string it must hand over.
type reportCase struct{ name, want, src string }

// An envCase is an expression and the string it must evaluate to.
type envCase struct{ name, expr, want string }

// moduleEvalOut runs src as a module <main> on one tier (opts) and returns the string it left in
// globalThis.__out. It may import a from "dep.js".
func moduleEvalOut(t *testing.T, src string, opts ...Option) string {
	t.Helper()
	art, dep := compileModuleArt(t, src), compileModuleArt(t, "export const a = 1;")
	v := New(mem.New(1<<24, 1<<18), opts...)
	if err := v.LoadProgram(art); err != nil {
		t.Fatalf("LoadProgram: %v", err)
	}
	v.SetImportResolver(func(_, spec string) (*bytecode.Artifact, string, error) {
		if spec != "dep.js" {
			return nil, "", fmt.Errorf("no module %q", spec)
		}
		return dep, spec, nil
	})
	if err := v.InstallBuiltins(); err != nil {
		t.Fatalf("InstallBuiltins: %v", err)
	}
	if _, err := v.Run(); err != nil {
		var thrown *ThrownError
		if errors.As(err, &thrown) {
			msg, _ := v.GetProperty(thrown.Value, "message")
			t.Fatalf("run: uncaught %s", v.ToString(msg))
		}
		t.Fatalf("run: %v", err)
	}
	got, err := v.GetProperty(value.NewObject(v.globalObj), "__out")
	if err != nil {
		t.Fatalf("read __out: %v", err)
	}
	return v.ToString(got)
}

// runSRATiers compiles src once and runs it on the bytecode tier and on baseline code, returning each
// result and the disassembly.
func runSRATiers(t *testing.T, src string) (bc, nat value.Value, dis string) {
	t.Helper()
	p := compileProgram(t, src)
	dis = bytecode.Disassemble(p)
	run := func(opts ...Option) value.Value {
		v := New(mem.New(1<<27, 1<<21), opts...)
		if err := v.LoadProgram(p); err != nil {
			t.Fatalf("LoadProgram: %v", err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatalf("InstallBuiltins: %v", err)
		}
		got, err := v.Run()
		if err != nil {
			t.Fatalf("run (%v): %v", opts, err)
		}
		return got
	}
	return run(), run(WithNative()), dis
}

// assertSRANumber runs src on both tiers, requires bit-exact agreement, and pins the numeric result.
func assertSRANumber(t *testing.T, src string, want float64) value.Value {
	t.Helper()
	bc, nat, _ := runSRATiers(t, src)
	if bc != nat {
		t.Fatalf("tier divergence (src: %s):\n  bytecode {%#x,%#x}\n  native   {%#x,%#x}", src, bc.Kind, bc.Payload, nat.Kind, nat.Payload)
	}
	if !bc.IsNumber() {
		t.Fatalf("result is not a Number: kind=%#x payload=%#x (src: %s)", bc.Kind, bc.Payload, src)
	}
	if got := bc.Number(); got != want {
		t.Fatalf("got %v, want %v (src: %s)", got, want, src)
	}
	return nat
}

// stackProbe builds a VM whose global $stack(i) records mem.StackUsed() under index i, runs src, and
// returns the recorded depths (-1 for an index never recorded) and the VM.
func stackProbe(t *testing.T, src string, opts ...Option) ([]int, *VM) {
	t.Helper()
	p := compileProgram(t, src)
	v := New(mem.New(1<<26, 1<<18), opts...)
	if err := v.LoadProgram(p); err != nil {
		t.Fatalf("LoadProgram: %v", err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatalf("InstallBuiltins: %v", err)
	}
	got := []int{-1, -1}
	fn, err := v.DefineHostFunc(func(vv *VM, _ value.Value, args []value.Value) (value.Value, error) {
		if i := int(arg(args, 0).Number()); i >= 0 && i < len(got) {
			got[i] = int(vv.mem.StackUsed())
		}
		return value.Undefined, nil
	})
	if err != nil {
		t.Fatalf("DefineHostFunc: %v", err)
	}
	if err := v.DefineGlobal("$stack", fn); err != nil {
		t.Fatalf("DefineGlobal: %v", err)
	}
	if _, err := v.Run(); err != nil {
		t.Fatalf("run: %v", err)
	}
	return got, v
}

// runAllBaseline runs v's program and fails if any of p's functions began on the bytecode tier but
// those it runs there: env-mode functions, and a main body with a top-level direct eval.
func runAllBaseline(t *testing.T, v *VM, p *bytecode.Artifact) {
	t.Helper()
	var interp []uint32
	FuncEntryHook = func(_, idx uint32, native bool) {
		if !native {
			interp = append(interp, idx)
		}
	}
	_, err := v.Run()
	FuncEntryHook = nil
	if err != nil {
		t.Fatal(err)
	}
	for _, idx := range interp {
		fn := p.Funcs[idx]
		if fn.EnvRole == bytecode.EnvNone && (idx != 0 || !fn.TopLevelEval) {
			t.Fatalf("fn%d %q ran on the bytecode tier", idx, fn.Name)
		}
	}
}
