package kernels

import (
	"encoding/binary"
	"math"
	"testing"

	"github.com/samyfodil/warp/internal/tier2"
	"golang.org/x/arch/arm64/arm64asm"
	"golang.org/x/arch/x86/x86asm"
)

// fcompares are the float compares and what each means.
var fcompares = map[tier2.Op]func(x, y float64) bool{
	tier2.OpKFEq:  func(x, y float64) bool { return x == y },
	tier2.OpKFNe:  func(x, y float64) bool { return x != y },
	tier2.OpKFLt:  func(x, y float64) bool { return x < y },
	tier2.OpKFNlt: func(x, y float64) bool { return !(x < y) },
	tier2.OpKFLe:  func(x, y float64) bool { return x <= y },
	tier2.OpKFNle: func(x, y float64) bool { return !(x <= y) },
}

var fbranchRegs = []fregs{{a: 0, b: 1}, {a: 0, b: 1, keepA: true, keepB: true}, {a: 2, b: 3}}

// TestFBranchAMD64 runs each float compare's branch as the encoder emits it on the flags ucomisd
// sets (CF for below, ZF for equal, all of ZF, PF and CF for unordered) and the conditions the
// jumps test: it is taken just when the compare holds.
func TestFBranchAMD64(t *testing.T) {
	const x, y = 3, 1 // rbx, rcx
	nums := []float64{1, 2, math.NaN()}
	for op, holds := range fcompares {
		for _, f := range fbranchRegs {
			a := &amd64{zfEnd: -1}
			l := a.label()
			a.fbranch(op, x, y, f, l)
			a.emit(0x90)
			a.bind(l)
			code, err := a.code()
			if err != nil {
				t.Fatal(err)
			}
			for _, xv := range nums {
				for _, yv := range nums {
					if got, want := runX86Branch(t, code, map[x86asm.Reg]uint64{x86asm.RAX + x: math.Float64bits(xv), x86asm.RAX + y: math.Float64bits(yv)}), holds(xv, yv); got != want {
						t.Errorf("%v %v of %v and %v: taken %v", op, f, xv, yv, got)
					}
				}
			}
		}
	}
}

// runX86Branch is whether code, a compare and its jumps ahead of a nop, jumps past the nop.
func runX86Branch(t *testing.T, code []byte, regs map[x86asm.Reg]uint64) bool {
	mem := map[int64]uint64{}
	var zf, pf, cf bool
	val := func(a x86asm.Arg) uint64 {
		switch a := a.(type) {
		case x86asm.Reg:
			return regs[a]
		case x86asm.Mem:
			return mem[a.Disp]
		}
		t.Fatalf("operand %v", a)
		return 0
	}
	for pc := 0; pc < len(code); {
		in, err := x86asm.Decode(code[pc:], 64)
		if err != nil {
			t.Fatalf("% x at %d: %v", code, pc, err)
		}
		next := pc + in.Len
		jump := func(c bool) {
			if c {
				next += int(in.Args[0].(x86asm.Rel))
			}
		}
		switch in.Op {
		case x86asm.NOP:
			return false
		case x86asm.MOVQ, x86asm.MOV:
			v := val(in.Args[1])
			switch d := in.Args[0].(type) {
			case x86asm.Reg:
				regs[d] = v
			case x86asm.Mem:
				mem[d.Disp] = v
			}
		case x86asm.UCOMISD:
			p, q := math.Float64frombits(val(in.Args[0])), math.Float64frombits(val(in.Args[1]))
			un := math.IsNaN(p) || math.IsNaN(q)
			zf, pf, cf = un || p == q, un, un || p < q
		case x86asm.JE:
			jump(zf)
		case x86asm.JNE:
			jump(!zf)
		case x86asm.JP:
			jump(pf)
		case x86asm.JNP:
			jump(!pf)
		case x86asm.JA:
			jump(!cf && !zf)
		case x86asm.JAE:
			jump(!cf)
		case x86asm.JB:
			jump(cf)
		case x86asm.JBE:
			jump(cf || zf)
		default:
			t.Fatalf("no model of %v", in)
		}
		pc = next
	}
	return true
}

// TestFBranchARM64 is TestFBranchAMD64 on the flags fcmp sets (NZCV 0110 for equal, 1000 for less,
// 0010 for greater, 0011 for unordered; the conditions used do not read V) and B.cond's conditions.
func TestFBranchARM64(t *testing.T) {
	const x, y = 3, 4
	nums := []float64{1, 2, math.NaN()}
	for op, holds := range fcompares {
		for _, f := range fbranchRegs {
			a := &arm64{s1base: -1}
			l := a.label()
			a.fbranch(op, x, y, f, l)
			a.w(0xD503201F) // nop
			a.bind(l)
			code, err := a.code()
			if err != nil {
				t.Fatal(err)
			}
			for _, xv := range nums {
				for _, yv := range nums {
					if got, want := runA64Branch(t, code, map[arm64asm.Reg]uint64{arm64asm.X0 + x: math.Float64bits(xv), arm64asm.X0 + y: math.Float64bits(yv)}), holds(xv, yv); got != want {
						t.Errorf("%v %v of %v and %v: taken %v", op, f, xv, yv, got)
					}
				}
			}
		}
	}
}

func runA64Branch(t *testing.T, code []byte, regs map[arm64asm.Reg]uint64) bool {
	var n, z, c bool
	for pc := 0; pc < len(code); pc += 4 {
		in, err := arm64asm.Decode(code[pc:])
		if err != nil {
			t.Fatalf("%08x at %d: %v", binary.LittleEndian.Uint32(code[pc:]), pc, err)
		}
		switch in.Op {
		case arm64asm.NOP:
			return false
		case arm64asm.FMOV:
			regs[in.Args[0].(arm64asm.Reg)] = regs[in.Args[1].(arm64asm.Reg)]
		case arm64asm.FCMP:
			p, q := math.Float64frombits(regs[in.Args[0].(arm64asm.Reg)]), math.Float64frombits(regs[in.Args[1].(arm64asm.Reg)])
			switch {
			case math.IsNaN(p) || math.IsNaN(q):
				n, z, c = false, false, true
			case p == q:
				n, z, c = false, true, true
			case p < q:
				n, z, c = true, false, false
			default:
				n, z, c = false, false, true
			}
		case arm64asm.B:
			cond, ok := in.Args[0].(arm64asm.Cond)
			if !ok {
				t.Fatalf("no model of %v", in)
			}
			var holds bool
			switch cond.Value {
			case 0:
				holds = z
			case 1:
				holds = !z
			case 4:
				holds = n
			case 5:
				holds = !n
			case 8:
				holds = c && !z
			case 9:
				holds = !c || z
			default:
				t.Fatalf("no model of %v", in)
			}
			if holds {
				return true
			}
		default:
			t.Fatalf("no model of %v", in)
		}
	}
	return true
}
