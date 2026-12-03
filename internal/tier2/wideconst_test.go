package tier2

import (
	"fmt"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// A wide constant's index is no index into Constants: Build reads it from WideConstants alone, even
// when its low 16 bits reach past the narrow pool, as in a program that compiled with every literal
// wide.
func TestBuildWideConst(t *testing.T) {
	var b strings.Builder
	for i := range 33000 {
		fmt.Fprintf(&b, "o.p%d = 1;\n", i)
	}
	for i := range 17000 {
		fmt.Fprintf(&b, "a.push(\"s%d\", %d.5);\n", i, i)
	}
	b.WriteString("var late = function late(i) { var x = 2.25, y = \"late\"; return [x, y, i]; };\n")
	art := compile(t, "var o = {}, a = [];\n"+b.String())
	fn := fnNamed(t, art, "late")
	past := false
	for pc := int(fn.Proto.Entry); pc < int(fn.Proto.Entry+fn.Proto.Length); pc += bytecode.InstrSize {
		if op, _, lo, _ := bytecode.DecodeAt(art.Code, pc); op == bytecode.OpLoadWideConst && int(lo) >= len(art.Constants) {
			past = true
		}
	}
	if !past {
		t.Fatalf("late loads no wide constant past the %d narrow ones", len(art.Constants))
	}
	if _, err := Build(fn, nil, DefaultOptions()); err != nil {
		t.Logf("declined: %v", err)
	}
}
