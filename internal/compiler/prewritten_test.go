package compiler

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestPrewrittenVarsDropUndef checks the prologue sets to undefined only the vars a read may find
// unwritten: those the leading statements write first get no LOADUNDEF. want counts the function's
// LOADUNDEFs past those of one with no var (the program's own and the call's this).
func TestPrewrittenVarsDropUndef(t *testing.T) {
	undefs := func(src string) (int, string) {
		dis := bytecode.Disassemble(compileSrc(t, src+"\nf(1)"))
		return strings.Count(dis, "LOADUNDEF"), dis
	}
	base, _ := undefs(`function f(o){ return o }`)
	for _, c := range []struct {
		src  string
		want int
	}{
		{`function f(o){ var a = o.x, b = a + 1; var c; c = b * 2, a = c; return a + b + c }`, 0},
		{`function f(o){ for (var i = 0, n = o.length; i < n; i++) o[i] = i; var r = i; return r }`, 0},
		{`function f(o){ var a = b; var b = 1; return a }`, 1},
		{`function f(o){ if (o) { var a = 1 } var b = 2; return a + b }`, 1},
		{`function f(o){ var a, b = o; if (b) a = b.x; var c = a; return c }`, 1},
		{`function f(o){ var a = 1; var g = function(){ return a }; var c = g(); return c }`, 2}, // a and the call's this
		{`function f(o){ var a = o; { function a(){} } var c = a; return c }`, 1},
		{`function f(o){ var a = 1; function g(){ return a } return g() }`, 2},
		{`function f(o){ var a = eval('1'); return a }`, -1},
		{`function* f(o){ var a = o; yield a }`, 2}, // the var's hole and the final return (base has no dead tail)
	} {
		got, dis := undefs(c.src)
		got -= base
		if c.want >= 0 && got != c.want || c.want < 0 && got == 0 {
			t.Errorf("%s: %d LOADUNDEF, want %d\n%s", c.src, got, c.want, dis)
		}
	}
}
