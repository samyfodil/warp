//go:build arm64

package arm64

import (
	"encoding/binary"
	"fmt"
	"math"
	"slices"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/value"
	"golang.org/x/arch/arm64/arm64asm"
)

// TestColdParts: the linker places a template's cold part (TemplateBuf.Cold) apart from the rest of its
// code, which is sound only when the code before the part ends in an unconditional branch and reaches
// it through the B.conds, CBZs and CBNZs Cold names alone, all to its start; when the part holds the
// template's exits and its forwarded result's reload; and when nothing in the part reaches back before
// it. Every op's templates, with and without shapes, reading their operands from the forward registers
// or not and forwarding their result or not, and the comparisons with a constant, are decoded and
// checked.
func TestColdParts(t *testing.T) {
	u := jitcore.Unit{NameIC: 5, GlobalCache: 6, FnMeta: 7, ForOfTable: 8, IterScratch: 9, TypeofTable: 10, FoldTable: 11,
		PushTable: 12, WideConsts: 200}
	var b TemplateBuf
	split := map[bytecode.Op]bool{}
	check := func(name string, op bytecode.Op, emit func() (Template, bool)) {
		b.DropKernels(0)
		b.KernelsAt(0)
		tp, ok := emit()
		cold, refs := b.Cold()
		if !ok || cold == 0 {
			return
		}
		split[op] = true
		_, _, reload := b.Forwards()
		if err := checkCold(tp, cold, refs, reload, b.Kernels()); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, shapes := range []bool{false, true} {
		b.SetShapes(shapes)
		for op := range bytecode.Op(bytecode.NumOps) {
			for _, o := range [][4]uint16{{1, 2, 3, 0}, {1, 2, 3, 1}, {1, 2, 1, 0}, {1, 2, 2, 0}, {1, 2, 0, 3}} {
				for _, f := range []struct {
					in           uint8
					isBool, tail bool
				}{{0, false, false}, {0, false, true}, {ForwardIn(op), false, false}, {ForwardIn(op), false, true},
					{ForwardBoolIn(op), true, false}, {ForwardBoolIn(op), true, true}} {
					name := fmt.Sprintf("%v %v shapes %v in %d bool %v tail %v", op, o, shapes, f.in, f.isBool, f.tail)
					check(name, op, func() (Template, bool) {
						if f.in == 0 && !f.tail {
							return b.Template(op, o[0], o[1], o[2], o[3], 20, u)
						}
						return b.ForwardTemplate(op, o[0], o[1], o[2], o[3], 20, u, f.in, f.isBool, f.tail)
					})
				}
			}
		}
	}
	for _, op := range []bytecode.Op{bytecode.OpStrictEq, bytecode.OpStrictNeq, bytecode.OpJumpIfStrictEq, bytecode.OpJumpIfStrictNeq} {
		for _, kc := range []Const{{Kind: value.KindUndefined}, {Kind: value.KindNull}, {Kind: value.KindBool, Payload: 1},
			{Kind: value.KindNumber}, {Kind: value.KindNumber, Payload: math.Float64bits(3)},
			{Kind: value.KindNumber, Payload: math.Float64bits(math.NaN())}} {
			check(fmt.Sprintf("%v with %v", op, kc), op, func() (Template, bool) { return b.ConstEq(op, 1, 2, 3, 2, kc) })
		}
	}
	for _, op := range []bytecode.Op{bytecode.OpGetProp, bytecode.OpGetGlobal, bytecode.OpGetBox, bytecode.OpGetUpval,
		bytecode.OpSetBox, bytecode.OpGetCtx, bytecode.OpStrictEq, bytecode.OpStrictNeq, bytecode.OpJumpIfStrictEq,
		bytecode.OpJumpIfStrictNeq, bytecode.OpJumpIfTrue, bytecode.OpJumpIfFalse, bytecode.OpAdd, bytecode.OpInc,
		bytecode.OpNeg, bytecode.OpBitAnd, bytecode.OpBitNot} {
		if !split[op] {
			t.Errorf("%v: no cold part", op)
		}
	}
}

func checkCold(tp Template, cold int, refs []int, reload int, kernels []KernelRef) error {
	if tp.Resume != 0 || len(tp.HostCalls) != 0 {
		return fmt.Errorf("a template that resumes a call is linked whole")
	}
	for _, x := range tp.Exits {
		if x < cold {
			return fmt.Errorf("exit %d before the cold part %d", x, cold)
		}
	}
	if reload != 0 && reload < cold {
		return fmt.Errorf("reload %d before the cold part %d", reload, cold)
	}
	if cold%4 != 0 || cold < 4 {
		return fmt.Errorf("the cold part starts at %d", cold)
	}
	// The branches the linker patches, which go out of the template.
	out := map[int]bool{}
	for _, e := range tp.Edges {
		out[e.Off] = true
	}
	for _, k := range kernels {
		out[int(k.At)] = true
	}
	if w := binary.LittleEndian.Uint32(tp.Code[cold-4:]); w&0xFC000000 != 0x14000000 && w&0xFFFFFC1F != 0xD65F0000 &&
		w&0xFFFFFC1F != 0xD61F0000 {
		return fmt.Errorf("the code before the cold part %d does not end in a branch: %08x", cold, w)
	}
	seen := map[int]bool{}
	for at := 0; at+4 <= len(tp.Code); at += 4 {
		if out[at] {
			continue
		}
		w := binary.LittleEndian.Uint32(tp.Code[at:])
		in, err := arm64asm.Decode(tp.Code[at : at+4])
		if err != nil {
			return fmt.Errorf("decode at %d: %08x: %v", at, w, err)
		}
		rel, ok := arm64asm.PCRel(0), false
		for _, a := range in.Args {
			if r, is := a.(arm64asm.PCRel); is {
				rel, ok = r, true
			}
		}
		if !ok {
			continue
		}
		imm19 := w&0xFF000010 == 0x54000000 || w&0x7E000000 == 0x34000000 // B.cond, CBZ, CBNZ
		switch target := at + int(rel); {
		case at < cold && target >= cold:
			if !slices.Contains(refs, at) || target != cold || !imm19 {
				return fmt.Errorf("%v at %d reaches %d in the cold part but not as a branch Cold names", in, at, target)
			}
			seen[at] = true
		case at >= cold && target < cold:
			return fmt.Errorf("%v at %d in the cold part reaches back to %d", in, at, target)
		}
	}
	for _, r := range refs {
		if !seen[r] {
			return fmt.Errorf("Cold names %d, no branch to the part", r)
		}
	}
	return nil
}
