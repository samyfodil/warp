package compiler

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestCallResultWritesLocal checks a call stored to a plain local writes it directly: no MOV more
// than the same call returned.
func TestCallResultWritesLocal(t *testing.T) {
	movs := func(src string) (int, string) {
		dis := bytecode.Disassemble(compileSrc(t, src+"\nf(1)"))
		return strings.Count(dis, "MOV "), dis
	}
	for _, c := range []struct{ src, ret string }{
		{`function f(o){ var x = g(o); return x }`, `function f(o){ return g(o) }`},
		{`function f(o){ let x = 1; x = g(o); return x }`, `function f(o){ let x = 1; return g(o) }`},
		{`function f(o){ const x = o.m(o); return x }`, `function f(o){ return o.m(o) }`},
	} {
		want, _ := movs(c.ret)
		if got, dis := movs(c.src); got != want {
			t.Errorf("%s: %d MOV, want %d\n%s", c.src, got, want, dis)
		}
	}
}
