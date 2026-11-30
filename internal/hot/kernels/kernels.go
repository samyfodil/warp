// Package kernels is the hot tier's back end for builtin kernels (docs/76): it compiles a kernel
// Func (tier2 kernel ops, built by internal/kbuild) into machine code for amd64 or arm64. It runs at
// build time, for both architectures in one process, so it has no build tags and depends on nothing
// of the generating machine: the same Func gives the same bytes everywhere.
//
// Registers are allocated by one linear scan over the blocks in reverse postorder, each value's
// interval the hull of the points where it is live. Constants take no register: an instruction
// takes one as an immediate or the emitter makes it in a scratch register where it is used.
// Compares are fused into their block's branch. A kernel that needs more registers than the
// architecture lends spills: to floating-point registers, then to the header's spill words
// (mem.HdrKernelSpill).
package kernels

import (
	"fmt"
	"slices"

	"github.com/samyfodil/warp/internal/tier2"
)

// Arch is a target.
type Arch int

const (
	AMD64 Arch = iota
	ARM64
)

func (a Arch) String() string { return [...]string{"amd64", "arm64"}[a] }

// operand is a value as an instruction reads it: a register, or a constant.
type operand struct {
	reg   int
	konst bool
	c     uint64
}

// enc is one architecture's encoder.
type enc interface {
	regs() []int
	// extra are registers the kernel may use once it saves them: useExtra turns them on (their
	// slots are then no spill slots) and names those the kernel uses, which the entry (prologue)
	// keeps and every way out restores.
	extra() []int
	useExtra(used []int)
	prologue()
	// cheap reports whether constant c is as good as an immediate as in a register.
	cheap(c uint64) bool
	// temps are two of regs that carry spilled values when a kernel spills; slots is the number
	// of spill slots.
	temps() []int
	slots() int
	fromSlot(dst, slot int)
	toSlot(slot, src int)
	label() int
	bind(l int)
	argc(dst int)
	argPair(dst int, pair int64, payload bool)
	// argAt loads word payload of argument i, a register.
	argAt(dst, i int, payload bool)
	load(width, dst int, base operand, disp int32)
	store(width int, base operand, disp int32, x operand)
	alu(op tier2.Op, dst int, x, y operand)
	shift(op tier2.Op, dst, x int, n uint8)
	not(dst, x int)
	zext32(dst, x int)
	// conv converts x as OpKI2F or OpKF2I does, through the floating-point register of spill slot
	// slot, whose value it keeps when keep holds. regSlots is the number of slots that are registers.
	conv(op tier2.Op, dst, x, slot int, keep bool)
	floatSlots() int
	// fop makes float op op of x and y (x alone for OpKFSqrt) in dst, through the floating-point
	// registers of f.
	fop(op tier2.Op, dst, x, y int, f fregs)
	// fma makes x*y + z, rounded once, in dst, through the floating-point registers of f, each kept
	// in memory around it; z may be in the scratch register.
	fma(dst, x, y, z int, f fregs)
	// fbranch jumps to l when float compare op of x and y holds.
	fbranch(op tier2.Op, x, y int, f fregs, l int)
	mov(dst, src int)
	movConst(dst int, c uint64)
	scratch() int
	// branch jumps to l when x op y (a kernel compare) holds.
	branch(op tier2.Op, x, y operand, l int)
	jump(l int)
	answer(kind, payload operand)
	decline()
	code() ([]byte, error)
}

// Compile compiles kernel f for arch; its spill slots past the registers' are the header's words at
// mem.HdrKernelSpill.
func Compile(f *tier2.Func, arch Arch) ([]byte, error) {
	if f.Kernel == "" {
		return nil, fmt.Errorf("kernels: not a kernel Func")
	}
	var e enc
	switch arch {
	case AMD64:
		e = &amd64{zfEnd: -1}
	case ARM64:
		e = &arm64{s1base: -1}
	default:
		return nil, fmt.Errorf("kernels: no architecture %d", arch)
	}
	return compile(f, e, arch.String())
}

