package bytecode

import (
	"slices"
	"testing"
)

type ins struct {
	op      Op
	a, b, c uint16
}

func build(t *testing.T, prog ...ins) []byte {
	t.Helper()
	var e Emitter
	for _, i := range prog {
		if i.op.HasTarget() {
			e.EmitJump(i.op, int(i.a), i.b, i.c)
		} else {
			e.Emit(i.op, i.a, i.b, i.c)
		}
	}
	return e.Code()
}

func opsOf(code []byte) []Op {
	var out []Op
	for pc := 0; pc < len(code); pc += InstrSize {
		op, _, _, _ := DecodeAt(code, pc)
		out = append(out, op)
	}
	return out
}

func target(code []byte, idx int) int { return TargetAt(code, idx*InstrSize) / InstrSize }

func TestOptimizeThreadsForwardJumps(t *testing.T) {
	code := build(t,
		ins{OpJumpIfFalse, 3, 0, 0}, // 0 -> 3 -> 5
		ins{OpReturn, 0, 0, 0},      // 1
		ins{OpNop, 0, 0, 0},         // 2
		ins{OpJump, 5, 0, 0},        // 3
		ins{OpNop, 0, 0, 0},         // 4
		ins{OpReturn, 0, 0, 0},      // 5
	)
	Optimize(code, nil)
	if got := target(code, 0); got != 5 {
		t.Fatalf("branch target %d, want 5", got)
	}
}

func TestOptimizeKeepsDirection(t *testing.T) {
	code := build(t,
		ins{OpJump, 4, 0, 0},   // 0: header jump to the exit
		ins{OpReturn, 0, 0, 0}, // 1
		ins{OpReturn, 0, 0, 0}, // 2
		ins{OpJump, 0, 0, 0},   // 3: back edge to the header
		ins{OpReturn, 0, 0, 0}, // 4
	)
	Optimize(code, nil)
	if got := target(code, 3); got != 0 {
		t.Fatalf("back edge retargeted to %d", got)
	}
}

func TestOptimizeTerminatesOnJumpCycle(t *testing.T) {
	code := build(t,
		ins{OpJumpIfTrue, 1, 0, 0},
		ins{OpJump, 2, 0, 0},
		ins{OpJump, 1, 0, 0},
	)
	Optimize(code, nil)
}

func TestOptimizeFoldsConstantBranch(t *testing.T) {
	code := build(t,
		ins{OpLoadSmallInt, 1, 1, 0},
		ins{OpJumpIfFalse, 4, 1, 0}, // never taken
		ins{OpLoadSmallInt, 1, 7, 0},
		ins{OpJumpIfTrue, 5, 1, 0}, // always taken
		ins{OpReturn, 0, 0, 0},
		ins{OpReturn, 1, 0, 0},
	)
	Optimize(code, nil)
	want := []Op{OpLoadSmallInt, OpNop, OpLoadSmallInt, OpJump, OpNop, OpReturn}
	if got := opsOf(code); !slices.Equal(got, want) {
		t.Fatalf("ops %v, want %v", got, want)
	}
	if target(code, 3) != 5 {
		t.Fatalf("folded jump target %d", target(code, 3))
	}
}

func TestOptimizeKeepsBranchOnOtherRegister(t *testing.T) {
	code := build(t,
		ins{OpLoadSmallInt, 1, 0, 0},
		ins{OpJumpIfFalse, 2, 2, 0},
		ins{OpReturn, 0, 0, 0},
	)
	Optimize(code, nil)
	if got := opsOf(code); got[1] != OpJumpIfFalse {
		t.Fatalf("ops %v", got)
	}
}

func TestOptimizeKeepsBranchAnotherBranchLandsOn(t *testing.T) {
	code := build(t,
		ins{OpJumpIfTrue, 2, 0, 0},
		ins{OpLoadSmallInt, 1, 0, 0},
		ins{OpJumpIfFalse, 4, 1, 0},
		ins{OpReturn, 0, 0, 0},
		ins{OpReturn, 1, 0, 0},
	)
	Optimize(code, nil)
	if got := opsOf(code); got[2] != OpJumpIfFalse {
		t.Fatalf("ops %v", got)
	}
}

func TestOptimizeDropsJumpToNext(t *testing.T) {
	code := build(t, ins{OpJump, 1, 0, 0}, ins{OpReturn, 0, 0, 0})
	Optimize(code, nil)
	if got := opsOf(code); got[0] != OpNop {
		t.Fatalf("ops %v", got)
	}
}

func TestOptimizeClearsUnreachable(t *testing.T) {
	code := build(t,
		ins{OpPushHandler, 5, 0, 0}, // 0
		ins{OpJump, 4, 0, 0},        // 1
		ins{OpLoadSmallInt, 1, 1, 0},
		ins{OpMov, 1, 2, 0},
		ins{OpReturn, 0, 0, 0}, // 4
		ins{OpThrow, 0, 0, 0},  // 5: handler
		ins{OpMov, 1, 2, 0},    // 6: dead
	)
	Optimize(code, nil)
	want := []Op{OpPushHandler, OpJump, OpNop, OpNop, OpReturn, OpThrow, OpNop}
	if got := opsOf(code); !slices.Equal(got, want) {
		t.Fatalf("ops %v, want %v", got, want)
	}
}

func TestOptimizeHandlerOfDeadInstallIsDead(t *testing.T) {
	code := build(t,
		ins{OpReturn, 0, 0, 0},
		ins{OpPushHandler, 3, 0, 0},
		ins{OpReturn, 0, 0, 0},
		ins{OpThrow, 0, 0, 0},
	)
	Optimize(code, nil)
	want := []Op{OpReturn, OpNop, OpNop, OpThrow}
	if got := opsOf(code); !slices.Equal(got, want) {
		t.Fatalf("ops %v, want %v", got, want)
	}
}

func TestOptimizeKeepsFinalTerminator(t *testing.T) {
	code := build(t, ins{OpReturn, 0, 0, 0}, ins{OpMov, 1, 2, 0}, ins{OpReturn, 1, 0, 0})
	Optimize(code, nil)
	want := []Op{OpReturn, OpNop, OpReturn}
	if got := opsOf(code); !slices.Equal(got, want) {
		t.Fatalf("ops %v, want %v", got, want)
	}
}

func TestOptimizeThreadsOnlyThroughLinelessOrSameLineJumps(t *testing.T) {
	prog := []ins{
		{OpPyJumpIfFalse, 2, 0, 0}, // 0, line 2: -> 2
		{OpReturn, 0, 0, 0},        // 1
		{OpJump, 4, 0, 0},          // 2, line 4 (a break)
		{OpReturn, 0, 0, 0},        // 3
		{OpReturn, 0, 0, 0},        // 4
	}
	for _, c := range []struct {
		jumpLine uint32
		want     int
	}{{4, 2}, {2, 4}, {0, 4}, {NoLine, 4}} {
		code := build(t, prog...)
		Optimize(code, []PosEntry{{IP: 0, Pos: 2}, {IP: 2, Pos: c.jumpLine}, {IP: 3, Pos: 5}})
		if got := target(code, 0); got != c.want {
			t.Errorf("jump on line %d: branch target %d, want %d", c.jumpLine, got, c.want)
		}
	}
}
