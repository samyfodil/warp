package js

import (
	"strings"
	"testing"
)

// CompileFunction and a ScriptOrigin's offsets against V8's answers (node 23.11's vm.compileFunction
// and vm.Script give each want).
func TestCompileFunction(t *testing.T) {
	r := newRT(t)
	cf := func(src string, o ScriptOrigin, params []string, exts ...Value) Value {
		t.Helper()
		return must(t)(r.CompileFunction(Value{}, src, o, params, exts))
	}
	top := func(f Value) string {
		t.Helper()
		if err := r.Set("f", f); err != nil {
			t.Fatal(err)
		}
		return must(t)(r.RunString(`try { f(); "no throw" } catch (e) { e.stack.split("\n").slice(0, 2).join(" | ") }`)).String()
	}
	f := cf("return 1", ScriptOrigin{}, []string{"a", "b"})
	if err := r.Set("f", f); err != nil {
		t.Fatal(err)
	}
	if got := must(t)(r.RunString(`JSON.stringify([f.toString(), f.name, f.length, f(1, 2)])`)).String(); got != `["function (a, b) {\nreturn 1\n}","",2,1]` {
		t.Errorf("shape: %s", got)
	}
	if got := top(cf("\n  throw new Error(\"x\")", ScriptOrigin{Name: "f.js", LineOffset: 3, ColumnOffset: 5}, nil)); got != "Error: x |     at f.js:5:9" {
		t.Errorf("second line: %s", got)
	}
	placed := cf(`throw new Error("y")`, ScriptOrigin{Name: "h.js", LineOffset: 3, ColumnOffset: 5}, nil)
	if got := top(placed); got != "Error: y |     at h.js:4:12" {
		t.Errorf("first line: %s", got)
	}
	inner := cf(`function inner() { return new Error("i").stack.split("\n")[1] } return inner`, ScriptOrigin{Name: "i.js", LineOffset: 1, ColumnOffset: 2}, nil)
	if err := r.Set("f", inner); err != nil {
		t.Fatal(err)
	}
	if got := must(t)(r.RunString(`f()() + " " + f().toString()`)).String(); got != `    at inner (i.js:2:29) function inner() { return new Error("i").stack.split("\n")[1] }` {
		t.Errorf("inner: %s", got)
	}
	e1 := must(t)(r.RunString(`({ x: 1, y: 2 })`))
	e2 := must(t)(r.RunString(`({ y: 3 })`))
	ext := cf("return [x, y, typeof z, typeof $ext0, typeof $ext1, x + y]", ScriptOrigin{}, nil, e1, e2)
	if err := r.Set("f", ext); err != nil {
		t.Fatal(err)
	}
	if got := must(t)(r.RunString(`JSON.stringify([f(), f.toString()])`)).String(); got != `[[1,3,"undefined","undefined","undefined",4],"function () {\nreturn [x, y, typeof z, typeof $ext0, typeof $ext1, x + y]\n}"]` {
		t.Errorf("extensions: %s", got)
	}
	for _, src := range []string{"}, function() {", "return (", "}); (function () {"} {
		if _, err := r.CompileFunction(Value{}, src, ScriptOrigin{}, nil, nil); err == nil || !strings.Contains(err.Error(), "SyntaxError") {
			t.Errorf("%q compiled: %v", src, err)
		}
	}
	for _, p := range []string{"a b", "a = 1", "", "{a}", "class"} {
		if _, err := r.CompileFunction(Value{}, "return 1", ScriptOrigin{}, []string{p}, nil); err == nil || !strings.Contains(err.Error(), "SyntaxError") {
			t.Errorf("parameter %q: %v", p, err)
		}
	}
	strict := cf(`"use strict"; return [this, arguments.length]`, ScriptOrigin{}, []string{"a"})
	if err := r.Set("f", strict); err != nil {
		t.Fatal(err)
	}
	if got := must(t)(r.RunString(`JSON.stringify(f(1, 2, 3))`)).String(); got != `[null,3]` {
		t.Errorf("strict: %s", got)
	}
	if _, err := r.CompileFunction(Value{}, `"use strict"; return 1`, ScriptOrigin{}, []string{"eval"}, nil); err == nil {
		t.Error("a strict body bound eval as a parameter")
	}
	for _, c := range []struct {
		src  string
		o    ScriptOrigin
		want string
	}{
		{"\nnew Error(\"z\").stack", ScriptOrigin{Name: "sc.js", LineOffset: 2, ColumnOffset: 4}, "    at sc.js:4:1"},
		{`new Error("z").stack`, ScriptOrigin{Name: "sc2.js", LineOffset: 2, ColumnOffset: 4}, "    at sc2.js:3:5"},
	} {
		v := must(t)(r.RunScriptFrom(Value{}, c.src, c.o))
		if got := strings.Split(v.String(), "\n")[1]; got != c.want {
			t.Errorf("script %s: %s", c.o.Name, got)
		}
	}
	prog, err := Compile("p.js", `new Error("p").stack`)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Split(must(t)(r.RunProgramFrom(prog, ScriptOrigin{Name: "p.js", LineOffset: 2, ColumnOffset: 4})).String(), "\n")[1]; got != "    at p.js:3:5" {
		t.Errorf("program: %s", got)
	}
	ctx := must(t)(r.NewContext(nil))
	if err := ctx.Set("v", 7); err != nil {
		t.Fatal(err)
	}
	cx := must(t)(r.CompileFunction(ctx, "return v * w + (typeof g === \"undefined\" ? 0 : 100)", ScriptOrigin{}, []string{"w"}, nil))
	if err := r.Set("g", ctx); err != nil {
		t.Fatal(err)
	}
	if got := must(t)(cx.Call(Value{}, must(t)(r.ToValue(6)))).String(); got != "42" {
		t.Errorf("in a context: %s", got)
	}
	again := cf(`throw new Error("y")`, ScriptOrigin{Name: "h.js"}, nil)
	if got := top(again); got != "Error: y |     at h.js:1:7" {
		t.Errorf("one source under two origins: %s", got)
	}
	if got := top(placed); got != "Error: y |     at h.js:4:12" {
		t.Errorf("the first of one source under two origins: %s", got)
	}
}

// A function compiled ahead of time is the function CompileFunction gives, through a Marshal and a
// LoadProgram too.
func TestCompileFunctionProgram(t *testing.T) {
	p, err := CompileFunctionProgram("m.js", "if (a) throw new Error(\"m\");\nreturn a + b", []string{"a", "b"})
	if err != nil {
		t.Fatal(err)
	}
	data, err := p.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadProgram(data)
	if err != nil {
		t.Fatal(err)
	}
	for _, prog := range []*Program{p, loaded} {
		r := newRT(t)
		f := must(t)(r.RunProgramFrom(prog, ScriptOrigin{Name: "m.js", LineOffset: 1}))
		if err := r.Set("f", f); err != nil {
			t.Fatal(err)
		}
		got := must(t)(r.RunString(`JSON.stringify([f.toString(), f.length, f(0, 2), (() => { try { f(1) } catch (e) { return e.stack.split("\n")[1] } })()])`)).String()
		if want := `["function (a, b) {\nif (a) throw new Error(\"m\");\nreturn a + b\n}",2,2,"    at m.js:2:14"]`; got != want {
			t.Errorf("got  %s\nwant %s", got, want)
		}
	}
	if _, err := CompileFunctionProgram("bad.js", "}, function () {", nil); err == nil {
		t.Error("a body that closes the function compiled")
	}
}