func compile(f *tier2.Func, e enc, arch string) ([]byte, error) {
	full := rpo(f)
	temps := e.temps()
	reg, err := allocate(f, full, e.regs(), temps, 0, e.cheap, false)
	if err != nil {
		reg, err = allocate(f, full, e.regs(), temps, 0, e.cheap, true)
	}
	if extra := e.extra(); err != nil && len(extra) > 0 {
		// More registers, saved at the entry and restored on the way out: those a value takes.
		e.useExtra(extra)
		reg, err = allocate(f, full, append(slices.Clone(e.regs()), extra...), temps, e.slots(), e.cheap, true)
		e.useExtra(slices.DeleteFunc(slices.Clone(extra), func(r int) bool { return !slices.Contains(reg, r) }))
	} else if err != nil {
		reg, err = allocate(f, full, e.regs(), temps, e.slots(), e.cheap, true)
	}
	if err != nil {
		return nil, fmt.Errorf("kernel %s (%s): %v", f.Kernel, arch, err)
	}
	e.prologue()
	g := &gen{e: e, reg: reg, labels: map[*tier2.Block]int{}, t1: temps[0], t2: temps[1], cheap: e.cheap}
	// An empty block that only jumps on is never entered: every jump to it goes where it goes.
	order := slices.DeleteFunc(slices.Clone(full), func(b *tier2.Block) bool { return b != f.Entry() && g.target(b) != b })
	g.spills = slices.ContainsFunc(reg, func(l int) bool { return l >= slotBase })
	// Conversions and float ops borrow register slots no value has, else slots they then keep.
	var free []int
	for s := range e.floatSlots() {
		if !slices.Contains(reg, slotBase+s) && len(free) < 3 {
			free = append(free, s)
		}
	}
	g.f = fregs{a: 0, b: 1, keepA: true, keepB: true}
	if len(free) > 0 {
		g.f.a, g.f.keepA = free[0], false
		if g.f.a == 1 {
			g.f.b = 0
		}
	}
	if len(free) > 1 {
		g.f.b, g.f.keepB = free[1], false
	}
	if len(free) > 2 {
		g.f.c = free[2]
	} else {
		g.f.keepC = true
		for g.f.c == g.f.a || g.f.c == g.f.b {
			g.f.c++
		}
	}
	for _, b := range order {
		g.labels[b] = e.label()
	}
	for i, b := range order {
		var next *tier2.Block
		if i+1 < len(order) {
			next = order[i+1]
		}
		if err := g.block(b, next); err != nil {
			return nil, fmt.Errorf("kernel %s (%s): %v", f.Kernel, arch, err)
		}
	}
	return e.code()
}

// low32 is the operand of and v that the other, the constant 0xffffffff, keeps the low half of.
func low32(v *tier2.Value) (*tier2.Value, bool) {
	for i, c := range v.Args {
		if c.Op == tier2.OpConst && uint64(c.Aux) == 1<<32-1 {
			return v.Args[1-i], true
		}
	}
	return nil, false
}

// rpo is f's blocks in reverse postorder, an if's true successor right after it where it can be.
func rpo(f *tier2.Func) []*tier2.Block {
	seen := map[*tier2.Block]bool{}
	var post []*tier2.Block
	var walk func(*tier2.Block)
	walk = func(b *tier2.Block) {
		seen[b] = true
		succs := slices.Clone(b.Succs)
		slices.Reverse(succs)
		// The successor visited last is placed right after b: a cold one (a decline) goes first.
		if len(succs) == 2 && declines(succs[1]) && !declines(succs[0]) {
			succs[0], succs[1] = succs[1], succs[0]
		}
		for _, s := range succs {
			if !seen[s] {
				walk(s)
			}
		}
		post = append(post, b)
	}
	walk(f.Entry())
	slices.Reverse(post)
	return post
}

// declines reports whether b only declines, maybe through empty blocks.
func declines(b *tier2.Block) bool {
	for range 8 {
		switch {
		case b.Kind == tier2.BlockDecline:
			return true
		case b.Kind == tier2.BlockPlain && len(b.Values) == 0:
			b = b.Succs[0]
		default:
			return false
		}
	}
	return false
}

// target is where a jump to b may go instead: past empty blocks that only jump on, with no phi
// moves to make.
func (g *gen) target(b *tier2.Block) *tier2.Block {
	for range 8 {
		if b.Kind != tier2.BlockPlain || len(b.Values) != 0 || !g.noMoves(b, b.Succs[0]) {
			return b
		}
		b = b.Succs[0]
	}
	return b
}

