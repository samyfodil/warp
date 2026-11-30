package kernels

import (
	"encoding/binary"
	"fmt"

	"github.com/samyfodil/warp/internal/tier2"
	"github.com/samyfodil/warp/internal/value"
)

// sim is an encoder whose code runs in Go: it executes what the back end emits, so a kernel's
// allocation and edge moves can be checked against the tier2 kernel interpreter.
type sim struct {
	nregs []int
	tmp   []int
	more  []int // extra
	// regSlots are the slots kept in registers (amd64's XMM, arm64's FP); the rest are memory
	// words, whose address a store makes in the scratch register before it stores, as amd64's
	// toSlot does. Saving the extra registers takes two of them.
	regSlots int
	saved    bool
	prog     []simIns
	at       []int
}

type simKind int

const (
	sFromSlot simKind = iota
	sToSlot
	sArgc
	sArgPair
	sArgAt
	sLoad
	sStore
	sAlu
	sShift
	sNot
	sZext
	sConv
	sFop
	sFBranch
	sFMA
	sMov
	sConst
	sBranch
	sJump
	sAnswer
	sDecline
)

type simIns struct {
	k      simKind
	op     tier2.Op
	w      int
	dst, x int
	a, b   operand
	disp   int32
	c      uint64
	l      int
	pay    bool
	f      fregs
}

// memSlot is the first slot that is a memory word.
func (s *sim) memSlot() int {
	if s.saved {
		return s.regSlots - len(s.more)
	}
	return s.regSlots
}

func (s *sim) emit(i simIns) { s.prog = append(s.prog, i) }

func (s *sim) regs() []int            { return s.nregs }
func (s *sim) extra() []int           { return s.more }
func (s *sim) useExtra([]int)         { s.saved = true }
func (s *sim) prologue()              {}
func (s *sim) cheap(c uint64) bool    { return c < 1<<12 }
func (s *sim) temps() []int           { return s.tmp }
func (s *sim) slots() int             { return s.memSlot() + 64 }
func (s *sim) scratch() int           { return 31 }
func (s *sim) fromSlot(dst, slot int) { s.emit(simIns{k: sFromSlot, dst: dst, x: slot}) }
func (s *sim) toSlot(slot, src int)   { s.emit(simIns{k: sToSlot, dst: slot, x: src}) }
func (s *sim) label() int             { s.at = append(s.at, -1); return len(s.at) - 1 }
func (s *sim) bind(l int)             { s.at[l] = len(s.prog) }
func (s *sim) argc(dst int)           { s.emit(simIns{k: sArgc, dst: dst}) }
func (s *sim) argPair(dst int, pair int64, payload bool) {
	s.emit(simIns{k: sArgPair, dst: dst, c: uint64(pair), pay: payload})
}
func (s *sim) argAt(dst, i int, payload bool) {
	s.emit(simIns{k: sArgAt, dst: dst, x: i, pay: payload})
}
func (s *sim) load(width, dst int, base operand, disp int32) {
	s.emit(simIns{k: sLoad, w: width, dst: dst, a: base, disp: disp})
}
func (s *sim) store(width int, base operand, disp int32, x operand) {
	s.emit(simIns{k: sStore, w: width, a: base, b: x, disp: disp})
}
func (s *sim) alu(op tier2.Op, dst int, x, y operand) {
	s.emit(simIns{k: sAlu, op: op, dst: dst, a: x, b: y})
}
func (s *sim) shift(op tier2.Op, dst, x int, n uint8) {
	s.emit(simIns{k: sShift, op: op, dst: dst, x: x, c: uint64(n)})
}
func (s *sim) not(dst, x int)    { s.emit(simIns{k: sNot, dst: dst, x: x}) }
func (s *sim) zext32(dst, x int) { s.emit(simIns{k: sZext, dst: dst, x: x}) }
func (s *sim) useConv()          {}
func (s *sim) conv(op tier2.Op, dst, x, slot int, keep bool) {
	s.emit(simIns{k: sConv, op: op, dst: dst, x: x, l: slot, pay: keep})
}
func (s *sim) floatSlots() int { return s.memSlot() }
func (s *sim) fop(op tier2.Op, dst, x, y int, f fregs) {
	s.emit(simIns{k: sFop, op: op, dst: dst, a: operand{reg: x}, b: operand{reg: y}, f: f})
}
func (s *sim) fma(dst, x, y, z int, f fregs) {
	s.emit(simIns{k: sFMA, dst: dst, a: operand{reg: x}, b: operand{reg: y}, x: z, f: f})
}
func (s *sim) fbranch(op tier2.Op, x, y int, f fregs, l int) {
	s.emit(simIns{k: sFBranch, op: op, a: operand{reg: x}, b: operand{reg: y}, f: f, l: l})
}
func (s *sim) mov(dst, src int)           { s.emit(simIns{k: sMov, dst: dst, x: src}) }
func (s *sim) movConst(dst int, c uint64) { s.emit(simIns{k: sConst, dst: dst, c: c}) }
func (s *sim) branch(op tier2.Op, x, y operand, l int) {
	s.emit(simIns{k: sBranch, op: op, a: x, b: y, l: l})
}
func (s *sim) jump(l int)                   { s.emit(simIns{k: sJump, l: l}) }
func (s *sim) answer(kind, payload operand) { s.emit(simIns{k: sAnswer, a: kind, b: payload}) }
func (s *sim) decline()                     { s.emit(simIns{k: sDecline}) }
func (s *sim) code() ([]byte, error)        { return nil, nil }

