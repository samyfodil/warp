package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// Arrow functions capture `this` lexically from the nearest enclosing non-arrow function: it is exposed as a boxed
// synthetic local the arrow reads as an upvalue; a regular nested function keeps its own `this`.
func TestArrowLexicalThis(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		{"arrow in method", `var o={ x:5, m(){ var f=()=>this.x; return f() } }; o.m()`, 5},
		{"class field arrow", `class C{ x=7; m=()=>this.x } new C().m()`, 7},
		{"nested arrows", `var o={ x:3, m(){ var f=()=>()=>this.x; return f()() } }; o.m()`, 3},
		{"arrow this via call", `var r; (function(){ this.v=9; var g=()=>this.v; r=g() }).call({}); r`, 9},
		{"arrow this plus captured var", `var o={ x:2, m(){ var k=10; var f=()=>this.x+k; return f() } }; o.m()`, 12},
		{"regular fn has its own (non-lexical) this", `var o={ x:1, m(){ var f=function(){ return this===o?1:100 }; return f() } }; o.m()`, 100},
		{"arrow in class method body", `class C{ constructor(){ this.n=8 } go(){ return [1].map(()=>this.n)[0] } } new C().go()`, 8},
		{"deeply nested arrows", `var o={ x:6, m(){ return (()=>(()=>(()=>this.x)()))()() } }; o.m()`, 6},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := mem.New(1<<20, 1<<16)
			v := loadVM(t, m, c.src)
			if err := v.InstallBuiltins(); err != nil {
				t.Fatal(err)
			}
			got, err := v.Run()
			if err != nil {
				t.Fatalf("run: %v", err)
			}
			if !got.IsNumber() || got.Number() != c.want {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
}

// TestArrowLexicalArguments: an arrow's `arguments` is the enclosing non-arrow function's, boxed for the arrow to read.
func TestArrowLexicalArguments(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		{"arrow reads enclosing arg", `function f(){ var g=()=>arguments[0]; return g() } f(42)`, 42},
		{"arrow reads enclosing length", `function f(){ var g=(x)=>arguments.length; return g(99) } f(1,2,3)`, 3},
		{"arg plus length", `function f(){ var g=()=>arguments[0]+arguments.length; return g() } f(40,1)`, 42},
		{"nested arrows", `function f(){ return (()=>(()=>arguments[1])())() } f(5,9)`, 9},
		{"arrow in map", `function f(){ return [1,2].map(()=>arguments[0])[1] } f(7)`, 7},
		{"regular fn keeps own arguments", `function f(){ function g(){ return arguments.length } return g(1,2) } f(9)`, 2},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := mem.New(1<<20, 1<<16)
			v := loadVM(t, m, c.src)
			if err := v.InstallBuiltins(); err != nil {
				t.Fatal(err)
			}
			got, err := v.Run()
			if err != nil {
				t.Fatalf("run: %v", err)
			}
			if !got.IsNumber() || got.Number() != c.want {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
}