// noMoves reports whether the edge from b to s moves nothing: each phi of s that has a location
// reads a value already there.
func (g *gen) noMoves(b, s *tier2.Block) bool {
	pi := slices.Index(s.Preds, b)
	for _, v := range s.Values {
		if v.Op != tier2.OpPhi {
			break
		}
		if d := g.reg[v.ID]; d >= 0 && g.reg[v.Args[pi].ID] != d {
			return false
		}
	}
	return true
}

// needsReg reports whether v's result lives in a register: a constant does when the architecture
// cannot take it as an immediate (cheap), so that one made outside a loop is made once.
func needsReg(v *tier2.Value, cheap func(uint64) bool) bool {
	switch {
	case v.Op == tier2.OpConst:
		return !cheap(uint64(v.Aux))
	case v.Op == tier2.OpKPair, v.Op.IsKernelCompare(), v.Rep == tier2.RepNone:
		return false
	}
	return true
}

// seg is a live segment [a, b] in doubled positions.
type seg struct{ a, b int }

// A location at slotBase or above is spill slot loc-slotBase.
const slotBase = 32

// remade is whether v is made again at each use instead of kept in a location (allocate's remat):
// a constant, an immediate operand, and an argument's word, which the operand region keeps. A phi's
// argument is not: the edge's move reads its location.
func remade(v *tier2.Value, phiArg map[int32]bool) bool {
	switch v.Op {
	case tier2.OpConst, tier2.OpKArgKind, tier2.OpKArgPayload:
		return !phiArg[v.ID]
	}
	return false
}

// phiArgs is the values some phi of f reads.
func phiArgs(f *tier2.Func) map[int32]bool {
	args := map[int32]bool{}
	for _, b := range f.Blocks {
		for _, v := range b.Values {
			if v.Op == tier2.OpPhi {
				for _, a := range v.Args {
					args[a.ID] = true
				}
			}
		}
	}
	return args
}

