package bytecode

import (
	"fmt"
	"sync"
)

// regKind is the kind of cell a register must hold where an op uses its payload as a reference to
// that cell without testing it.
type regKind uint8

const (
	kindAny regKind = iota
	kindBox
	kindPyList
	kindPySet
	kindPyDict
)

var kindNames = [...]string{"any value", "a box", "a list", "a set", "a dict"}

// kindOperand is a register field of an op together with the cell kind the op needs there (a use)
// or leaves there (a def).
type kindOperand struct {
	field uint8
	kind  regKind
}

var kindUses, kindDefs [OpMask + 1]kindOperand

// oneWrite is, per language and op, the field of the op's only register write when that write is
// the one register the field names; noWrite when the op writes none, manyWrites otherwise.
var oneWrite [LangPy + 1][OpMask + 1]int8

const (
	noWrite    = -1
	manyWrites = -2
)

// kindNote marks the ops note must see: those that need a fact or end a block.
var kindNote [LangPy + 1][OpMask + 1]bool

func init() {
	for op, u := range map[Op]kindOperand{
		OpGetBox:       {fieldB, kindBox},
		OpSetBox:       {fieldA, kindBox},
		OpPyListAppend: {fieldA, kindPyList},
		OpPyListExtend: {fieldA, kindPyList},
		OpPySetAdd:     {fieldA, kindPySet},
		OpPySetUpdate:  {fieldA, kindPySet},
		OpPyDictUpdate: {fieldA, kindPyDict},
		OpPyDictMerge:  {fieldA, kindPyDict},
	} {
		kindUses[op] = u
	}
	for op, d := range map[Op]kindOperand{
		OpBoxLocal:        {fieldA, kindBox},
		OpLoadUpvalBox:    {fieldA, kindBox},
		OpClosureUpvalBox: {fieldA, kindBox},
		OpPyBuildList:     {fieldA, kindPyList},
		OpPyBuildSet:      {fieldA, kindPySet},
		OpPyBuildDict:     {fieldA, kindPyDict},
	} {
		kindDefs[op] = d
	}
	for lang := range langSpecs {
		for op, s := range langSpecs[lang] {
			w := int8(noWrite)
			if s != nil {
				for _, sp := range s.regs {
					if !sp.write {
						continue
					}
					if w == noWrite && sp.off == 0 && sp.n0 == 1 && sp.nA == 0 && sp.nB == 0 && sp.nC == 0 {
						w = int8(sp.field)
					} else {
						w = manyWrites
					}
				}
			}
			oneWrite[lang][op] = w
			if d := kindDefs[op]; s != nil && d.kind != kindAny && w != int8(d.field) {
				panic(fmt.Sprintf("bytecode: %v defines a cell in a field it does not write alone", Op(op)))
			}
			o := Op(op)
			kindNote[lang][op] = s != nil && (s.kinds[fieldA] == OperandTarget || o.EndsBlock() || o == OpPopHandler ||
				o == OpMov || o == OpMakeClosure || o == OpPyMakeFunc || kindUses[op].kind != kindAny)
		}
	}
}

// handlerFrame is one entry of the try-handler stack the dataflow tracks: the handler instruction
// pushed at, its target and the registers the throw binds.
type handlerFrame struct {
	push, target int
	bind, nbind  int
	next         *handlerFrame
}

// unknownHandlers is the handler stack of an instruction reached with two different stacks: a throw
// there may land on any handler of the function.
var unknownHandlers = &handlerFrame{push: -1}

func sameHandlers(x, y *handlerFrame) bool {
	for x != y {
		if x == nil || y == nil || x == unknownHandlers || y == unknownHandlers ||
			x.push != y.push {
			return false
		}
		x, y = x.next, y.next
	}
	return true
}

