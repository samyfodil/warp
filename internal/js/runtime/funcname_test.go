package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

func TestFuncName(t *testing.T) {
	cases := []struct{ src, want string }{
		{`function foo(){}; foo.name`, "foo"},
		{`(function(){}).name`, ""},
		{`(function bar(){}).name`, "bar"},
		{`var f = function(){}; f.name`, "f"},
		{`var g = () => {}; g.name`, "g"},
		{`let f = function named(){}; f.name`, "named"}, // named expr keeps its own name
		{`var o = {m(){}}; o.m.name`, "m"},
		{`var o = {p: function(){}}; o.p.name`, "p"},
		{`class C {}; C.name`, "C"},
		{`var h = class {}; h.name`, "h"},
		{`var {x = function(){}} = {}; x.name`, "x"},
		{`var [y = () => 1] = []; y.name`, "y"},
		{`function d(a = function(){}){ return a.name }; d()`, "a"},
		{`x = function(){}; x.name`, "x"},
		// Accessor functions get the "get "/"set " prefix (object literal + class, instance + static).
		{`var o = {get g(){}}; Object.getOwnPropertyDescriptor(o,"g").get.name`, "get g"},
		{`var o = {set s(v){}}; Object.getOwnPropertyDescriptor(o,"s").set.name`, "set s"},
		{`class C {get x(){}}; Object.getOwnPropertyDescriptor(C.prototype,"x").get.name`, "get x"},
		{`class C {static set y(v){}}; Object.getOwnPropertyDescriptor(C,"y").set.name`, "set y"},
		// A private method/accessor keeps the `#` in its .name.
		{`var C=class{ #m(){}; g(){return this.#m} }; new C().g().name`, "#m"},
		{`var C=class{ async #m(){}; g(){return this.#m} }; new C().g().name`, "#m"},
		{`var C=class{ *#m(){}; g(){return this.#m} }; new C().g().name`, "#m"},
		{`var C=class{ static #m(){}; static g(){return C.#m} }; C.g().name`, "#m"},
		// Class field initializers get Named Evaluation; a private field keeps the `#`.
		{`class C{ static f = function(){} }; C.f.name`, "f"},
		{`class C{ x = () => 1 }; new C().x.name`, "x"},
		{`var C=class{ static #f = ()=>1; static g(){return C.#f} }; C.g().name`, "#f"},
		// A plain member assignment is NOT a Named-Evaluation position — the function stays anonymous.
		{`var o={}; o.k = function(){}; o.k.name`, ""},
	}
	for _, c := range cases {
		got := evalString(t, c.src)
		if got != c.want {
			t.Errorf("%-42s => %q, want %q", c.src, got, c.want)
		}
	}
}

func TestFuncLength(t *testing.T) {
	cases := []struct {
		src  string
		want float64
	}{
		{`(function(a, b, c){}).length`, 3},
		{`(function(a, b = 1, c){}).length`, 1},
		{`(function(a, ...r){}).length`, 1},
		{`(function(){}).length`, 0},
		{`((a, b) => 0).length`, 2},
		{`function f(a, {b}){}; f.length`, 2},
	}
	for _, c := range cases {
		m := mem.New(1<<20, 1<<16)
		v := loadVM(t, m, c.src)
		if err := v.InstallBuiltins(); err != nil {
			t.Fatalf("InstallBuiltins: %v", err)
		}
		got, err := v.Run()
		if err != nil {
			t.Fatalf("run %q: %v", c.src, err)
		}
		if !got.IsNumber() || got.Number() != c.want {
			t.Errorf("%-32s => %v, want %v", c.src, got, c.want)
		}
	}
}

func evalString(t *testing.T, src string) string {
	t.Helper()
	m := mem.New(1<<20, 1<<16)
	v := loadVM(t, m, src)
	if err := v.InstallBuiltins(); err != nil {
		t.Fatalf("InstallBuiltins: %v", err)
	}
	got, err := v.Run()
	if err != nil {
		t.Fatalf("run %q: %v", src, err)
	}
	s, ok := v.StringContent(got)
	if !ok {
		t.Fatalf("run %q: result %v is not a string", src, got)
	}
	return s
}