// allocate gives every value that needs one a location (by value ID; -1 for none): a register of
// regs, or, when they do not suffice, a spill slot of nslots, temps then leaving regs to carry
// spilled values through the instructions that use them. With remat, the values remade at their
// uses take none.
func allocate(f *tier2.Func, order []*tier2.Block, regs, temps []int, nslots int, cheap func(uint64) bool, remat bool) ([]int, error) {
	var phiArg map[int32]bool
	if remat {
		// temps carry the remade values to their uses, as they carry spilled ones.
		phiArg = phiArgs(f)
		regs = slices.DeleteFunc(slices.Clone(regs), func(r int) bool { return slices.Contains(temps, r) })
	}
	need := func(v *tier2.Value, cheap func(uint64) bool) bool {
		return !(remat && remade(v, phiArg)) && needsReg(v, cheap)
	}
	n := f.NumValues()
	start := map[*tier2.Block]int{}
	end := map[*tier2.Block]int{}
	pos := make([]int, n)
	p := 0
	for _, b := range order {
		start[b] = p
		p++
		for _, v := range b.Values {
			if v.Op == tier2.OpPhi {
				pos[v.ID] = start[b]
				continue
			}
			pos[v.ID] = p
			p++
		}
		end[b] = p
		p++
	}
	// Liveness: live-in and live-out sets of value IDs, phis' arguments live out of their
	// predecessors.
	liveIn := map[*tier2.Block]map[int32]bool{}
	liveOut := map[*tier2.Block]map[int32]bool{}
	for _, b := range order {
		liveIn[b], liveOut[b] = map[int32]bool{}, map[int32]bool{}
	}
	for changed := true; changed; {
		changed = false
		for i := len(order) - 1; i >= 0; i-- {
			b := order[i]
			out := liveOut[b]
			for _, s := range b.Succs {
				pi := slices.Index(s.Preds, b)
				for id := range liveIn[s] {
					if !out[id] {
						out[id], changed = true, true
					}
				}
				for _, v := range s.Values {
					if v.Op == tier2.OpPhi {
						if a := v.Args[pi]; need(a, cheap) && !out[a.ID] {
							out[a.ID], changed = true, true
						}
					}
				}
			}
			in := map[int32]bool{}
			for id := range out {
				in[id] = true
			}
			for j := len(b.Values) - 1; j >= 0; j-- {
				v := b.Values[j]
				delete(in, v.ID)
				if v.Op == tier2.OpPhi {
					continue
				}
				for _, a := range v.Args {
					if need(a, cheap) {
						in[a.ID] = true
					}
				}
			}
			if len(in) != len(liveIn[b]) {
				changed = true
			}
			liveIn[b] = in
		}
	}
	// Each value's live segments, in doubled positions: an instruction at p reads its operands at
	// 2p and writes its result at 2p+1, so a value may take the register of one whose last use is
	// the instruction defining it. A block's edge moves read at 2*end and write at 2*end+1.
	segs := make([][]seg, n)
	for _, b := range order {
		first := map[int32]int{} // where a value's segment in b starts
		last := map[int32]int{}  // where it ends
		for id := range liveIn[b] {
			first[id] = 2 * start[b]
			last[id] = 2 * start[b]
		}
		for _, v := range b.Values {
			if v.Op == tier2.OpPhi {
				if need(v, cheap) {
					first[v.ID] = 2 * start[b]
					last[v.ID] = 2 * start[b]
				}
				continue
			}
			for _, a := range v.Args {
				if need(a, cheap) {
					last[a.ID] = 2 * pos[v.ID]
				}
			}
			if need(v, cheap) {
				first[v.ID] = 2*pos[v.ID] + 1
				last[v.ID] = 2*pos[v.ID] + 1
			}
		}
		for id := range liveOut[b] {
			last[id] = 2 * end[b]
		}
		for id, f := range first {
			segs[id] = append(segs[id], seg{f, last[id]})
		}
		if len(b.Succs) == 1 {
			for _, v := range b.Succs[0].Values {
				if v.Op == tier2.OpPhi && need(v, cheap) {
					segs[v.ID] = append(segs[v.ID], seg{2*end[b] + 1, 2*end[b] + 1})
				}
			}
		}
	}
	lo := make([]int, n)
	var vals []*tier2.Value
	for _, b := range order {
		for _, v := range b.Values {
			if need(v, cheap) && len(segs[v.ID]) > 0 {
				lo[v.ID] = segs[v.ID][0].a
				for _, g := range segs[v.ID] {
					lo[v.ID] = min(lo[v.ID], g.a)
				}
				vals = append(vals, v)
			}
		}
	}
	slices.SortStableFunc(vals, func(a, b *tier2.Value) int { return lo[a.ID] - lo[b.ID] })
	conflict := func(x, y int32) bool {
		for _, g := range segs[x] {
			for _, h := range segs[y] {
				if g.a <= h.b && h.a <= g.b {
					return true
				}
			}
		}
		return false
	}
	// A phi and its arguments would share a register: the edge's move is then none.
	hints := map[int32][]int32{}
	for _, b := range order {
		for _, v := range b.Values {
			if v.Op != tier2.OpPhi {
				continue
			}
			for _, a := range v.Args {
				if need(a, cheap) {
					hints[v.ID] = append(hints[v.ID], a.ID)
					hints[a.ID] = append(hints[a.ID], v.ID)
				}
			}
		}
	}
	assign := func(regs []int, nslots int, vals []*tier2.Value) []int {
		loc := make([]int, n)
		for i := range loc {
			loc[i] = -1
		}
		holders := map[int][]int32{}
		free := func(l int, v *tier2.Value) bool {
			for _, o := range holders[l] {
				if conflict(o, v.ID) {
					return false
				}
			}
			return true
		}
		for _, v := range vals {
			got := -1
			for _, h := range hints[v.ID] {
				if l := loc[h]; l >= 0 && slices.Contains(regs, l) && free(l, v) {
					got = l
					break
				}
			}
			for _, r := range regs {
				if got >= 0 {
					break
				}
				if free(r, v) {
					got = r
					break
				}
			}
			for i := 0; got < 0 && i < nslots; i++ {
				if free(slotBase+i, v) {
					got = slotBase + i
				}
			}
			if got < 0 {
				return nil
			}
			holders[got] = append(holders[got], v.ID)
			loc[v.ID] = got
		}
		return loc
	}
	if loc := assign(regs, 0, vals); loc != nil || nslots == 0 {
		if loc == nil {
			return nil, fmt.Errorf("out of registers")
		}
		return loc, nil
	}
	// Spilling: the values used most, a use in a loop counting for more, take the registers first.
	depth := make(map[*tier2.Block]int, len(order))
	index := make(map[*tier2.Block]int, len(order))
	for i, b := range order {
		index[b] = i
	}
	for i, b := range order {
		for _, s := range b.Succs {
			if h := index[s]; h <= i {
				for _, x := range order[h : i+1] {
					depth[x]++
				}
			}
		}
	}
	weight := make([]int, n)
	for _, b := range order {
		w := 1
		for range min(depth[b], 4) {
			w *= 8
		}
		for _, v := range b.Values {
			for _, a := range v.Args {
				weight[a.ID] += w
			}
		}
		if c := b.Control; c != nil {
			for _, a := range c.Args {
				weight[a.ID] += w
			}
		}
	}
	byWeight := slices.Clone(vals)
	slices.SortStableFunc(byWeight, func(a, b *tier2.Value) int { return weight[b.ID] - weight[a.ID] })
	spillRegs := slices.DeleteFunc(slices.Clone(regs), func(r int) bool { return slices.Contains(temps, r) })
	if loc := assign(spillRegs, nslots, byWeight); loc != nil {
		return loc, nil
	}
	return nil, fmt.Errorf("out of registers and spill slots (%d)", nslots)
}