// kindScratch is the dataflow's working memory, reused across functions and artifacts.
type kindScratch struct {
	fact     []int32 // per register and kind: the fact's bit plus one, 0 for an untracked pair
	tracked  []int32 // registers with a fact, to clear fact after the function
	trk      []bool  // per register: some fact names it
	leader   []bool
	handlers []int32
	nfacts   int
	nregs    int
	moves    bool

	blockOf []int32
	starts  []int32
	gen     []uint64
	kill    []uint64
	killAll []uint64
	replay  []bool
	uses    []kindUse
	useBits []uint64 // per use: the kill then the gen of its block's prefix before it
	state   []uint64
	stacks  []*handlerFrame
	pushed  []*handlerFrame
	seen    []bool
	queued  []bool
	work    []int32
	in, out []uint64
	thrown  []uint64
	slab    []handlerFrame
}

// kindUse is one register an instruction needs to hold a cell of kind.
type kindUse struct {
	i, block, reg int32
	kind          regKind
}

type kindInstr struct {
	op      Op
	a, b, c uint16
	fn      int // the function an op names
}

const numRegKinds = len(kindNames)

var kindPool = sync.Pool{New: func() any { return new(kindScratch) }}

func grow[T any](s []T, n int) []T {
	if cap(s) < n {
		return make([]T, n, n+n/2)
	}
	s = s[:n]
	clear(s)
	return s
}

// frame hands out a handler frame from the scratch's slab; a full slab is left to the frames that
// point into it and a new one started.
func (ks *kindScratch) frame() *handlerFrame {
	if len(ks.slab) == cap(ks.slab) {
		ks.slab = make([]handlerFrame, 0, 256)
	}
	ks.slab = ks.slab[:len(ks.slab)+1]
	return &ks.slab[len(ks.slab)-1]
}

// start readies the scratch for a function of n instructions and nregs registers.
func (ks *kindScratch) start(n, nregs int) {
	ks.reset()
	ks.slab = ks.slab[:0]
	ks.handlers = ks.handlers[:0]
	ks.nfacts, ks.moves, ks.nregs = 0, false, nregs
	ks.leader = grow(ks.leader, n+1)
	ks.leader[0], ks.leader[n] = true, true
}

// note records instruction i for the dataflow: the facts it needs, and where a block starts after it.
func (ks *kindScratch) note(art *Artifact, s *opSpec, i int, op Op, f [3]int, target int) {
	if u := kindUses[op]; u.kind != kindAny {
		ks.need(f[u.field], u.kind)
	}
	switch {
	case s.kinds[fieldA] == OperandTarget:
		ks.leader[target/InstrSize] = true
		ks.leader[i+1] = true
		if op == OpPushHandler {
			ks.handlers = append(ks.handlers, int32(i))
		}
	case op == OpJump || op == OpReturn || op == OpThrow || op == OpPopHandler:
		ks.leader[i+1] = true
	case op == OpMov:
		ks.moves = true
	case op == OpPyMakeFunc || op == OpMakeClosure && f[fieldC] == 0:
		for _, uv := range art.Funcs[f[fieldB]].Upvalues {
			if uv.FromParentLocal && (op == OpPyMakeFunc || !uv.ByValue) {
				ks.need(int(uv.Index), kindBox)
			}
		}
	}
}

func (ks *kindScratch) at(code []byte, entry, i int) kindInstr {
	op, a, b, c := DecodeAt(code, entry+i*InstrSize)
	fn := int(b)
	if op.WideFunc() {
		fn = FuncAt(code, entry+i*InstrSize)
	}
	return kindInstr{op, a, b, c, fn}
}

func (ks *kindScratch) need(r int, k regKind) {
	if len(ks.fact) < ks.nregs*numRegKinds {
		ks.fact = make([]int32, ks.nregs*numRegKinds)
		ks.trk = make([]bool, ks.nregs)
	}
	i := r*numRegKinds + int(k)
	if ks.fact[i] == 0 {
		ks.nfacts++
		ks.fact[i] = int32(ks.nfacts)
		ks.tracked = append(ks.tracked, int32(r))
		ks.trk[r] = true
	}
}

func (ks *kindScratch) reset() {
	for _, r := range ks.tracked {
		clear(ks.fact[int(r)*numRegKinds : int(r+1)*numRegKinds])
		ks.trk[r] = false
	}
	ks.tracked = ks.tracked[:0]
}

