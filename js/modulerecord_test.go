package js

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestModuleRecord(t *testing.T) {
	t.Run("bytecode", func(t *testing.T) { testModuleRecord(t, newRT(t, WithInterpreterOnly())) })
	t.Run("native", func(t *testing.T) { testModuleRecord(t, newRT(t)) })
}

func testModuleRecord(t *testing.T, r *Runtime) {
	var log []string
	r.Set("log", must(t)(r.NewFunction("log", func(c FunctionCall) (Value, error) {
		log = append(log, c.Argument(0).String())
		return Value{}, nil
	})))
	mod := func(url, src string) *Module {
		t.Helper()
		m, err := r.NewSourceModule(url, src)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	val := func(x any) Value {
		t.Helper()
		return must(t)(r.ToValue(x))
	}
	settled := func(p Value) (PromiseState, Value) {
		t.Helper()
		if err := r.RunJobs(); err != nil {
			t.Fatal(err)
		}
		st, res, ok, err := r.PromiseState(p)
		if err != nil || !ok {
			t.Fatalf("not a promise: %v", err)
		}
		return st, res
	}

	t.Run("graph", func(t *testing.T) {
		log = nil
		a := mod("file:///g/a.mjs", `import { b, bump } from "./b.mjs"; log("a " + b); bump(); log("a " + b); export const a = 1;`)
		b := mod("file:///g/b.mjs", `export let b = 1; export function bump() { b++; } log("b");`)
		if got := a.Requests(); len(got) != 1 || got[0].Specifier != "./b.mjs" || got[0].Referrer != "file:///g/a.mjs" {
			t.Fatalf("requests %+v", got)
		}
		if a.Status() != ModuleUninstantiated {
			t.Fatalf("status %d", a.Status())
		}
		a.Link(map[string]*Module{"./b.mjs": b})
		if err := a.Instantiate(); err != nil {
			t.Fatal(err)
		}
		if a.Status() != ModuleInstantiated || b.Status() != ModuleInstantiated {
			t.Fatalf("status %d %d", a.Status(), b.Status())
		}
		p := must(t)(a.Evaluate())
		if st, _ := settled(p); st != PromiseFulfilled {
			t.Fatalf("state %v", st)
		}
		if got := strings.Join(log, "|"); got != "b|a 1|a 2" {
			t.Fatalf("log %q", got)
		}
		if a.Status() != ModuleEvaluated || b.Status() != ModuleEvaluated {
			t.Fatalf("status %d %d", a.Status(), b.Status())
		}
		if v := must(t)(b.Namespace()).tGet(t, "b").tInt(t); v != 2 {
			t.Fatalf("b = %d", v)
		}
		must(t)(a.Evaluate()) // once
		if len(log) != 3 {
			t.Fatalf("re-evaluated: %q", log)
		}
	})

	t.Run("cycle", func(t *testing.T) {
		log = nil
		a := mod("file:///c/a.mjs", `import { b } from "./b.mjs"; export const a = "a"; log("a sees " + b());`)
		b := mod("file:///c/b.mjs", `import { a } from "./a.mjs"; export function b() { return a; } log("b");`)
		a.Link(map[string]*Module{"./b.mjs": b})
		b.Link(map[string]*Module{"./a.mjs": a})
		if err := a.Instantiate(); err != nil {
			t.Fatal(err)
		}
		if st, _ := settled(must(t)(a.Evaluate())); st != PromiseFulfilled {
			t.Fatalf("state %v", st)
		}
		if got := strings.Join(log, "|"); got != "b|a sees a" {
			t.Fatalf("log %q", got)
		}
	})

	t.Run("tla", func(t *testing.T) {
		d := mod("file:///t/d.mjs", `await null; export const d = 4;`)
		m := mod("file:///t/m.mjs", `import { d } from "./d.mjs"; export const m = d + 1;`)
		m.Link(map[string]*Module{"./d.mjs": d})
		if !m.IsGraphAsync() {
			t.Fatal("graph not async")
		}
		if err := m.Instantiate(); err != nil {
			t.Fatal(err)
		}
		if st, _ := settled(must(t)(m.Evaluate())); st != PromiseFulfilled {
			t.Fatalf("state %v", st)
		}
		if v := must(t)(m.Namespace()).tGet(t, "m").tInt(t); v != 5 {
			t.Fatalf("m = %d", v)
		}
	})

	t.Run("tla-capability", func(t *testing.T) {
		// V8 14 settles the top-level capability with undefined a job after the body's promise, which
		// the body's completion value never delays (V8 12 adopted it).
		const ticks = `globalThis.k = 1; Promise.resolve().then(function t() { log("t" + k); if (k++ < 6) Promise.resolve().then(t); });`
		for i, c := range []struct{ src, want string }{
			{ticks + ` await null; log("end");`, "t1|end|t2|t3|evaluated undefined|t4|t5|t6"},
			{ticks + ` await null; log("end"); Promise.resolve(1);`, "t1|end|t2|t3|evaluated undefined|t4|t5|t6"},
			{ticks + ` await null; log("end"); ({ then(r) { log("then"); r(7); } });`, "t1|end|t2|t3|evaluated undefined|t4|t5|t6"},
			{ticks + ` await null; log("end"); export function then(r) { log("then"); r(); }`, "t1|end|t2|t3|evaluated undefined|t4|t5|t6"},
			{`log("end"); ` + ticks + ` await 0;`, "end|t1|t2|t3|evaluated undefined|t4|t5|t6"},
		} {
			log = nil
			a := mod(fmt.Sprintf("file:///t/cap%d.mjs", i), c.src)
			if err := a.Instantiate(); err != nil {
				t.Fatal(err)
			}
			r.Set("evaluate", must(t)(r.NewFunction("evaluate", func(FunctionCall) (Value, error) { return a.Evaluate() })))
			must(t)(r.RunString(`evaluate().then((v) => log("evaluated " + v))`))
			if st, _ := settled(must(t)(a.Evaluate())); st != PromiseFulfilled {
				t.Fatalf("state %v", st)
			}
			if got := strings.Join(log, "|"); got != c.want {
				t.Errorf("%d: order %q, want %q", i, got, c.want)
			}
		}
	})

	t.Run("throw", func(t *testing.T) {
		e := mod("file:///e/e.mjs", `export const x = 1; throw new RangeError("boom");`)
		if err := e.Instantiate(); err != nil {
			t.Fatal(err)
		}
		st, why := settled(must(t)(e.Evaluate()))
		if st != PromiseRejected || why.tGet(t, "message").String() != "boom" {
			t.Fatalf("state %v %v", st, why)
		}
		if e.Status() != ModuleErrored {
			t.Fatalf("status %d", e.Status())
		}
		again := must(t)(e.Evaluate())
		if _, why2 := settled(again); !why2.StrictEquals(why) || !must(t)(e.Error()).StrictEquals(why) {
			t.Fatal("a second evaluation threw something else")
		}
	})

	t.Run("instantiate", func(t *testing.T) {
		a := mod("file:///i/a.mjs", `import { nope } from "./b.mjs";`)
		b := mod("file:///i/b.mjs", `export const yes = 1;`)
		a.Link(map[string]*Module{"./b.mjs": b})
		err := a.Instantiate()
		var ex *Exception
		if !errors.As(err, &ex) || !strings.Contains(ex.Error(), "SyntaxError") || !strings.Contains(ex.Error(), "nope") {
			t.Fatalf("instantiate: %v", err)
		}
	})

	t.Run("link-span", func(t *testing.T) {
		b := mod("file:///s/b.mjs", `export const yes = 1;`)
		for i, c := range []struct {
			src         string
			col, length int
		}{
			{`import nope from "./b.mjs";`, 8, 4},
			{`import { nope } from "./b.mjs";`, 10, 4},
			{`import { nope as x } from "./b.mjs";`, 10, 4},
			{`import { "no pe" as x } from "./b.mjs";`, 10, 7},
			{`export { nope } from "./b.mjs";`, 10, 4},
			{`export { nope as x } from "./b.mjs";`, 10, 9},
		} {
			a := mod(fmt.Sprintf("file:///s/a%d.mjs", i), c.src)
			a.Link(map[string]*Module{"./b.mjs": b})
			var le *LinkError
			if err := a.Instantiate(); !errors.As(err, &le) || le.Line != 1 || le.Column != c.col || le.Length != c.length {
				t.Errorf("%s: %v %+v", c.src, err, le)
			}
		}
	})

	t.Run("synthetic", func(t *testing.T) {
		s, err := r.NewSyntheticModule("node:thing", []string{"default", "n"}, func(m *Module) error {
			if err := m.SetExport("n", val(1)); err != nil {
				return err
			}
			return m.SetExport("default", val("d"))
		})
		if err != nil {
			t.Fatal(err)
		}
		u := mod("file:///s/u.mjs", `import d, { n } from "node:thing"; import * as ns from "node:thing"; export const got = () => d + n + ns.n;`)
		u.Link(map[string]*Module{"node:thing": s})
		if err := u.Instantiate(); err != nil {
			t.Fatal(err)
		}
		if st, why := settled(must(t)(u.Evaluate())); st != PromiseFulfilled {
			t.Fatalf("state %v %v", st, why)
		}
		got := must(t)(u.Namespace()).tGet(t, "got")
		if v := must(t)(r.Call(got, Value{})).String(); v != "d11" {
			t.Fatalf("got %q", v)
		}
		if err := s.SetExport("n", val(5)); err != nil {
			t.Fatal(err)
		}
		if v := must(t)(r.Call(got, Value{})).String(); v != "d55" {
			t.Fatalf("after SetExport got %q", v)
		}
	})

	t.Run("dynamic", func(t *testing.T) {
		target := mod("file:///d/t.mjs", `export const t = "T";`)
		if err := target.Instantiate(); err != nil {
			t.Fatal(err)
		}
		var seen []string
		r.SetDynamicImport(func(ref ImportReferrer, spec string, attrs map[string]string) (Value, error) {
			seen = append(seen, ref.Name+" "+ref.HostDefined.String()+" "+spec+" "+attrs["type"])
			if spec == "missing" {
				return Value{}, errors.New("no such module")
			}
			p := must(t)(target.Evaluate())
			return r.Call(must(t)(p.Get("then")), p, must(t)(r.NewFunction("", func(FunctionCall) (Value, error) { return target.Namespace() })))
		})
		defer r.SetDynamicImport(nil)
		m := mod("file:///d/m.mjs", `export const p = import("./t.mjs", { with: { type: "x" } }); export const q = import("missing");`)
		if err := m.SetHostDefined(val("HD")); err != nil {
			t.Fatal(err)
		}
		if err := m.Instantiate(); err != nil {
			t.Fatal(err)
		}
		settled(must(t)(m.Evaluate()))
		ns := must(t)(m.Namespace())
		if st, v := settled(ns.tGet(t, "p")); st != PromiseFulfilled || v.tGet(t, "t").String() != "T" {
			t.Fatalf("p %v %v", st, v)
		}
		if st, v := settled(ns.tGet(t, "q")); st != PromiseRejected || !strings.Contains(v.String(), "TypeError: no such module") {
			t.Fatalf("q %v %v", st, v)
		}
		if got := strings.Join(seen, "|"); got != "file:///d/m.mjs HD ./t.mjs x|file:///d/m.mjs HD missing " {
			t.Fatalf("seen %q", got)
		}
	})

	t.Run("script", func(t *testing.T) {
		var seen []string
		r.SetDynamicImport(func(ref ImportReferrer, spec string, attrs map[string]string) (Value, error) {
			seen = append(seen, ref.Name+" "+ref.HostDefined.String()+" "+spec)
			return val(1), nil
		})
		defer r.SetDynamicImport(nil)
		if _, err := r.RunScriptWith("/s/script.js", `import("a"); eval('import("b")'); new Function('return import("c")')();`, val("SHD")); err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(seen, "|"); got != "/s/script.js SHD a|/s/script.js SHD b|/s/script.js SHD c" {
			t.Fatalf("seen %q", got)
		}
	})

	// V8's import() returns the promise HostImportModuleDynamically returned, so a settled one's
	// reactions run a turn later, not after an adoption's two more.
	t.Run("dynamic-promise", func(t *testing.T) {
		r.SetDynamicImport(func(ImportReferrer, string, map[string]string) (Value, error) {
			return r.RunScriptWith("/s/hook.js", `globalThis.made = Promise.reject(new Error("r"))`, val("H"))
		})
		defer r.SetDynamicImport(nil)
		got, err := r.RunScriptWith("/s/p.js", `var p = import("x"); var same = p === globalThis.made; p.catch(() => {});
same`, val("P"))
		if err != nil {
			t.Fatal(err)
		}
		if !got.ToBoolean() {
			t.Fatal("import() is not the promise the hook returned")
		}
	})

	// The frame of the code an import() is in, where the hook runs. V8 gives the import no position
	// of its own, so it reports the last one before it: its statement's, a comma operand's, a method
	// read's. The wants are node 23.11.1's.
	t.Run("import-site", func(t *testing.T) {
		const o = "var o = { m(p) { globalThis.P = p; }, n: { m(p) { globalThis.P = p; } } };\n"
		for _, c := range []struct{ src, want string }{
			{`import("x")`, "1:1"},
			{"1;\nimport(\"x\")", "2:1"},
			{"var a = 1;\n  import(\"x\");", "2:3"},
			{"var a = 1;\nvar p = import(\"x\")", "2:9"},
			{"foo(import(\"x\"));\nfunction foo(p) {}", "1:1"},
			{"if (1) import(\"x\")", "1:8"},
			{"{\n  import(\"x\");\n}", "2:3"},
			{"P = import(\n \"x\")", "1:1"},
			{`P = [1, import("x")][1]`, "1:1"},
			{`P = 1 && import("x")`, "1:1"},
			{`P = true ? import("x") : 0`, "1:1"},
			{`P = {a: import("x")}.a`, "1:9"},
			{`P = (0, import("x"))`, "1:9"},
			{`P = (0, 1, import("x"))`, "1:12"},
			{`P = (0, import("x"), 1)`, "1:9"},
			{`P = (0, [import("x")])[0]`, "1:9"},
			{`P = (0, 1 + 1, [import("x")])[0]`, "1:16"},
			{`P = (1 + 1, import("x"))`, "1:13"},
			{`x => 1, import("x")`, "1:9"},
			{`var q; P = (q = import("x"), 1)`, "1:8"},
			{o + `o.m(import("x"))`, "2:3"},
			{o + `o["m"](import("x"))`, "2:2"},
			{o + `o.n.m(import("x"))`, "2:5"},
			{o + `o?.m(import("x"))`, "2:2"},
			{o + `P = o.m(import("x"))`, "2:7"},
			{"(function f() {\n  return import(\"x\");\n})()", "f (/s/p.js:2:3)|/s/p.js:3:3"},
			{"async function g() { await import(\"x\"); }\ng()", "g (/s/p.js:1:22)|/s/p.js:2:1"},
			{`P = new Promise((r) => r(import("x")))`, "/s/p.js:1:24|/s/p.js:1:5"},
		} {
			var stack string
			r.SetDynamicImport(func(ImportReferrer, string, map[string]string) (Value, error) {
				v, err := r.RunScriptWith("/s/h.js", `new Error("x").stack`, Value{})
				stack = v.String()
				return v, err
			})
			if _, err := r.RunScriptWith("/s/p.js", c.src, Value{}); err != nil {
				t.Fatal(err)
			}
			var frames []string
			for _, l := range strings.Split(stack, "\n") {
				if l = strings.TrimSpace(l); strings.Contains(l, "/s/p.js") {
					frames = append(frames, strings.TrimPrefix(l, "at "))
				}
			}
			want := c.want
			if !strings.Contains(want, "/") {
				want = "/s/p.js:" + want
			}
			if got := strings.Join(frames, "|"); got != want {
				t.Errorf("%q: frames %q, want %q", c.src, got, want)
			}
		}
		r.SetDynamicImport(nil)
	})

	t.Run("meta", func(t *testing.T) {
		r.SetImportMeta(func(m *Module, meta Value) error { return meta.Set("url", m.URL()) })
		defer r.SetImportMeta(nil)
		m := mod("file:///m/m.mjs", `export const u = import.meta.url;`)
		if err := m.Instantiate(); err != nil {
			t.Fatal(err)
		}
		settled(must(t)(m.Evaluate()))
		if v := must(t)(m.Namespace()).tGet(t, "u").String(); v != "file:///m/m.mjs" {
			t.Fatalf("url %q", v)
		}
	})

	t.Run("early-namespace", func(t *testing.T) {
		m := mod("file:///z/m.mjs", `export const x = 1; export var v = 2; export function f() {}`)
		if _, err := m.Namespace(); err == nil || !strings.Contains(err.Error(), "ReferenceError") {
			t.Fatalf("namespace before instantiation: %v", err)
		}
		if err := m.Instantiate(); err != nil {
			t.Fatal(err)
		}
		early := must(t)(m.Namespace())
		if _, err := early.Get("x"); err == nil || !strings.Contains(err.Error(), "ReferenceError") {
			t.Fatalf("x before evaluation: %v", err)
		}
		if !early.tGet(t, "v").IsUndefined() {
			t.Fatal("v before evaluation")
		}
		settled(must(t)(m.Evaluate()))
		ns := must(t)(m.Namespace())
		if !ns.StrictEquals(early) || ns.tGet(t, "x").tInt(t) != 1 || ns.tGet(t, "v").tInt(t) != 2 || !ns.tGet(t, "f").IsFunction() {
			t.Fatal("namespace after evaluation")
		}
	})

	t.Run("origin", func(t *testing.T) {
		for _, c := range []struct{ src, at string }{
			{"\n  throw new Error('o');", "file:///o/a.mjs:7:9"},
			{"throw new Error('o');", "file:///o/a.mjs:6:10"},
		} {
			m, err := r.NewSourceModuleAt("file:///o/a.mjs", c.src, 5, 3)
			if err != nil {
				t.Fatal(err)
			}
			if err := m.Instantiate(); err != nil {
				t.Fatal(err)
			}
			if _, why := settled(must(t)(m.Evaluate())); !strings.Contains(why.tGet(t, "stack").String(), c.at) {
				t.Fatalf("%q: stack %q, want %s", c.src, why.tGet(t, "stack").String(), c.at)
			}
		}
		site := func(src string, line, col int) SyntaxSite {
			t.Helper()
			_, err := r.NewSourceModuleAt("file:///o/s.mjs", src, line, col)
			var ex *Exception
			if !errors.As(err, &ex) {
				t.Fatalf("%q: %v", src, err)
			}
			s, ok := ex.Site()
			if !ok {
				t.Fatalf("%q: no site", src)
			}
			return s
		}
		for _, c := range []struct {
			src   string
			shift int
		}{{"let let = 1;", 4}, {"let x;\nlet let = 1;", 0}} {
			at, plain := site(c.src, 2, 4), site(c.src, 0, 0)
			if at.Line != plain.Line+2 || at.StartColumn != plain.StartColumn+c.shift || at.SourceLine != plain.SourceLine {
				t.Fatalf("%q: site %+v, without offsets %+v", c.src, at, plain)
			}
		}
	})

	t.Run("same-url", func(t *testing.T) {
		a := mod("file:///u/a.mjs", `export const v = "first";`)
		b := mod("file:///u/a.mjs", `export const v = "second";`)
		m := mod("file:///u/m.mjs", `import { v } from "./a.mjs"; export { v };`)
		m.Link(map[string]*Module{"./a.mjs": b})
		if err := m.Instantiate(); err != nil {
			t.Fatal(err)
		}
		settled(must(t)(m.Evaluate()))
		if v := must(t)(m.Namespace()).tGet(t, "v").String(); v != "second" {
			t.Fatalf("v %q", v)
		}
		if a.Status() != ModuleUninstantiated || b.URL() != a.URL() {
			t.Fatal("the first module was touched")
		}
	})
}