// run executes the compiled kernel on m as the interpreter would.
func (s *sim) run(m *tier2.KernelMem) (ans value.Value, declined bool, err error) {
	var r [32]uint64
	var slot [80]uint64
	get := func(o operand) uint64 {
		if o.konst {
			return o.c
		}
		return r[o.reg]
	}
	addr := func(base uint64, disp int32, n int) (uint64, error) {
		a := base + uint64(int64(disp))
		if a+uint64(n) > uint64(len(m.Arena)) || a+uint64(n) < a {
			return 0, fmt.Errorf("access at %#x past the arena", a)
		}
		return a, nil
	}
	for pc, steps := 0, 0; pc < len(s.prog); steps++ {
		if steps > 1<<22 {
			return value.Value{}, false, fmt.Errorf("step limit")
		}
		i := s.prog[pc]
		pc++
		switch i.k {
		case sFromSlot:
			r[i.dst] = slot[i.x]
		case sToSlot:
			if i.dst >= s.memSlot() {
				r[s.scratch()] = 0xdead
			}
			slot[i.dst] = r[i.x]
		case sArgc:
			r[i.dst] = uint64(m.Argc)
		case sArgAt:
			p := m.Region[2+r[i.x]]
			r[s.scratch()] = 0xdead
			r[i.dst] = p.Kind
			if i.pay {
				r[i.dst] = p.Payload
			}
		case sArgPair:
			p := m.Region[i.c]
			r[i.dst] = p.Kind
			if i.pay {
				r[i.dst] = p.Payload
			}
		case sLoad:
			a, err := addr(get(i.a), i.disp, i.w)
			if err != nil {
				return value.Value{}, false, err
			}
			var buf [8]byte
			copy(buf[:], m.Arena[a:a+uint64(i.w)])
			r[i.dst] = binary.LittleEndian.Uint64(buf[:])
		case sStore:
			a, err := addr(get(i.a), i.disp, i.w)
			if err != nil {
				return value.Value{}, false, err
			}
			var buf [8]byte
			binary.LittleEndian.PutUint64(buf[:], get(i.b))
			copy(m.Arena[a:a+uint64(i.w)], buf[:i.w])
		case sAlu:
			r[i.dst] = fold(i.op, get(i.a), get(i.b))
		case sShift:
			r[i.dst] = fold(i.op, r[i.x], i.c)
		case sNot:
			r[i.dst] = ^r[i.x]
		case sZext:
			r[i.dst] = uint64(uint32(r[i.x]))
		case sConv:
			r[i.dst] = fold(i.op, r[i.x], 0)
			if !i.pay {
				slot[i.l] = 0xdead
			}
		case sFop, sFBranch:
			c := fold(i.op, get(i.a), get(i.b))
			r[s.scratch()] = 0xdead
			if !i.f.keepA {
				slot[i.f.a] = 0xdead
			}
			if !i.f.keepB && i.op != tier2.OpKFSqrt {
				slot[i.f.b] = 0xdead
			}
			if i.k == sFop {
				r[i.dst] = c
			} else if c != 0 {
				pc = s.at[i.l]
			}
		case sFMA:
			c := tier2.KFMA(get(i.a), get(i.b), r[i.x])
			r[s.scratch()] = 0xdead
			for _, k := range []struct {
				s    int
				keep bool
			}{{i.f.a, i.f.keepA}, {i.f.b, i.f.keepB}, {i.f.c, i.f.keepC}} {
				if !k.keep {
					slot[k.s] = 0xdead
				}
			}
			r[i.dst] = c
		case sMov:
			r[i.dst] = r[i.x]
		case sConst:
			r[i.dst] = i.c
		case sBranch:
			if fold(i.op, get(i.a), get(i.b)) != 0 {
				pc = s.at[i.l]
			}
		case sJump:
			pc = s.at[i.l]
		case sAnswer:
			return value.Value{Kind: get(i.a), Payload: get(i.b)}, false, nil
		case sDecline:
			return value.Value{}, true, nil
		}
	}
	return value.Value{}, false, fmt.Errorf("ran off the end")
}