// mark sets in s every fact of registers [lo, lo+cnt).
func (ks *kindScratch) mark(s []uint64, lo, cnt int) {
	for r := lo; r < lo+cnt; r++ {
		if !ks.trk[r] {
			continue
		}
		for _, f := range ks.fact[r*numRegKinds+1 : (r+1)*numRegKinds] {
			if f != 0 {
				s[(f-1)/64] |= 1 << ((f - 1) % 64)
			}
		}
	}
}

func (ks *kindScratch) set(s []uint64, r int, k regKind) {
	if f := ks.fact[r*numRegKinds+int(k)]; f != 0 {
		s[(f-1)/64] |= 1 << ((f - 1) % 64)
	}
}

func (ks *kindScratch) has(s []uint64, r int, k regKind) bool {
	f := ks.fact[r*numRegKinds+int(k)]
	return f != 0 && s[(f-1)/64]&(1<<((f-1)%64)) != 0
}

// effect is what instruction ins does to the facts regardless of the state: w the facts of every
// register it writes, g those it leaves set. A move and an import alias also depend on the state.
func (ks *kindScratch) effect(lang Lang, ins kindInstr, w, g []uint64) bool {
	f := [3]int{int(ins.a), int(ins.b), int(ins.c)}
	if ins.op == OpGetIterator && ins.c&2 != 0 {
		ks.mark(w, f[0], 2)
		return true
	}
	switch one := oneWrite[lang][ins.op]; one {
	case noWrite:
		return false
	case manyWrites:
		for _, sp := range langSpecs[lang][ins.op].regs {
			if sp.write {
				ks.mark(w, f[sp.field]+sp.off, sp.n0+sp.nA*f[0]+sp.nB*f[1]+sp.nC*f[2])
			}
		}
		if ins.op == OpBoxLocals {
			for r := f[0]; r < f[0]+f[1]; r++ {
				ks.set(g, r, kindBox)
			}
		}
	default:
		if !ks.trk[f[one]] {
			return false
		}
		ks.mark(w, f[one], 1)
		if d := kindDefs[ins.op]; d.kind != kindAny {
			ks.set(g, f[d.field], d.kind)
		}
	}
	return true
}

// step applies ins to the state s in place.
func (ks *kindScratch) step(lang Lang, ins kindInstr, s, w, g []uint64) {
	for k := range w {
		w[k], g[k] = 0, 0
	}
	keep := false
	switch ins.op {
	case OpMov:
		for k := kindBox; int(k) < numRegKinds; k++ {
			if ks.has(s, int(ins.b), k) {
				ks.set(g, int(ins.a), k)
			}
		}
	case OpAliasImport:
		// It rebinds a boxed import local to the exporter's box, or leaves the register as it was.
		keep = ks.has(s, int(ins.a), kindBox)
	}
	ks.effect(lang, ins, w, g)
	if keep {
		ks.set(g, int(ins.a), kindBox)
	}
	for k := range s {
		s[k] = s[k]&^w[k] | g[k]
	}
}

