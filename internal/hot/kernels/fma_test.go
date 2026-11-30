package kernels

import (
	"encoding/binary"
	"math"
	"testing"

	"golang.org/x/arch/arm64/arm64asm"
	"golang.org/x/arch/x86/x86asm"
)

// fmaRegs are fma's operands' registers (z the scratch register for one) and its floating-point
// registers, kept or not.
var fmaRegs = []fregs{
	{a: 0, b: 1, c: 2}, {a: 0, b: 1, c: 2, keepA: true, keepB: true, keepC: true},
	{a: 3, b: 5, c: 6, keepB: true}, {a: 7, b: 4, c: 1, keepA: true, keepC: true},
}

// fmaNums are x, y and z whose product rounded before the sum makes 0, not the fused -2^-60.
var fmaNums = [3]float64{1 + 0x1p-30, 1 - 0x1p-30, -1}

// TestFMAAMD64 runs fma as the encoder emits it: dst is x*y + z rounded once, the XMM registers it
// keeps are as they were, and no other XMM register changes.
func TestFMAAMD64(t *testing.T) {
	for _, z := range []int{x86DX, x86R13} {
		for _, f := range fmaRegs {
			a := &amd64{zfEnd: -1}
			a.fma(x86AX, x86BX, x86CX, z, f)
			code, err := a.code()
			if err != nil {
				t.Fatal(err)
			}
			regs := map[x86asm.Reg]uint64{}
			for i := range 16 {
				regs[x86asm.X0+x86asm.Reg(i)] = uint64(0x1000 + i)
			}
			regs[x86asm.RBX] = math.Float64bits(fmaNums[0])
			regs[x86asm.RCX] = math.Float64bits(fmaNums[1])
			regs[x86asm.RAX+x86asm.Reg(z)] = math.Float64bits(fmaNums[2])
			runX86(t, code, regs)
			if got := math.Float64frombits(regs[x86asm.RAX]); got != -0x1p-60 {
				t.Errorf("z %d %+v: %v", z, f, got)
			}
			for i := range 16 {
				if (i != f.a || f.keepA) && (i != f.b || f.keepB) && regs[x86asm.X0+x86asm.Reg(i)] != uint64(0x1000+i) {
					t.Errorf("z %d %+v: X%d is %#x", z, f, i, regs[x86asm.X0+x86asm.Reg(i)])
				}
			}
		}
	}
}

// runX86 runs code's moves and vfmadd213sd on regs and memory words at RSI.
func runX86(t *testing.T, code []byte, regs map[x86asm.Reg]uint64) {
	mem := map[int64]uint64{}
	val := func(a x86asm.Arg) uint64 {
		switch a := a.(type) {
		case x86asm.Reg:
			return regs[a]
		case x86asm.Mem:
			if a.Base != x86asm.RSI || a.Index != 0 {
				t.Fatalf("operand %v", a)
			}
			return mem[a.Disp]
		}
		t.Fatalf("operand %v", a)
		return 0
	}
	for pc := 0; pc < len(code); {
		if code[pc] == 0xC4 {
			b1, b2, op, modrm := code[pc+1], code[pc+2], code[pc+3], code[pc+4]
			if b1&0x1F != 2 || b2&0x83 != 0x81 || op != 0xA9 || modrm>>6 != 2 || modrm&7 != x86SI {
				t.Fatalf("% x at %d: no model", code[pc:pc+5], pc)
			}
			dst := x86asm.X0 + x86asm.Reg(modrm>>3&7|(^b1>>7&1)<<3)
			src := x86asm.X0 + x86asm.Reg(^b2>>3&15)
			m := mem[int64(int32(binary.LittleEndian.Uint32(code[pc+5:])))]
			regs[dst] = math.Float64bits(math.FMA(math.Float64frombits(regs[src]), math.Float64frombits(regs[dst]), math.Float64frombits(m)))
			pc += 9
			continue
		}
		in, err := x86asm.Decode(code[pc:], 64)
		if err != nil {
			t.Fatalf("% x at %d: %v", code, pc, err)
		}
		switch in.Op {
		case x86asm.MOVQ, x86asm.MOV:
			v := val(in.Args[1])
			switch d := in.Args[0].(type) {
			case x86asm.Reg:
				regs[d] = v
			case x86asm.Mem:
				mem[d.Disp] = v
			}
		default:
			t.Fatalf("no model of %v", in)
		}
		pc += in.Len
	}
}

// TestFMAARM64 is TestFMAAMD64 for arm64's fmadd, its FP registers and the spill word it keeps one in.
func TestFMAARM64(t *testing.T) {
	for _, z := range []int{6, a64S1} {
		for _, f := range fmaRegs {
			a := &arm64{s1base: -1}
			a.fma(4, 5, 7, z, f)
			code, err := a.code()
			if err != nil {
				t.Fatal(err)
			}
			regs := map[arm64asm.Reg]uint64{}
			for i := range 32 {
				regs[arm64asm.D0+arm64asm.Reg(i)] = uint64(0x1000 + i)
			}
			regs[arm64asm.X5] = math.Float64bits(fmaNums[0])
			regs[arm64asm.X7] = math.Float64bits(fmaNums[1])
			regs[arm64asm.X0+arm64asm.Reg(z)] = math.Float64bits(fmaNums[2])
			runA64(t, code, regs)
			if got := math.Float64frombits(regs[arm64asm.X4]); got != -0x1p-60 {
				t.Errorf("z %d %+v: %v", z, f, got)
			}
			for i := range 32 {
				if (i != f.a || f.keepA) && (i != f.b || f.keepB) && (i != f.c || f.keepC) && regs[arm64asm.D0+arm64asm.Reg(i)] != uint64(0x1000+i) {
					t.Errorf("z %d %+v: D%d is %#x", z, f, i, regs[arm64asm.D0+arm64asm.Reg(i)])
				}
			}
		}
	}
}

// runA64 runs code's fmov, fmadd and the FP stores and loads at the arena (R1) on regs.
func runA64(t *testing.T, code []byte, regs map[arm64asm.Reg]uint64) {
	mem := map[uint32]uint64{}
	for pc := 0; pc < len(code); pc += 4 {
		w := binary.LittleEndian.Uint32(code[pc:])
		in, err := arm64asm.Decode(code[pc:])
		if err != nil {
			t.Fatalf("%08x at %d: %v", w, pc, err)
		}
		reg := func(i int) arm64asm.Reg { return in.Args[i].(arm64asm.Reg) }
		switch in.Op {
		case arm64asm.FMOV:
			regs[reg(0)] = regs[reg(1)]
		case arm64asm.FMADD:
			f := func(i int) float64 { return math.Float64frombits(regs[reg(i)]) }
			regs[reg(0)] = math.Float64bits(math.FMA(f(1), f(2), f(3)))
		case arm64asm.STR, arm64asm.LDR:
			if w&0xFFC003E0 != 0xFD000000|a64Arena<<5 && w&0xFFC003E0 != 0xFD400000|a64Arena<<5 {
				t.Fatalf("no model of %v", in)
			}
			if in.Op == arm64asm.STR {
				mem[w>>10&0xFFF] = regs[reg(0)]
			} else {
				regs[reg(0)] = mem[w>>10&0xFFF]
			}
		default:
			t.Fatalf("no model of %v", in)
		}
	}
}
