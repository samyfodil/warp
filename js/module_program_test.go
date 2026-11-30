//go:build amd64 || arm64

package js

import (
	"testing"
)

// TestModuleLoadProgram: modules a ModuleHost hands over compiled (LoadProgram, from Marshal's bytes)
// evaluate as their source does, on both tiers.
func TestModuleLoadProgram(t *testing.T) {
	files := map[string]string{
		"/p/main.mjs": "import { sum } from './lib.mjs';\nlet t = 0;\nfor (let k = 0; k < 3000; k++) t = (t + sum(40)) % 1000003;\nexport const out = t;\n",
		"/p/lib.mjs":  "export function sum(n) { let s = 0; for (let i = 0; i < n; i++) s += i * 3; return s; }\n",
	}
	want := func() string {
		r := newRT(t)
		r.SetModuleHost(mapHost(t, r, files))
		ns, _, err := r.EvaluateModule("", "/p/main.mjs", nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		return ns.tGet(t, "out").String()
	}()
	blobs := map[string][]byte{}
	for key, src := range files {
		p, err := CompileModule(key, src)
		if err != nil {
			t.Fatal(err)
		}
		if blobs[key], err = p.Marshal(); err != nil {
			t.Fatal(err)
		}
	}
	for tier, opts := range map[string][]Option{"bytecode": {WithInterpreterOnly()}, "native": nil} {
		r := newRT(t, opts...)
		h := mapHost(t, r, files)
		h.Load = func(key string) (string, error) {
			t.Errorf("%s loaded from source", key)
			return files[key], nil
		}
		h.LoadProgram = func(key string) (*Program, error) { return LoadProgram(blobs[key]) }
		r.SetModuleHost(h)
		ns, _, err := r.EvaluateModule("", "/p/main.mjs", nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := ns.tGet(t, "out").String(); got != want {
			t.Errorf("%s: out %s, from source %s", tier, got, want)
		}
	}
	p, err := CompileModule("/p/lib.mjs", files["/p/lib.mjs"])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := newRT(t).RunProgram(p); err == nil {
		t.Error("RunProgram ran a Module")
	}
}

// TestNewProgramModule: module records made from stored programs link and evaluate as their source
// does.
func TestNewProgramModule(t *testing.T) {
	files := map[string]string{
		"file:///p/main.mjs": "import { sum } from './lib.mjs';\nlet t = 0;\nfor (let k = 0; k < 3000; k++) t = (t + sum(40)) % 1000003;\nexport const out = t;\n",
		"file:///p/lib.mjs":  "export function sum(n) { let s = 0; for (let i = 0; i < n; i++) s += i * 3; return s; }\n",
	}
	run := func(r *Runtime, mk func(url string) *Module) string {
		t.Helper()
		main, lib := mk("file:///p/main.mjs"), mk("file:///p/lib.mjs")
		main.Link(map[string]*Module{"./lib.mjs": lib})
		if err := main.Instantiate(); err != nil {
			t.Fatal(err)
		}
		if _, err := main.Evaluate(); err != nil {
			t.Fatal(err)
		}
		ns, err := main.Namespace()
		if err != nil {
			t.Fatal(err)
		}
		return ns.tGet(t, "out").String()
	}
	module := func(m *Module, err error) *Module {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	src := newRT(t)
	want := run(src, func(url string) *Module { return module(src.NewSourceModule(url, files[url])) })

	progs := map[string]*Program{}
	for url, code := range files {
		p, err := CompileModule(url, code)
		if err != nil {
			t.Fatal(err)
		}
		b, err := p.Marshal()
		if err != nil {
			t.Fatal(err)
		}
		if progs[url], err = LoadProgram(b); err != nil {
			t.Fatal(err)
		}
	}
	r := newRT(t)
	if got := run(r, func(url string) *Module { return module(r.NewProgramModule(url, progs[url])) }); got != want {
		t.Fatalf("out %s, want %s", got, want)
	}
	script, err := Compile("x", "1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.NewProgramModule("x", script); err == nil {
		t.Fatal("a Script made a Module")
	}
}