// kindFlow proves, by a forward must-dataflow over the function's instructions, that every register an
// op dereferences as a cell holds a cell of that kind on every path to it. A fact is a (register, kind)
// pair some op needs: a def of that kind sets it, any other write clears it, a move copies it, and a
// join keeps only the facts all predecessors agree on. The flow runs over basic blocks; the edges are
// the fallthrough, the branches and, from every block a try handler covers, the edge to that handler,
// which carries the facts the block does not write. Unreachable instructions are not checked.
func (v *verifier) kindFlow() error {
	art, fn, ks := v.art, v.fn, v.kinds
	if ks.nfacts == 0 {
		return nil
	}
	code := art.Code
	entry, n := int(fn.Entry), int(fn.Length/InstrSize)
	table := &langSpecs[art.Lang]
	for grew := ks.moves; grew; {
		grew = false
		for i := 0; i < n; i++ {
			in := ks.at(code, entry, i)
			if in.op != OpMov {
				continue
			}
			for k := kindBox; int(k) < numRegKinds; k++ {
				if ks.fact[int(in.a)*numRegKinds+int(k)] != 0 && ks.fact[int(in.b)*numRegKinds+int(k)] == 0 {
					ks.need(int(in.b), k)
					grew = true
				}
			}
		}
	}
	nw := (ks.nfacts + 63) / 64

	ks.blockOf = grow(ks.blockOf, n)
	ks.starts = ks.starts[:0]
	for i := 0; i < n; i++ {
		if ks.leader[i] {
			ks.starts = append(ks.starts, int32(i))
		}
		ks.blockOf[i] = int32(len(ks.starts) - 1)
	}
	nb := len(ks.starts)
	ks.starts = append(ks.starts, int32(n))
	starts, blockOf := ks.starts, ks.blockOf

	// gen and kill summarize a block: out = in &^ kill | gen. A block with a tracked move or import
	// alias is replayed instead. killAll is every fact the block writes.
	ks.gen, ks.kill, ks.killAll = grow(ks.gen, nb*nw), grow(ks.kill, nb*nw), grow(ks.killAll, nb*nw)
	ks.replay = grow(ks.replay, nb)
	ks.in, ks.out, ks.thrown = grow(ks.in, nw), grow(ks.out, nw), grow(ks.thrown, nw)
	in, out, thrown := ks.in, ks.out, ks.thrown
	ks.uses = ks.uses[:0]
	ks.useBits = ks.useBits[:0]
	addUse := func(i, b, r int, k regKind, gen, kl []uint64) {
		ks.uses = append(ks.uses, kindUse{int32(i), int32(b), int32(r), k})
		ks.useBits = append(ks.useBits, kl...)
		ks.useBits = append(ks.useBits, gen...)
	}
	for b := 0; b < nb; b++ {
		gen, kl, all := ks.gen[b*nw:(b+1)*nw], ks.kill[b*nw:(b+1)*nw], ks.killAll[b*nw:(b+1)*nw]
		for i := int(starts[b]); i < int(starts[b+1]); i++ {
			ins := ks.at(code, entry, i)
			if u := kindUses[ins.op]; u.kind != kindAny {
				addUse(i, b, int([3]uint16{ins.a, ins.b, ins.c}[u.field]), u.kind, gen, kl)
			} else if ins.op == OpPyMakeFunc || ins.op == OpMakeClosure && ins.c == 0 {
				for _, uv := range art.Funcs[ins.fn].Upvalues {
					if uv.FromParentLocal && (ins.op == OpPyMakeFunc || !uv.ByValue) {
						addUse(i, b, int(uv.Index), kindBox, gen, kl)
					}
				}
			}
			if (ins.op == OpMov || ins.op == OpAliasImport) && ks.trk[ins.a] {
				ks.replay[b] = true
			}
			if !ks.effect(art.Lang, ins, in, out) {
				continue
			}
			for k := range out {
				all[k] |= in[k]
				c := in[k] &^ out[k]
				kl[k] |= c
				gen[k] = gen[k]&^c | out[k]
				in[k], out[k] = 0, 0
			}
		}
	}

	ks.state = grow(ks.state, nb*nw)
	ks.stacks = grow(ks.stacks, nb)
	ks.pushed = grow(ks.pushed, n)
	ks.seen = grow(ks.seen, nb)
	ks.queued = grow(ks.queued, nb)
	state, stacks, seen, queued := ks.state, ks.stacks, ks.seen, ks.queued
	work := ks.work[:0]
	join := func(t int, src []uint64, hs *handlerFrame) {
		dst := state[t*nw : (t+1)*nw]
		changed := false
		if !seen[t] {
			seen[t] = true
			for k := range dst {
				dst[k] = src[k]
			}
			stacks[t] = hs
			changed = true
		} else {
			for k, x := range src {
				if y := dst[k] & x; y != dst[k] {
					dst[k] = y
					changed = true
				}
			}
			if stacks[t] != unknownHandlers && !sameHandlers(stacks[t], hs) {
				stacks[t] = unknownHandlers
				changed = true
			}
		}
		if changed && !queued[t] {
			queued[t] = true
			work = append(work, int32(t))
		}
	}
	toHandler := func(h *handlerFrame, s []uint64, rest *handlerFrame) {
		for k := range thrown {
			thrown[k] = s[k]
		}
		for r := h.bind; r < h.bind+h.nbind; r++ {
			if ks.trk[r] {
				for _, f := range ks.fact[r*numRegKinds+1 : (r+1)*numRegKinds] {
					if f != 0 {
						thrown[(f-1)/64] &^= 1 << ((f - 1) % 64)
					}
				}
			}
		}
		join(int(blockOf[h.target]), thrown, rest)
	}
	handlerAt := func(i int, parent *handlerFrame) *handlerFrame {
		h := ks.pushed[i]
		if h == nil || h.next != parent {
			in := ks.at(code, entry, i)
			h = ks.frame()
			*h = handlerFrame{push: i, target: TargetAt(code, entry+i*InstrSize) / InstrSize, bind: int(in.b), nbind: 1, next: parent}
			if in.c == 1 && art.Lang == LangJS {
				h.nbind = 2
			}
			ks.pushed[i] = h
		}
		return h
	}

	seen[0], queued[0] = true, true
	work = append(work, 0)
	for len(work) > 0 {
		b := int(work[len(work)-1])
		work = work[:len(work)-1]
		queued[b] = false
		bin := state[b*nw : (b+1)*nw]
		hs := stacks[b]
		if hs != nil {
			all := ks.killAll[b*nw : (b+1)*nw]
			for k := range in {
				in[k] = bin[k] &^ all[k]
			}
			if hs == unknownHandlers {
				for _, p := range ks.handlers {
					toHandler(handlerAt(int(p), nil), in, unknownHandlers)
				}
			} else {
				toHandler(hs, in, hs.next)
			}
		}
		last := int(starts[b+1]) - 1
		if ks.replay[b] {
			for k := range out {
				out[k] = bin[k]
			}
			for i := int(starts[b]); i <= last; i++ {
				ks.step(art.Lang, ks.at(code, entry, i), out, in, thrown)
			}
		} else {
			gen, kl := ks.gen[b*nw:(b+1)*nw], ks.kill[b*nw:(b+1)*nw]
			for k := range out {
				out[k] = bin[k]&^kl[k] | gen[k]
			}
		}
		op := ks.at(code, entry, last).op
		outStack := hs
		switch {
		case op == OpPushHandler:
			if hs != unknownHandlers {
				outStack = handlerAt(last, hs)
			}
		case op == OpPopHandler && hs != nil && hs != unknownHandlers:
			outStack = hs.next
		}
		if op != OpPushHandler && table[op].kinds[fieldA] == OperandTarget {
			join(int(blockOf[TargetAt(code, entry+last*InstrSize)/InstrSize]), out, outStack)
		}
		if !op.EndsBlock() && last+1 < n {
			join(b+1, out, outStack)
		}
	}
	ks.work = work

	// The uses are in instruction order, so one replay of a block serves all its uses.
	replayed, pos := -1, 0
	for ui, u := range ks.uses {
		b := int(u.block)
		if !seen[b] {
			continue
		}
		bin := state[b*nw : (b+1)*nw]
		if ks.replay[b] {
			if replayed != b {
				replayed, pos = b, int(starts[b])
				for k := range out {
					out[k] = bin[k]
				}
			}
			for ; pos < int(u.i); pos++ {
				ks.step(art.Lang, ks.at(code, entry, pos), out, in, thrown)
			}
		} else {
			bits := ks.useBits[2*nw*ui:]
			for k := range out {
				out[k] = bin[k]&^bits[k] | bits[nw+k]
			}
		}
		if !ks.has(out, int(u.reg), u.kind) {
			ins := ks.at(code, entry, int(u.i))
			return fmt.Errorf("%v at %d: register %d is not proven to hold %s", ins.op, u.i, u.reg, kindNames[u.kind])
		}
	}
	return nil
}
