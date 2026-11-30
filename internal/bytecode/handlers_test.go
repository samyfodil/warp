package bytecode

import (
	"slices"
	"testing"
)

func TestHandlerStacks(t *testing.T) {
	words := Words(build(t,
		ins{OpPushHandler, 7, 3, 0}, // 0: outer, handler at 7 into r3
		ins{OpPushHandler, 6, 4, 0}, // 1: inner
		ins{OpMov, 1, 2, 0},         // 2
		ins{OpPopHandler, 0, 0, 0},  // 3
		ins{OpPopHandler, 0, 0, 0},  // 4
		ins{OpReturn, 0, 0, 0},      // 5
		ins{OpPopHandler, 0, 0, 0},  // 6: inner handler, the outer still installed
		ins{OpReturn, 0, 0, 0},      // 7: outer handler
	))
	m := HandlerStacks(words)
	if m == nil {
		t.Fatal("no map")
	}
	outer, inner := HandlerSite{7, 3}, HandlerSite{6, 4}
	for pc, want := range [][]HandlerSite{nil, {outer}, {outer, inner}, {outer, inner}, {outer}, nil, {outer}, nil} {
		if got := m.Stack(nil, pc); !slices.Equal(got, want) {
			t.Errorf("pc %d: %v, want %v", pc, got, want)
		}
	}
}

func TestHandlerStacksDisagree(t *testing.T) {
	words := Words(build(t,
		ins{OpPushHandler, 5, 3, 0},
		ins{OpJumpIfTrue, 4, 1, 0}, // 1: reaches 4 with the handler
		ins{OpMov, 1, 2, 0},
		ins{OpPopHandler, 0, 0, 0}, // 3: this path pops
		ins{OpMov, 1, 2, 0},        // 4
		ins{OpReturn, 0, 0, 0},     // 5
	))
	if HandlerStacks(words) != nil {
		t.Fatal("map for inconsistent stacks")
	}
}

func TestHandlerStacksNone(t *testing.T) {
	if HandlerStacks(Words(build(t, ins{OpReturn, 0, 0, 0}))) != nil {
		t.Fatal("map for a function with no try")
	}
}
