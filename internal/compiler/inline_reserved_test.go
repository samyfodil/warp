package compiler

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/parser"
)

// TestCalleeInstrsSkipsReservedSlot: the size inlining weighs leaves out a closure's reserved first
// instruction, so the reservation does not move the inlining thresholds.
func TestCalleeInstrsSkipsReservedSlot(t *testing.T) {
	ast, err := parser.Parse("t.js", `function g(x) { return x + 1 } function h(o) { var n = o; return () => n + n + n }`)
	if err != nil {
		t.Fatal(err)
	}
	art, err := Compile(ast)
	if err != nil {
		t.Fatal(err)
	}
	for _, fn := range art.Funcs[1:] {
		body := art.Code[fn.Entry : fn.Entry+fn.Length]
		if op, _, _, _ := bytecode.DecodeAt(body, 0); op != bytecode.OpNop && op != bytecode.OpLoadUpvals {
			t.Fatalf("%s starts with %v, want its reserved instruction", fn.Name, op)
		}
		if got, want := calleeInstrs(body), len(body)/bytecode.InstrSize-1; got != want {
			t.Errorf("%s: calleeInstrs %d, want %d", fn.Name, got, want)
		}
	}
}
