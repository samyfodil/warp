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
		for op := range bytecode.OpPyAdd { // Python's ops: TestPyColdParts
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
		if target := at + int(rel); (at < cold) != (target < cold) {
			if !slices.Contains(refs, at) || BranchTarget(tp.Code, at) != target {
				return fmt.Errorf("%v at %d reaches %d across the cold part but not as a branch Cold names", in, at, target)
			}
			seen[at] = true
		}
	}
	for _, r := range refs {
		if !seen[r] {
			return fmt.Errorf("Cold names %d, no branch to the part", r)
		}
	}
	return nil
}

// TestPyColdParts is TestColdParts for the Python templates: each one the linker would split (no exit
// before its cold part, no call resumed) is checked, with and without deaths.
func TestPyColdParts(t *testing.T) {
	var b TemplateBuf
	split := map[string]bool{}
	check := func(name string, tp Template, ok bool) {
		cold, refs := b.Cold()
		if !ok || cold == 0 || slices.ContainsFunc(tp.Exits, func(x int) bool { return x < cold }) {
			return
		}
		split[name] = true
		tp.Resume, tp.HostCalls = 0, nil // a Python call's continuation may be in either part
		if err := checkCold(tp, cold, refs, 0, b.Kernels()); err != nil {
			t.Errorf("%s: %v\n% x", name, err, tp.Code)
		}
	}
	for _, d := range [][]uint16{nil, {3}, {2, 3}} {
		for op := bytecode.OpPyAdd; op < bytecode.Op(bytecode.NumOps); op++ {
			b.DropKernels(0)
			b.KernelsAt(0)
			tp, ok := b.PyTemplate(op, 1, 2, 3, d)
			check(op.String(), tp, ok)
		}
		for _, op := range []bytecode.Op{bytecode.OpPyGetAttr, bytecode.OpPyLoadMethod, bytecode.OpPySetAttr} {
			b.DropKernels(0)
			b.KernelsAt(0)
			tp, ok := b.PyAttrTemplate(op, 1, 2, 3, d, 4096, 7, 0)
			check("attr "+op.String(), tp, ok)
			b.DropKernels(0)
			b.KernelsAt(0)
			tp, ok = b.PyAttrTemplate(op, 1, 5, 3, d, 4096, 7, 0)
			check("attr self "+op.String(), tp, ok)
		}
		for _, op := range []bytecode.Op{bytecode.OpPyGetItem, bytecode.OpPySetItem} {
			b.DropKernels(0)
			b.KernelsAt(0)
			tp, ok := b.PySubscrTemplate(op, 1, 2, 3, d, 4096, 7)
			check("subscr "+op.String(), tp, ok)
		}
		b.DropKernels(0)
		b.KernelsAt(0)
		tp, ok := b.PyGlobalTemplate(1, d, 4096, 8192, 12288, 16384)
		check("global", tp, ok)
		for _, op := range []bytecode.Op{bytecode.OpPyCall, bytecode.OpPyCallMethod} {
			b.DropKernels(0)
			b.KernelsAt(0)
			tp, ok := b.PyCallTemplate(op, 1, 2, 2, 7, 1, d)
			check("call "+op.String(), tp, ok)
		}
	}
	for _, name := range []string{"PYADD", "PYSUB", "PYMUL", "attr PYGETATTR", "attr PYLOADMETHOD", "attr PYSETATTR", "global"} {
		if !split[name] {
			t.Errorf("%s: not split", name)
		}
	}
}
