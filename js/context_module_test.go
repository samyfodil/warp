package js

import (
	"runtime"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// importIn imports specifier with global's context entered (the main context for a zero global) and
// returns the module's namespace.
func importIn(t *testing.T, r *Runtime, global Value, specifier string) Value {
	t.Helper()
	var ns Value
	run := func() error {
		p, err := r.ImportModule("", specifier, nil)
		if err != nil {
			return err
		}
		ns, err = r.wrap(r.vm.PromiseResult(p.v))
		return err
	}
	var err error
	if global.IsUndefined() {
		err = run()
	} else {
		err = r.InContext(global, run)
	}
	if err != nil {
		t.Fatal(err)
	}
	return ns
}

func callExport(t *testing.T, ns Value, name string) Value {
	t.Helper()
	f, err := ns.Get(name)
	if err != nil {
		t.Fatal(err)
	}
	v, err := f.Call(Value{})
	if err != nil {
		t.Fatal(err)
	}
	return v
}

const contextModuleSrc = `
globalThis.evaluations = (globalThis.evaluations ?? 0) + 1;
export const list = [1, 2];
export function sum() { return list.reduce((a, b) => a + b, 0); }
export function own() { return Object.getPrototypeOf(list) === Array.prototype && list instanceof Array; }
export function next() { return import("/n.js").then(ns => ns.where); }
`

// TestContextModules: each context imports its own instance of a module, built on its own builtins,
// asks the host itself with its global the current one, and a dynamic import in a context's module
// loads into that context.
func TestContextModules(t *testing.T) {
	r, err := New()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	loads := map[string]int{}
	var resolvedIn []Value
	host := mapHost(t, r, map[string]string{"/m.js": contextModuleSrc, "/n.js": "export const where = globalThis.label;"})
	resolve, load := host.Resolve, host.Load
	host.Resolve = func(req ModuleRequest) (string, error) {
		g, err := r.GlobalObject()
		if err != nil {
			return "", err
		}
		resolvedIn = append(resolvedIn, g)
		return resolve(req)
	}
	host.Load = func(key string) (string, error) {
		loads[key]++
		return load(key)
	}
	r.SetModuleHost(host)
	if _, err := r.RunScript("main.js", "globalThis.label = 'main'"); err != nil {
		t.Fatal(err)
	}
	contexts := []Value{{}}
	for _, label := range []string{"a", "b"} {
		g, err := r.NewContext(nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := g.Set("label", label); err != nil {
			t.Fatal(err)
		}
		contexts = append(contexts, g)
	}
	var namespaces []Value
	for i, g := range contexts {
		resolvedIn = resolvedIn[:0]
		ns := importIn(t, r, g, "/m.js")
		namespaces = append(namespaces, ns)
		if callExport(t, ns, "own").String() != "true" {
			t.Errorf("context %d: the module's array is not built on the context's Array", i)
		}
		if len(resolvedIn) != 1 || i > 0 && !resolvedIn[0].StrictEquals(g) {
			t.Errorf("context %d: Resolve ran in %v, want the importing context's global", i, resolvedIn)
		}
		if again := importIn(t, r, g, "/m.js"); !again.StrictEquals(ns) {
			t.Errorf("context %d: a second import got another instance", i)
		}
	}
	if namespaces[0].StrictEquals(namespaces[1]) || namespaces[1].StrictEquals(namespaces[2]) {
		t.Fatal("two contexts share one module instance")
	}
	if loads["/m.js"] != 3 {
		t.Errorf("Load ran %d times for /m.js, want once per context (3)", loads["/m.js"])
	}
	for i, g := range contexts {
		got, err := r.RunScriptInContext(g, "e.js", "evaluations", Value{})
		if i == 0 {
			got, err = r.RunScript("e.js", "evaluations")
		}
		if err != nil {
			t.Fatal(err)
		}
		if got.String() != "1" {
			t.Errorf("context %d evaluated the module %s times, want 1", i, got)
		}
	}
	p := callExport(t, namespaces[1], "next")
	if err := r.RunJobs(); err != nil {
		t.Fatal(err)
	}
	if got := r.vm.PromiseResult(p.v); r.vm.ToString(got) != "a" {
		t.Errorf("context a's dynamic import ran %q's module, want a's", r.vm.ToString(got))
	}
}

// TestContextModulesCollected: a context that imported a module, which main never did, is collected
// once dropped, with its instance, and the main context's own imports go on working.
func TestContextModulesCollected(t *testing.T) {
	r, err := New()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	r.SetModuleHost(mapHost(t, r, map[string]string{"/m.js": contextModuleSrc, "/c.js": contextModuleSrc, "/n.js": "export const where = globalThis.label;"}))
	if _, err := r.RunScript("main.js", "globalThis.label = 'main'"); err != nil {
		t.Fatal(err)
	}
	collect := func() {
		for range 3 {
			runtime.GC()
			if _, err := r.RunScript("tick.js", "0"); err != nil {
				t.Fatal(err)
			}
			r.ReduceMemory()
		}
	}
	main := importIn(t, r, Value{}, "/m.js")
	collect()
	base := r.MemoryUsed()
	for range 20 {
		g, err := r.NewContext(nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := callExport(t, importIn(t, r, g, "/c.js"), "sum").String(); got != "3" {
			t.Fatalf("a context's sum() = %s", got)
		}
	}
	collect()
	if n := r.HeapStatistics().NativeContexts; n != 1 {
		t.Errorf("%d contexts once the 20 that imported /c.js are dropped, want 1", n)
	}
	if grew := r.MemoryUsed() - base; grew > 20*64<<10 {
		t.Errorf("the heap grew %d KB over 20 dropped contexts", grew>>10)
	}
	if got := callExport(t, main, "sum").String(); got != "3" {
		t.Errorf("main's sum() = %s after the contexts went", got)
	}
	if again := importIn(t, r, Value{}, "/m.js"); !again.StrictEquals(main) {
		t.Error("main's import of /m.js got another instance after the contexts went")
	}
}

// TestContextModuleRecords: records made in a context run there wherever they are instantiated and
// evaluated from, and records of one URL made in two contexts stay apart.
func TestContextModuleRecords(t *testing.T) {
	r := newRT(t)
	if err := r.Set("label", "m"); err != nil {
		t.Fatal(err)
	}
	g, err := r.NewContext(nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := g.Set("label", "a"); err != nil {
		t.Fatal(err)
	}
	graph := func() *Module {
		t.Helper()
		a, err := r.NewSourceModule("file:///r/a.mjs", `import { b } from "./b.mjs"; export const out = b + globalThis.label;`)
		if err != nil {
			t.Fatal(err)
		}
		b, err := r.NewSourceModule("file:///r/b.mjs", `export const b = globalThis.label;`)
		if err != nil {
			t.Fatal(err)
		}
		a.Link(map[string]*Module{"./b.mjs": b})
		return a
	}
	var inContext *Module
	if err := r.InContext(g, func() error {
		inContext = graph()
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	inMain := graph()
	for _, c := range []struct {
		m    *Module
		want string
	}{{inContext, "aa"}, {inMain, "mm"}} {
		if err := c.m.Instantiate(); err != nil {
			t.Fatal(err)
		}
		if _, err := c.m.Evaluate(); err != nil {
			t.Fatal(err)
		}
		ns, err := c.m.Namespace()
		if err != nil {
			t.Fatal(err)
		}
		if got := must(t)(ns.Get("out")).String(); got != c.want {
			t.Errorf("out = %q, want %q", got, c.want)
		}
	}
}

// TestContextModulesAfterAwait: a context's modules that resume after a top-level await, in a job,
// still wait for and import the context's instances, not the ones main loaded first.
func TestContextModulesAfterAwait(t *testing.T) {
	r := newRT(t)
	r.SetModuleHost(mapHost(t, r, map[string]string{
		"/t.js": `import { v, u } from "/u.js"; await 0; export const out = v + u + globalThis.label;`,
		"/u.js": `import { v } from "/d.js"; await Promise.resolve(); export const u = globalThis.label; export { v };`,
		"/d.js": `export const v = globalThis.label;`,
		"/w.js": `await 0; export const out = (await import("/d.js")).v + (await import("/u.js")).u;`,
	}))
	if err := r.Set("label", "m"); err != nil {
		t.Fatal(err)
	}
	importIn(t, r, Value{}, "/u.js")
	g, err := r.NewContext(nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := g.Set("label", "a"); err != nil {
		t.Fatal(err)
	}
	for spec, want := range map[string]string{"/t.js": "aaa", "/w.js": "aa"} {
		var p Value
		if err := r.InContext(g, func() error {
			var err error
			p, err = r.ImportModule("", spec, nil)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if err := r.RunJobs(); err != nil {
			t.Fatal(err)
		}
		st, ns, _, err := r.PromiseState(p)
		if err != nil || st != PromiseFulfilled {
			t.Fatalf("%s: %v %v", spec, st, err)
		}
		if got := must(t)(ns.Get("out")).String(); got != want {
			t.Errorf("%s: out = %q, want %q", spec, got, want)
		}
	}
}

// TestContextSyntheticModules: a module DefineModule defined is evaluated once in each context that
// imports it, with that context entered.
func TestContextSyntheticModules(t *testing.T) {
	r := newRT(t)
	evaluations := 0
	if err := r.DefineModule("syn", SyntheticModule{Exports: []string{"list"}, Evaluate: func() (map[string]Value, error) {
		evaluations++
		list, err := r.NewArray()
		return map[string]Value{"list": list}, err
	}}); err != nil {
		t.Fatal(err)
	}
	r.SetModuleHost(mapHost(t, r, map[string]string{"/s.js": `import { list } from "syn"; export const own = list instanceof Array;`}))
	g, err := r.NewContext(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, global := range []Value{{}, g, {}, g} {
		if got := must(t)(importIn(t, r, global, "/s.js").Get("own")).String(); got != "true" {
			t.Errorf("own = %s: the list is not the importing context's Array", got)
		}
	}
	if evaluations != 2 {
		t.Errorf("Evaluate ran %d times, want once per context (2)", evaluations)
	}
}

// TestContextModulesShareCompiles: contexts that load the same source under a key share its compiled
// form, and one that loads other source under the key runs that source.
func TestContextModulesShareCompiles(t *testing.T) {
	r := newRT(t)
	files := map[string]string{"/v.js": "export const v = 1;"}
	r.SetModuleHost(mapHost(t, r, files))
	var arts []*bytecode.Artifact
	for _, want := range []string{"1", "1", "2"} {
		if want == "2" {
			files["/v.js"] = "export const v = 2;"
		}
		g, err := r.NewContext(nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := must(t)(importIn(t, r, g, "/v.js").Get("v")).String(); got != want {
			t.Errorf("v = %s, want %s", got, want)
		}
		if err := r.InContext(g, func() error {
			arts = append(arts, r.modules().arts["/v.js"])
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	if arts[0] == nil || arts[0] != arts[1] {
		t.Error("two contexts that loaded the same source compiled it twice")
	}
	if arts[1] == arts[2] {
		t.Error("a context that loaded other source got the earlier compile")
	}
}