// readsAt reports whether v reads o, so that o's interval may end where v's begins.
func readsAt(v, o *tier2.Value) bool {
	return slices.Contains(v.Args, o)
}

// gen emits a kernel's blocks.
type gen struct {
	e      enc
	reg    []int // each value's location
	labels map[*tier2.Block]int
	t1, t2 int
	cheap  func(uint64) bool
	spills bool // some value is in a slot
	f      fregs
}

// fregs are the floating-point register slots conversions and float ops use (a, b for a second
// operand and c for a third), each kept around the use when no free one was left.
type fregs struct {
	a, b, c             int
	keepA, keepB, keepC bool
}

// use is v read by an instruction: a constant, its register, temp loaded from its slot, or temp
// loaded with the argument word it is (remade).
func (g *gen) use(v *tier2.Value, temp int) operand {
	l := g.reg[v.ID]
	switch {
	case v.Op == tier2.OpConst && l < 0:
		return operand{konst: true, c: uint64(v.Aux)}
	case (v.Op == tier2.OpKArgKind || v.Op == tier2.OpKArgPayload) && l < 0:
		g.e.argPair(temp, v.Aux, v.Op == tier2.OpKArgPayload)
		return operand{reg: temp}
	}
	if l >= slotBase {
		g.e.fromSlot(temp, l-slotBase)
		return operand{reg: temp}
	}
	return operand{reg: l}
}

// def is the register an instruction writes v to, and what puts it in place after: a spilled value
// is written to t1, then to its slot.
func (g *gen) def(v *tier2.Value) (int, func(), error) {
	l := g.reg[v.ID]
	switch {
	case l < 0:
		return 0, nil, fmt.Errorf("v%d %s has no location", v.ID, v.Op)
	case l >= slotBase:
		return g.t1, func() { g.e.toSlot(l-slotBase, g.t1) }, nil
	}
	return l, func() {}, nil
}

// move is a move between locations (a register, or a slot), or of a constant into one.
func (g *gen) move(dst int, src operand) {
	switch {
	case src.konst && dst < slotBase:
		g.e.movConst(dst, src.c)
	case src.konst:
		g.e.movConst(g.t1, src.c)
		g.e.toSlot(dst-slotBase, g.t1)
	case src.reg == dst:
	case src.reg < slotBase && dst < slotBase:
		g.e.mov(dst, src.reg)
	case src.reg < slotBase:
		g.e.toSlot(dst-slotBase, src.reg)
	case dst < slotBase:
		g.e.fromSlot(dst, src.reg-slotBase)
	default:
		g.e.fromSlot(g.t1, src.reg-slotBase)
		g.e.toSlot(dst-slotBase, g.t1)
	}
}

