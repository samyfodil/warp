//go:build arm64 || amd64

package hot

import (
	"testing"

	"github.com/samyfodil/warp/internal/baseline"
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/tier2"
	"github.com/samyfodil/warp/internal/value"
)

// A recorded kind mask translates bit by bit into the kinds the front end speculates on: an int32
// Number, a Number not an int32 (KindNotInt32), and each other kind's class.
//
// Ablate: return tier2.KindSet(m) from operandKinds; the kinds differ.
func TestOperandKinds(t *testing.T) {
	bit := func(k uint64) uint32 { return 1 << k }
	for _, c := range []struct {
		m    uint32
		want tier2.KindSet
	}{
		{0, 0},
		{bit(value.KindNumber), tier2.SeenInt32},
		{bit(value.KindNumber) | baseline.KindNotInt32, tier2.SeenDouble},
		{bit(value.KindString), tier2.SeenString},
		{bit(value.KindBool) | bit(value.KindUndefined) | bit(value.KindNull), tier2.SeenBool | tier2.SeenNullish},
		{bit(value.KindObject) | bit(value.KindFunction), tier2.SeenObject},
		{bit(value.KindNumber) | bit(value.KindSymbol) | bit(value.KindBigInt), tier2.SeenInt32 | tier2.SeenOther},
	} {
		if got := operandKinds(c.m); got != c.want {
			t.Errorf("operandKinds(%#x) = %#x, want %#x", c.m, got, c.want)
		}
	}
}

// A compile with recorded feedback hands the front end each kind site's operands and each call site's
// one callee, resolved in the caller's unit; without any, the test speculation.
func TestSiteFeedback(t *testing.T) {
	art := &bytecode.Artifact{Funcs: make([]bytecode.FuncProto, 3)}
	src := &tier2.Fn{Art: art, Idx: 1, Ref: 11, Proto: &art.Funcs[1]}
	req := &baseline.Tier2Request{Art: art, Fi: 1, Self: 11, Feedback: &baseline.Feedback{Sites: []baseline.SiteFeedback{
		{PC: 2, Op: bytecode.OpAdd, Kinds: [2]uint32{1 << value.KindNumber, 1 << value.KindString}},
		{PC: 4, Op: bytecode.OpCall, Callee: 12 + 1},
		{PC: 5, Op: bytecode.OpCall, Callee: baseline.CalleeMegamorphic},
	}}}
	fb := siteFeedback(src, req.Self-req.Fi, req.Feedback)
	if b, c := fb.Operands(src, 2); b != tier2.SeenInt32 || c != tier2.SeenString {
		t.Errorf("operands at 2: %#x, %#x", b, c)
	}
	if callee, ok := fb.Callee(src, 4); !ok || callee.Idx != 2 || callee.Ref != 12 {
		t.Errorf("callee at 4: %+v, %v", callee, ok)
	}
	if _, ok := fb.Callee(src, 5); ok {
		t.Errorf("a megamorphic call site has a callee")
	}
	req.Feedback = nil
	defer SetSpeculateForTest(tier2.SeenDouble)()
	if b, _ := siteFeedback(src, req.Self-req.Fi, req.Feedback).Operands(src, 2); b != tier2.SeenDouble {
		t.Errorf("no feedback: operands %#x, want the test speculation", b)
	}
}
