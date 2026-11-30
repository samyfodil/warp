package runtime

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// TestImportDeferPhase covers `import.defer(specifier)` end to end: the module LOADS but does not
// evaluate, the promise settles with its deferred namespace, and the first access to an export is
// what runs the body — once.
//
// The module deliberately exports `then`. That pins two things test262 only checks indirectly:
// resolving a promise WITH a deferred namespace must not see it as a thenable (or the module would
// evaluate just to be awaited), and a deferred namespace's "then" is symbol-like, so it reads as
// undefined even after evaluation rather than as the export.
func TestImportDeferPhase(t *testing.T) {
	art := compileModuleArt(t, `$evaluated(); export const x = 41; export function then(cb) { $log('then-called'); }`)
	evaluations := 0
	m := mem.New(1<<20, 1<<16)
	v := loadVM(t, m, `import.defer('mod').then(function (ns) {
			$log('settled evals=' + $evals());
			$log('tag=' + ns[Symbol.toStringTag] + ' evals=' + $evals());
			$log('then=' + typeof ns.then + ' evals=' + $evals());
			$log('x=' + ns.x + ' evals=' + $evals());
			$log('x=' + ns.x + ' evals=' + $evals());
			$log('then=' + typeof ns.then + ' evals=' + $evals());
		}, function (e) { $log('rejected:' + e); });`)
	if err := v.InstallBuiltins(); err != nil {
		t.Fatalf("InstallBuiltins: %v", err)
	}
	v.SetImportResolver(func(_, spec string) (*bytecode.Artifact, string, error) { return art, spec, nil })
	var log []string
	defineHost(t, v, "$log", func(args []value.Value) value.Value {
		log = append(log, v.toString(arg(args, 0)))
		return value.Undefined
	})
	defineHost(t, v, "$evaluated", func(_ []value.Value) value.Value {
		evaluations++
		return value.Undefined
	})
	defineHost(t, v, "$evals", func(_ []value.Value) value.Value {
		return value.Number(float64(evaluations))
	})
	if _, err := v.Run(); err != nil {
		t.Fatalf("run: %v", err)
	}
	want := []string{
		"settled evals=0",             // the graph loaded; nothing ran, and "then" was not consulted
		"tag=Deferred Module evals=0", // a Symbol key never triggers
		"then=undefined evals=0",      // "then" is symbol-like on a deferred namespace: ordinary, so absent
		"x=41 evals=1",                // the first real export access evaluates
		"x=41 evals=1",                // ... exactly once
		"then=undefined evals=1",      // ... and the `then` export is still not published
	}
	if strings.Join(log, "|") != strings.Join(want, "|") {
		t.Fatalf("import.defer log:\n got %q\nwant %q", log, want)
	}
}

// TestImportDeferEvaluationErrorMemoized pins EvaluateSync's error memoization for the defer phase: a
// module whose body throws is permanently errored, so the SECOND access re-throws the identical value
// instead of running the body again.
func TestImportDeferEvaluationErrorMemoized(t *testing.T) {
	art := compileModuleArt(t, `$evaluated(); throw { tag: 'boom' }; export const x = 1;`)
	evaluations := 0
	m := mem.New(1<<20, 1<<16)
	v := loadVM(t, m, `import.defer('mod').then(function (ns) {
			var e1, e2;
			try { ns.x } catch (e) { e1 = e; }
			try { ns.x } catch (e) { e2 = e; }
			$log('same=' + (e1 === e2) + ' tag=' + e1.tag + ' evals=' + $evals());
		}, function (e) { $log('rejected:' + e); });`)
	if err := v.InstallBuiltins(); err != nil {
		t.Fatalf("InstallBuiltins: %v", err)
	}
	v.SetImportResolver(func(_, spec string) (*bytecode.Artifact, string, error) { return art, spec, nil })
	var log []string
	defineHost(t, v, "$log", func(args []value.Value) value.Value {
		log = append(log, v.toString(arg(args, 0)))
		return value.Undefined
	})
	defineHost(t, v, "$evaluated", func(_ []value.Value) value.Value {
		evaluations++
		return value.Undefined
	})
	defineHost(t, v, "$evals", func(_ []value.Value) value.Value {
		return value.Number(float64(evaluations))
	})
	if _, err := v.Run(); err != nil {
		t.Fatalf("run: %v", err)
	}
	if got := strings.Join(log, "|"); got != "same=true tag=boom evals=1" {
		t.Fatalf("import.defer error memoization = %q, want %q", got, "same=true tag=boom evals=1")
	}
}

// defineHost installs a zero-ceremony host function global for the tests above.
func defineHost(t *testing.T, v *VM, name string, fn func(args []value.Value) value.Value) {
	t.Helper()
	f, err := v.DefineHostFunc(func(_ *VM, _ value.Value, args []value.Value) (value.Value, error) {
		return fn(args), nil
	})
	if err != nil {
		t.Fatalf("DefineHostFunc(%s): %v", name, err)
	}
	if err := v.DefineGlobal(name, f); err != nil {
		t.Fatalf("DefineGlobal(%s): %v", name, err)
	}
}