func (g *gen) block(b *tier2.Block, next *tier2.Block) error {
	e := g.e
	e.bind(g.labels[b])
	for _, v := range b.Values {
		store := v.Op == tier2.OpKStore8 || v.Op == tier2.OpKStore32 || v.Op == tier2.OpKStore64
		if !store && (!needsReg(v, g.cheap) || g.reg[v.ID] < 0 || v.Op == tier2.OpPhi) {
			continue
		}
		if store {
			w := map[tier2.Op]int{tier2.OpKStore8: 1, tier2.OpKStore32: 4, tier2.OpKStore64: 8}[v.Op]
			e.store(w, g.use(v.Args[0], g.t1), int32(v.Aux), g.use(v.Args[1], g.t2))
			continue
		}
		if v.Op == tier2.OpCopy {
			g.move(g.reg[v.ID], g.use(v.Args[0], g.t1))
			continue
		}
		d, put, err := g.def(v)
		if err != nil {
			return err
		}
		switch v.Op {
		case tier2.OpConst:
			e.movConst(d, uint64(v.Aux))
		case tier2.OpKZext32:
			x := g.use(v.Args[0], g.t1)
			if x.konst {
				e.movConst(d, uint64(uint32(x.c)))
			} else {
				e.zext32(d, x.reg)
			}
		case tier2.OpKArgc:
			e.argc(d)
		case tier2.OpKArgKind, tier2.OpKArgPayload:
			e.argPair(d, v.Aux, v.Op == tier2.OpKArgPayload)
		case tier2.OpKArgAt:
			if i := g.use(v.Args[0], g.t1); i.konst {
				e.argPair(d, 2+int64(i.c), v.Aux != 0)
			} else {
				e.argAt(d, i.reg, v.Aux != 0)
			}
		case tier2.OpKLoad8, tier2.OpKLoad16, tier2.OpKLoad32, tier2.OpKLoad64:
			w := map[tier2.Op]int{tier2.OpKLoad8: 1, tier2.OpKLoad16: 2, tier2.OpKLoad32: 4, tier2.OpKLoad64: 8}[v.Op]
			e.load(w, d, g.use(v.Args[0], g.t1), int32(v.Aux))
		case tier2.OpKAdd, tier2.OpKSub, tier2.OpKMul, tier2.OpKMul32, tier2.OpKAnd, tier2.OpKOr, tier2.OpKXor, tier2.OpKDivU, tier2.OpKRemU:
			if v.Op == tier2.OpKAnd {
				if a, ok := low32(v); ok {
					if x := g.use(a, g.t1); x.konst {
						e.movConst(d, uint64(uint32(x.c)))
					} else {
						e.zext32(d, x.reg)
					}
					break
				}
			}
			x, y := g.use(v.Args[0], g.t1), g.use(v.Args[1], g.t2)
			if x.konst && y.konst {
				e.movConst(d, fold(v.Op, x.c, y.c))
			} else {
				e.alu(v.Op, d, x, y)
			}
		case tier2.OpKI2F, tier2.OpKF2I:
			x := g.use(v.Args[0], g.t1)
			if x.konst {
				e.movConst(d, fold(v.Op, x.c, 0))
			} else {
				e.conv(v.Op, d, x.reg, g.f.a, g.f.keepA)
			}
		case tier2.OpKFAdd, tier2.OpKFSub, tier2.OpKFMul, tier2.OpKFDiv, tier2.OpKFSqrt:
			x, y := g.use(v.Args[0], g.t1), operand{}
			if v.Op != tier2.OpKFSqrt {
				y = g.use(v.Args[1], g.t2)
			}
			if x.konst || y.konst {
				return fmt.Errorf("v%d: %s of a constant", v.ID, v.Op)
			}
			e.fop(v.Op, d, x.reg, y.reg, g.f)
		case tier2.OpKFMA:
			x, y, z := g.use(v.Args[0], g.t1), g.use(v.Args[1], g.t2), g.use(v.Args[2], e.scratch())
			if x.konst || y.konst || z.konst {
				return fmt.Errorf("v%d: %s of a constant", v.ID, v.Op)
			}
			e.fma(d, x.reg, y.reg, z.reg, g.f)
		case tier2.OpKShl, tier2.OpKShrU, tier2.OpKSar, tier2.OpKNot:
			x := g.use(v.Args[0], g.t1)
			switch {
			case x.konst:
				e.movConst(d, fold(v.Op, x.c, uint64(v.Aux)))
			case v.Op == tier2.OpKNot:
				e.not(d, x.reg)
			default:
				e.shift(v.Op, d, x.reg, uint8(v.Aux))
			}
		default:
			return fmt.Errorf("v%d: %s is not a kernel op", v.ID, v.Op)
		}
		put()
	}
	switch b.Kind {
	case tier2.BlockPlain:
		s := b.Succs[0]
		g.phiMoves(b, s)
		if s = g.target(s); s != next {
			e.jump(g.labels[s])
		}
	case tier2.BlockIf:
		c := b.Control
		t, f := g.target(b.Succs[0]), g.target(b.Succs[1])
		if a0, a1 := c.Args[0], c.Args[1]; a0.Op == tier2.OpConst && a1.Op == tier2.OpConst {
			to := f
			if fold(c.Op, uint64(a0.Aux), uint64(a1.Aux)) != 0 {
				to = t
			}
			if to != next {
				e.jump(g.labels[to])
			}
			break
		}
		x, y := g.use(c.Args[0], g.t1), g.use(c.Args[1], g.t2)
		if c.Op.IsFloatCompare() {
			if x.konst || y.konst {
				return fmt.Errorf("b%d: %s of a constant", b.ID, c.Op)
			}
			switch {
			case t == next:
				e.fbranch(invert(c.Op), x.reg, y.reg, g.f, g.labels[f])
			case f == next:
				e.fbranch(c.Op, x.reg, y.reg, g.f, g.labels[t])
			default:
				e.fbranch(c.Op, x.reg, y.reg, g.f, g.labels[t])
				e.jump(g.labels[f])
			}
			break
		}
		switch {
		case t == next:
			e.branch(invert(c.Op), x, y, g.labels[f])
		case f == next:
			e.branch(c.Op, x, y, g.labels[t])
		default:
			e.branch(c.Op, x, y, g.labels[t])
			e.jump(g.labels[f])
		}
	case tier2.BlockReturn:
		p := b.Control
		e.answer(g.use(p.Args[0], g.t1), g.use(p.Args[1], g.t2))
	case tier2.BlockDecline:
		e.decline()
	default:
		return fmt.Errorf("b%d ends as %s", b.ID, b.Kind)
	}
	return nil
}

