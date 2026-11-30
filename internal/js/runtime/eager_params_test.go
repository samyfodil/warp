package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

func TestEagerParamInstantiation(t *testing.T) {
	cases := []struct {
		name, src string
		want      float64
	}{
		// Generator: param default throws at CALL time, before .next().
		{"gen default throws at call", `function t(){throw 9}
			function* g({x=t()}){ yield 1 }
			var r=0; try { g({}); r=2 } catch(e){ r=e } r`, 9},
		// Generator: param iterator throws at CALL time.
		{"gen iter throws at call", `var bad={}; bad[Symbol.iterator]=function(){return {next:function(){throw 7}}};
			function* g([x]){ yield 1 }
			var r=0; try { g(bad); r=2 } catch(e){ r=e } r`, 7},
		// Async generator: param default throws synchronously at call.
		{"asyncgen default throws at call", `function t(){throw 5}
			async function* g({x=t()}){ yield 1 }
			var r=0; try { g({}); r=2 } catch(e){ r=e } r`, 5},
		// Generator with good params still works (param destructuring ran, body yields).
		{"gen ok", `function* g([a,b]){ yield a; yield b }
			var it=g([3,4]); it.next().value*10 + it.next().value`, 34},
		// Param default side effect happens at call, not .next().
		{"gen default side effect at call", `var n=0;
			function* g(x=(n=1)){ yield x }
			var it=g(); n`, 1},
		// Generator basic (no params) still works.
		{"gen basic", `function* g(){ yield 1; yield 2 } var it=g(); it.next().value + it.next().value`, 3},
		// First .next() arg is discarded (the body's first yield gets it on the SECOND next).
		{"first next arg discarded", `function* g(){ var a = yield 1; yield a } var it=g(); it.next(99); it.next(7).value`, 7},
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
