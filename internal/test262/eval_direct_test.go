package test262

import (
	"errors"
	"github.com/samyfodil/warp/internal/compiler"
	jsruntime "github.com/samyfodil/warp/internal/js/runtime"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
	"testing"
)

// Direct-eval acceptance tests run under GC stress: the collector fires at every safe point, so an
// escaped eval closure's captured environment (FuncCell.EnvRef) and the env's eval-introduced bindings
// must survive collection.
func runDirectEvalGC(t *testing.T, src string) string {
	t.Helper()
	prog, err := parser.Parse("eval.js", src)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	art, err := compiler.Compile(prog)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	m := mem.New(8<<20, 1<<16)
	m.SetGCStress(true) // collect at every safe point — the forced GC the acceptance criteria require
	v := jsruntime.New(m)
	if err := v.LoadProgram(art); err != nil {
		t.Fatalf("load: %v", err)
	}
	if err := installHarness(v); err != nil {
		t.Fatalf("harness: %v", err)
	}
	res, rerr := v.Run()
	if rerr != nil {
		var te *jsruntime.ThrownError
		if errors.As(rerr, &te) {
			t.Fatalf("threw: %s", v.ToString(te.Value))
		}
		t.Fatalf("engine error: %v", rerr)
	}
	return v.ToString(res)
}

func TestDirectEvalAcceptanceGC(t *testing.T) {
	cases := []struct{ name, src, want string }{
		// §5 ancestor: outer is EnvExpose, inner EnvResolved; eval reads outer's `v` up the env chain.
		{"ancestor", `function outer(v){ function inner(){ return eval("v"); } return inner; } outer(1)();`, "1"},
		// §5 sibling, distinct activations: a direct eval introduces x into f's var env; g (a sibling) reads
		// it. f(1) and f(2) get distinct envs (distinct x), each retained through the returned g across GC.
		// (The eval is directly in f: per spec a nested function/arrow has its own var env, so an eval there
		// would hoist x into THAT env, not f's — verified against Node, which throws ReferenceError.)
		{"sibling", `function f(v){ eval("var x = v"); function g(){ return x; } return g; } const a = f(1), b = f(2); a() + b();`, "3"},
		// eval reads + assigns a caller local (shared box) across GC.
		{"read-assign-local", `function f(){ var a = 4; eval("a = a * a"); return a; } f();`, "16"},
		// nested eval, each introducing into the same var env.
		{"nested", `function f(){ var s = 0; eval("eval('s = 1'); s = s + 10"); return s; } f();`, "11"},
		// recursion: each activation's eval-introduced var is independent.
		{"recursion", `function f(n){ eval("var r = n * 100"); return n <= 1 ? r : r + f(n - 1); } f(3);`, "600"},
		// sloppy: an eval var SHADOWS an outer binding — the owner's own (would-be-upvalue) read sees it.
		{"sloppy-shadow", `function tc(){ var x = 0; function f(){ eval("var x = 1"); return x; } return f(); } tc();`, "1"},
		// strict: an eval var is ISOLATED in the eval's own var env — the outer binding is untouched.
		{"strict-isolation", `"use strict"; function tc(){ var x = 0; function f(){ eval("var x = 1"); return x; } return f(); } tc();`, "0"},
		// a named function expression's name is immutable: a sloppy eval assignment to it is ignored.
		{"fn-name-immutable", `var r = function g(){ eval("g = 1"); return g === r; }; r();`, "true"},
		// split param env: a direct eval in a parameter default declaring `arguments` is a SyntaxError
		// (the parameter env binds `arguments`); a non-conflicting declaration is fine.
		{"paramenv-arguments-throws", `var r; function f(p = eval("var arguments")){} try { f(); r=0; } catch(e){ r = e instanceof SyntaxError ? 1 : 2; } r;`, "1"},
		{"paramenv-param-named-arguments-throws", `var r; function f(arguments, p = eval("var arguments")){} try { f(); r=0; } catch(e){ r = e instanceof SyntaxError ? 1 : 2; } r;`, "1"},
		{"paramenv-nonconflicting-ok", `function f(p = eval("var zz = 5")){ return zz; } f();`, "5"},
		{"body-eval-arguments-ok", `function f(){ eval("var arguments"); return 7; } f();`, "7"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := runDirectEvalGC(t, c.src); got != c.want {
				t.Errorf("%s: got %q, want %q", c.src, got, c.want)
			}
		})
	}
}
