package runtime

// Top-level await (TLA): a module whose body awaits at the top level compiles its <main> as an async
// function and Run drives it to settlement. Covers a plain await, await-then-use, a rejection
// propagating, and `await using` at module top (the disposal await). See compiler/tla_scan.go and vm/tla.go.

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
)

// TestRunModuleGraphTLA covers async module-evaluation ordering for the dynamic-import graph: importing a
// dependency whose <main> has top-level await waits for that dependency's awaits to settle before the
// importer continues. Chained async dependencies compose, and a throw after a dependency's await rejects
// the import.
func TestRunModuleGraphTLA(t *testing.T) {
	mods := map[string]string{
		"dep.js":   `var v = await Promise.resolve(7); export { v };`,                   // async leaf
		"chain.js": `var ns = await import("./dep.js"); export var doubled = ns.v * 2;`, // async, depends on dep
		"bad.js":   `await Promise.resolve(1); throw new Error("dep boom");`,            // async, throws after await
	}
	run := func(mainSrc string) error {
		v := New(mem.New(1<<20, 1<<16))
		if err := v.InstallBuiltins(); err != nil {
			t.Fatalf("InstallBuiltins: %v", err)
		}
		v.SetImportResolver(func(_, spec string) (*bytecode.Artifact, string, error) {
			name := strings.TrimPrefix(spec, "./")
			p, perr := parser.ParseModule(name, mods[name])
			if perr != nil {
				return nil, "", perr
			}
			a, cerr := compiler.CompileModule(p)
			return a, name, cerr
		})
		p, perr := parser.ParseModule("main.js", mainSrc)
		if perr != nil {
			t.Fatalf("parse main: %v", perr)
		}
		art, cerr := compiler.CompileModule(p)
		if cerr != nil {
			t.Fatalf("compile main: %v", cerr)
		}
		if err := v.LoadByteCode(art); err != nil {
			t.Fatalf("load main: %v", err)
		}
		_, err := v.Run()
		return err
	}

	for _, src := range []string{
		`var ns = await import("./dep.js"); if (ns.v !== 7) throw new Error("v=" + ns.v);`,
		`import("./dep.js").then(ns => { if (ns.v !== 7) throw new Error("v=" + ns.v); });`, // importer not TLA
		`var ns = await import("./chain.js"); if (ns.doubled !== 14) throw new Error("d=" + ns.doubled);`,
	} {
		if err := run(src); err != nil {
			t.Errorf("async dependency should evaluate cleanly: %q\n  got: %v", src, err)
		}
	}
	if err := run(`await import("./bad.js");`); err == nil {
		t.Error("a throw after an async dependency's await should reject the import")
	}
}

func TestRunModuleTLA(t *testing.T) {
	runModule := func(src string) error {
		prog, err := parser.ParseModule("test.js", src)
		if err != nil {
			t.Fatalf("parse module %q: %v", src, err)
		}
		art, err := compiler.CompileModule(prog)
		if err != nil {
			t.Fatalf("compile module %q: %v", src, err)
		}
		v := New(mem.New(1<<20, 1<<16))
		if err := v.InstallBuiltins(); err != nil {
			t.Fatalf("InstallBuiltins: %v", err)
		}
		if err := v.LoadByteCode(art); err != nil {
			t.Fatalf("load module %q: %v", src, err)
		}
		_, err = v.Run()
		return err
	}

	// These evaluate cleanly: a top-level await resumes with the awaited value; the assertions throw if
	// the value is wrong, so a nil error means the awaits sequenced correctly.
	for _, src := range []string{
		`await Promise.resolve(1);`,
		`var x = await Promise.resolve(42); if (x !== 42) throw new Error("got " + x);`,
		`var s = 0; for await (var n of [Promise.resolve(1), Promise.resolve(2)]) { s += n; } if (s !== 3) throw new Error("sum " + s);`,
		`await using x = null;`, // the implied await of async disposal, even for a null resource
		`var d = 0; { await using x = { async [Symbol.asyncDispose]() { d = 1; } }; } if (d !== 1) throw new Error("not disposed");`,
	} {
		if err := runModule(src); err != nil {
			t.Errorf("TLA module should evaluate cleanly: %q\n  got: %v", src, err)
		}
	}

	// A top-level await of a rejected promise rejects module evaluation (surfaced as a thrown error).
	if err := runModule(`await Promise.reject(new Error("boom"));`); err == nil {
		t.Error("a top-level await of a rejected promise should reject module evaluation")
	} else if !strings.Contains(err.Error(), "exception") && !strings.Contains(err.Error(), "boom") {
		t.Errorf("unexpected rejection error: %v", err)
	}
}
