package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// Closures: an inner function captures and shares the enclosing function's variables (flat-closure /
// upvalue model).
func TestClosures(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		{"counter", `function mk(){ var n=0; return function(){ return ++n } } var c=mk(); c(); c(); c()`, 3},
		{"independent counters", `function mk(){ var n=0; return function(){ return ++n } } var a=mk(),b=mk(); a(); a(); b()`, 1},
		{"capture param", `function add(x){ return function(y){ return x+y } } add(10)(5)`, 15},
		{"shared mutation", `function mk(){ var n=0; return [function(){n++}, function(){return n}] } var p=mk(); p[0](); p[0](); p[1]()`, 2},
		{"transitive capture", `function a(){ var x=7; return function(){ return function(){ return x } } } a()()()`, 7},
		{"function decl writes outer", `function mk(){ var n=1; function inc(){ n=n*2 } inc(); inc(); return n } mk()`, 4},
		{"capture loop var", `function mk(){ var s=0; for(var i=0;i<3;i++){ s+=i } return function(){return s} } mk()()`, 3},
		{"default referencing param with nested", `function f(a, b=a+1){ function g(){return a+b} return g() } f(3)`, 7},
		{"destructured param captured", `function f([a,b]){ return function(){ return a*10+b } } f([2,5])()`, 25},
		{"catch param captured", `function f(){ try { throw 9 } catch(e){ return function(){ return e } } } f()()`, 9},
		{"leaf function unaffected", `function f(a,b){ var c=a+b; return c*2 } f(3,4)`, 14},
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
