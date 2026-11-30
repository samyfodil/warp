package js

import (
	"errors"
	"strings"
	"testing"
)

func TestSyntheticModule(t *testing.T) {
	t.Run("bytecode", func(t *testing.T) { testSyntheticModule(t, newRT(t, WithInterpreterOnly())) })
	t.Run("native", func(t *testing.T) { testSyntheticModule(t, newRT(t)) })
}

func testSyntheticModule(t *testing.T, r *Runtime) {
	evals := 0
	err := r.DefineModule("host:greet", SyntheticModule{
		Exports: []string{"greet", "default", "not an identifier", "unset"},
		Evaluate: func() (map[string]Value, error) {
			evals++
			greet := must(t)(r.NewFunction("greet", func(c FunctionCall) (Value, error) {
				return r.ToValue("hello " + c.Argument(0).String())
			}))
			return map[string]Value{"greet": greet, "default": must(t)(r.ToValue(42)), "not an identifier": must(t)(r.ToValue("odd"))}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.DefineModule("host:broken", SyntheticModule{
		Exports:  []string{"x"},
		Evaluate: func() (map[string]Value, error) { return nil, errors.New("evaluation failed") },
	}); err != nil {
		t.Fatal(err)
	}
	r.SetModuleHost(mapHost(t, r, map[string]string{
		"/main.mjs": `import d, { greet, "not an identifier" as odd } from "host:greet";
import * as ns from "host:greet";
export const out = [greet("you"), d, odd, Object.keys(ns).join(","), "unset" in ns, ns.unset, ns.greet === greet].join("|");
export let dyn, broken;
import("host:greet").then((m) => { dyn = m === ns; });
import("host:broken").catch((e) => { broken = e.constructor.name + ": " + e.message; });`,
		"/missing.mjs": `import { nope } from "host:greet";`,
	}))
	ns, _, err := r.EvaluateModule("", "/main.mjs", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.RunJobs(); err != nil {
		t.Fatal(err)
	}
	got := func(k string) string { return must(t)(ns.Get(k)).String() }
	if want := "hello you|42|odd|default,greet,not an identifier,unset|true||true"; got("out") != want {
		t.Errorf("out = %q, want %q", got("out"), want)
	}
	if got("dyn") != "true" || got("broken") != "Error: evaluation failed" {
		t.Errorf("dyn %q, broken %q", got("dyn"), got("broken"))
	}
	if evals != 1 {
		t.Errorf("Evaluate ran %d times", evals)
	}
	_, _, err = r.EvaluateModule("", "/missing.mjs", nil, nil)
	var ex *Exception
	if !errors.As(err, &ex) || !strings.Contains(ex.Error(), "does not provide an export named 'nope'") {
		t.Errorf("a missing synthetic export linked: %v", err)
	}

	// Without a ModuleHost, the defined modules still resolve.
	r2 := newRT(t)
	if err := r2.DefineModule("host:n", SyntheticModule{
		Exports:  []string{"n"},
		Evaluate: func() (map[string]Value, error) { return map[string]Value{"n": must(t)(r2.ToValue(7))}, nil },
	}); err != nil {
		t.Fatal(err)
	}
	ns2, _, err := r2.EvaluateModule("", "host:n", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if n := must(t)(ns2.Get("n")).String(); n != "7" {
		t.Errorf("n = %s", n)
	}
}