// phiMoves makes the parallel move of edge b -> s into s's phis.
func (g *gen) phiMoves(b, s *tier2.Block) {
	pi := slices.Index(s.Preds, b)
	type pmove struct {
		dst int
		src operand
	}
	var moves []pmove
	for _, v := range s.Values {
		if v.Op != tier2.OpPhi {
			break
		}
		d := g.reg[v.ID]
		if d < 0 {
			continue
		}
		a := v.Args[pi]
		src := operand{konst: a.Op == tier2.OpConst && g.reg[a.ID] < 0, c: uint64(a.Aux)}
		if !src.konst {
			src.reg = g.reg[a.ID]
			if src.reg == d {
				continue
			}
		}
		moves = append(moves, pmove{d, src})
	}
	isSrc := func(l int, skip int) bool {
		for i, m := range moves {
			if i != skip && !m.src.konst && m.src.reg == l {
				return true
			}
		}
		return false
	}
	for len(moves) > 0 {
		done := false
		for i, m := range moves {
			if isSrc(m.dst, i) {
				continue
			}
			g.move(m.dst, m.src)
			moves = slices.Delete(moves, i, i+1)
			done = true
			break
		}
		if done {
			continue
		}
		// A cycle: keep the first move's destination in the scratch register, or, when the kernel
		// spills, in t2: a store to a memory word makes its address in the scratch register (amd64),
		// and an allocation that spills keeps no value in the temps, of which move uses only t1.
		d := moves[0].dst
		sc := g.e.scratch()
		if g.spills {
			sc = g.t2
		}
		g.move(sc, operand{reg: d})
		for i := range moves {
			if !moves[i].src.konst && moves[i].src.reg == d {
				moves[i].src.reg = sc
			}
		}
	}
}

