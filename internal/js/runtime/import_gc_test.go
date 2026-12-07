package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// TestDynamicImportPromiseRootedUntilLoad: an import() promise the program drops after `.then` is
// reachable from nowhere in the arena while its load waits in the job queue, so the load must be
// carried as the kickoff promise's value, which the queued reaction roots until the handler runs.
//
// Ablate: settle the kickoff promise with undefined and read promCell from the closure again; the
// handler never reports under GC stress.
func TestDynamicImportPromiseRootedUntilLoad(t *testing.T) {
	art := compileModuleArt(t, `export const v = 42; export function f() { return v; }`)
	src := `import('mod').then(function (n) { $report(n.f() + 1); }, function (e) { $report("reject:" + e); });
var junk = [];
for (var i = 0; i < 3000; i++) { junk.push({ a: i, b: [i, i + 1], c: "s" + i }); if (junk.length > 64) junk = []; }`
	for _, stress := range []bool{false, true} {
		v := loadVM(t, mem.New(8<<20, 1<<16), src)
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		v.SetImportResolver(func(_, spec string) (*bytecode.Artifact, string, error) { return art, spec, nil })
		got := value.Undefined
		fn, err := v.DefineHostFunc(func(_ *VM, _ value.Value, args []value.Value) (value.Value, error) {
			got = arg(args, 0)
			return value.Undefined, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := v.DefineGlobal("$report", fn); err != nil {
			t.Fatal(err)
		}
		v.mem.SetGCStress(stress)
		if _, err := v.Run(); err != nil {
			t.Fatalf("stress=%v: run: %v", stress, err)
		}
		v.mem.SetGCStress(false)
		if !got.IsNumber() || got.Number() != 43 {
			t.Fatalf("stress=%v: the import's handler reported %s, want 43", stress, v.toString(got))
		}
	}
}

// TestDynamicImportPromiseRootedWhileCalled: import() makes its promise before steps that run JS —
// the specifier's ToString, and a host hook that loads the module — and only the call holds it until
// it returns it. A collection those steps make keeps it.
//
// Ablate: drop the livePromCells push in evaluateImportCall; under GC stress the swept promise reads
// as poison, and the import faults or its handler never reports.
func TestDynamicImportPromiseRootedWhileCalled(t *testing.T) {
	art := compileModuleArt(t, `export const v = 42;`)
	src := `var spec = { toString: function () { var junk = []; for (var i = 0; i < 2000; i++) junk.push({ a: i }); return "mod"; } };
import(spec).then(function (n) { $report(n.v + 1); }, function (e) { $report("reject:" + e); });`
	for _, hook := range []bool{false, true} {
		v := loadVM(t, mem.New(8<<20, 1<<16), src)
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		v.SetImportResolver(func(_, spec string) (*bytecode.Artifact, string, error) { return art, spec, nil })
		if hook {
			v.SetDynamicImportHook(func(int, string, bytecode.ImportAttrs) (value.Value, error) {
				return v.EvalScript(`var junk = []; for (var i = 0; i < 2000; i++) junk.push({ a: i }); ({ v: 42 })`)
			})
		}
		got := value.Undefined
		fn, err := v.DefineHostFunc(func(_ *VM, _ value.Value, args []value.Value) (value.Value, error) {
			got = arg(args, 0)
			return value.Undefined, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := v.DefineGlobal("$report", fn); err != nil {
			t.Fatal(err)
		}
		v.mem.SetSweepPoison(true)
		v.mem.SetGCStress(true)
		if _, err := v.Run(); err != nil {
			t.Fatalf("hook=%v: run: %v", hook, err)
		}
		v.mem.SetGCStress(false)
		if !got.IsNumber() || got.Number() != 43 {
			t.Fatalf("hook=%v: the import's handler reported %s, want 43", hook, v.toString(got))
		}
	}
}
