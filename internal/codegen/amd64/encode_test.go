//go:build amd64

package amd64

import (
	"fmt"
	"math"
	"slices"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/value"
	"golang.org/x/arch/x86/x86asm"
)

// TestTemplateBranchesLandOnInstructions: every branch and RIP-relative address in a template that
// stays inside it reaches the start of one of its instructions, or its end. Many skip over code by a
// count of its bytes, which a shorter encoding of what they skip (asm.disp) would break. Every op's
// templates are decoded, with and without shapes, their operands in registers whose slots take one
// byte of displacement and registers whose slots take four, reading them from the forward registers or
// not and forwarding their result or not; so are the comparisons with a constant.
func TestTemplateBranchesLandOnInstructions(t *testing.T) {
	u := jitcore.Unit{NameIC: 5, GlobalCache: 6, FnMeta: 7, ForOfTable: 8, IterScratch: 9, TypeofTable: 10, FoldTable: 11,
		PushTable: 12, WideConsts: 200}
	var b TemplateBuf
	check := func(name string, tp Template, ok bool) {
		if !ok {
			return
		}
		if err := checkBranches(tp.Code); err != nil {
			t.Errorf("%s: %v\n% x", name, err, tp.Code)
		}
	}
	for _, shapes := range []bool{false, true} {
		b.SetShapes(shapes)
		for op := range bytecode.Op(bytecode.NumOps) {
			for _, o := range [][4]uint16{{1, 2, 3, 0}, {1, 2, 3, 1}, {1, 2, 1, 0}, {1, 2, 0, 3}, {9, 10, 11, 0}, {40, 41, 42, 1}} {
				if op == bytecode.OpBuiltinFold {
					o[2] %= bytecode.NumBuiltinFolds // a fold row, not a register
				}
				for _, f := range []struct {
					in           uint8
					isBool, tail bool
				}{{0, false, false}, {0, false, true}, {ForwardIn(op), false, false}, {ForwardIn(op), false, true},
					{ForwardBoolIn(op), true, false}, {ForwardBoolIn(op), true, true}} {
					name := fmt.Sprintf("%v %v shapes %v in %d bool %v tail %v", op, o, shapes, f.in, f.isBool, f.tail)
					func() {
						defer func() {
							if r := recover(); r != nil {
								t.Errorf("%s: %v", name, r)
							}
						}()
						b.DropKernels(0)
						b.KernelsAt(0)
						var tp Template
						var ok bool
						if f.in == 0 && !f.tail {
							tp, ok = b.Template(op, o[0], o[1], o[2], o[3], 60, u)
						} else {
							tp, ok = b.ForwardTemplate(op, o[0], o[1], o[2], o[3], 60, u, f.in, f.isBool, f.tail)
						}
						check(name, tp, ok)
					}()
				}
			}
		}
	}
	for _, op := range []bytecode.Op{bytecode.OpStrictEq, bytecode.OpStrictNeq, bytecode.OpJumpIfStrictEq, bytecode.OpJumpIfStrictNeq} {
		for _, kc := range constEqKinds {
			for _, o := range [][2]uint16{{1, 2}, {40, 41}} {
				b.DropKernels(0)
				tp, ok := b.ConstEq(op, o[0], o[1], 3, 2, kc)
				check(fmt.Sprintf("%v %v with %v", op, o, kc), tp, ok)
			}
		}
	}
}

// constEqKinds is the constants the tests compare with (TemplateBuf.ConstEq).
var constEqKinds = []Const{{Kind: value.KindUndefined}, {Kind: value.KindNull}, {Kind: value.KindBool, Payload: 1},
	{Kind: value.KindNumber}, {Kind: value.KindNumber, Payload: math.Float64bits(3)},
	{Kind: value.KindNumber, Payload: math.Float64bits(math.NaN())}}

// checkBranches decodes code and reports a branch or RIP-relative address inside it that does not
// reach the start of an instruction or its end.
func checkBranches(code []byte) error {
	var starts []int
	type ref struct{ at, target int }
	var refs []ref
	for at := 0; at < len(code); {
		in, err := x86asm.Decode(code[at:], 64)
		if err != nil {
			return fmt.Errorf("decode at %d: %v", at, err)
		}
		starts = append(starts, at)
		next := at + in.Len
		if in.PCRel != 0 {
			for _, a := range in.Args {
				switch a := a.(type) {
				case x86asm.Rel:
					refs = append(refs, ref{at, next + int(a)})
				case x86asm.Mem:
					if a.Base == x86asm.RIP {
						refs = append(refs, ref{at, next + int(a.Disp)})
					}
				}
			}
		}
		at = next
	}
	for _, r := range refs {
		if r.target >= 0 && r.target < len(code) && !slices.Contains(starts, r.target) {
			return fmt.Errorf("the instruction at %d reaches %d, inside an instruction", r.at, r.target)
		}
	}
	return nil
}