func invert(op tier2.Op) tier2.Op {
	return map[tier2.Op]tier2.Op{
		tier2.OpKEq: tier2.OpKNe, tier2.OpKNe: tier2.OpKEq, tier2.OpKLtU: tier2.OpKGeU, tier2.OpKGeU: tier2.OpKLtU,
		tier2.OpKLeU: tier2.OpKGtU, tier2.OpKGtU: tier2.OpKLeU, tier2.OpKLt: tier2.OpKGe, tier2.OpKGe: tier2.OpKLt,
		tier2.OpKLe: tier2.OpKGt, tier2.OpKGt: tier2.OpKLe,
		tier2.OpKFEq: tier2.OpKFNe, tier2.OpKFNe: tier2.OpKFEq, tier2.OpKFLt: tier2.OpKFNlt, tier2.OpKFNlt: tier2.OpKFLt,
		tier2.OpKFLe: tier2.OpKFNle, tier2.OpKFNle: tier2.OpKFLe,
	}[op]
}

// swapped is compare op with its operands exchanged.
func swapped(op tier2.Op) tier2.Op {
	return map[tier2.Op]tier2.Op{
		tier2.OpKEq: tier2.OpKEq, tier2.OpKNe: tier2.OpKNe, tier2.OpKLtU: tier2.OpKGtU, tier2.OpKGtU: tier2.OpKLtU,
		tier2.OpKLeU: tier2.OpKGeU, tier2.OpKGeU: tier2.OpKLeU, tier2.OpKLt: tier2.OpKGt, tier2.OpKGt: tier2.OpKLt,
		tier2.OpKLe: tier2.OpKGe, tier2.OpKGe: tier2.OpKLe,
	}[op]
}

func commutes(op tier2.Op) bool {
	switch op {
	case tier2.OpKAdd, tier2.OpKMul, tier2.OpKMul32, tier2.OpKAnd, tier2.OpKOr, tier2.OpKXor:
		return true
	}
	return false
}

// fold is op of constants, as tier2.RunKernel computes it.
func fold(op tier2.Op, x, y uint64) uint64 {
	b := func(c bool) uint64 {
		if c {
			return 1
		}
		return 0
	}
	switch op {
	case tier2.OpKAdd:
		return x + y
	case tier2.OpKSub:
		return x - y
	case tier2.OpKMul:
		return x * y
	case tier2.OpKMul32:
		return uint64(uint32(x) * uint32(y))
	case tier2.OpKDivU:
		return x / y
	case tier2.OpKRemU:
		return x % y
	case tier2.OpKAnd:
		return x & y
	case tier2.OpKOr:
		return x | y
	case tier2.OpKXor:
		return x ^ y
	case tier2.OpKShl:
		return x << (y & 63)
	case tier2.OpKShrU:
		return x >> (y & 63)
	case tier2.OpKSar:
		return uint64(int64(x) >> (y & 63))
	case tier2.OpKNot:
		return ^x
	case tier2.OpKFAdd, tier2.OpKFSub, tier2.OpKFMul, tier2.OpKFDiv, tier2.OpKFSqrt, tier2.OpKFEq, tier2.OpKFNe,
		tier2.OpKFLt, tier2.OpKFNlt, tier2.OpKFLe, tier2.OpKFNle:
		return tier2.KFloat(op, x, y)
	case tier2.OpKI2F:
		return tier2.KI2F(x)
	case tier2.OpKF2I:
		return tier2.KF2I(x)
	case tier2.OpKEq:
		return b(x == y)
	case tier2.OpKNe:
		return b(x != y)
	case tier2.OpKLtU:
		return b(x < y)
	case tier2.OpKLeU:
		return b(x <= y)
	case tier2.OpKGtU:
		return b(x > y)
	case tier2.OpKGeU:
		return b(x >= y)
	case tier2.OpKLt:
		return b(int64(x) < int64(y))
	case tier2.OpKLe:
		return b(int64(x) <= int64(y))
	case tier2.OpKGt:
		return b(int64(x) > int64(y))
	case tier2.OpKGe:
		return b(int64(x) >= int64(y))
	}
	panic("kernels: fold of " + op.String())
}
