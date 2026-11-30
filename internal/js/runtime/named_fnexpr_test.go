package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// A named function expression binds its own name inside its body (`var x = function f(){…f…}`), so it
// can recurse / reference itself; a same-named parameter or var shadows it.
func TestNamedFuncExprSelfRef(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		{"recursion", `var f = function fact(n){ return n<=1?1:n*fact(n-1) }; f(5)`, 120},
		{"typeof self", `var f = function g(){ return typeof g==="function"?1:0 }; f()`, 1},
		{"self captured by nested helper", `var f = function g(){ function h(){ return g } return h()===g?1:0 }; f()`, 1},
		{"self === the value", `var f = function g(){ return g===f?1:0 }; f()`, 1},
		{"param shadows self name", `var f = function g(g){ return g }; f(42)`, 42},
		{"anonymous FE unaffected", `var f = function(n){ return n*2 }; f(8)`, 16},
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
