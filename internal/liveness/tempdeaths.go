package liveness

import (
	"fmt"
	"slices"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TempDeaths is, for each instruction of function fi, the registers temp admits that the instruction
// is the last to touch: read or written there and live after it on no path, the exceptional edges to
// the frame's handlers included (a throw can leave before its writes). An interpreter that counts
// references lets go of what they hold right after the instruction runs, where a stack machine pops
// it (docs/65). A temporary a predecessor holds that dies on the way to an instruction not touching it
// (the edge out of a loop, a branch that skips its reads, an exception's edge to a handler) is that
// instruction's, as CPython's stack drops what such an edge leaves.
// The runtime reads each of reads' registers at every instruction of its range (an except clause's
// exception, which sys.exc_info and a bare raise read), so that one dies where the range is left.
// ok=false when the handler stacks are not static or an opcode is not modeled.
func TempDeaths(art *bytecode.Artifact, fi int, temp func(uint16) bool, reads []bytecode.HandlerRange) (deaths [][]uint16, ok bool) {
	fn := art.Funcs[fi]
	body := art.Code[fn.Entry : int(fn.Entry)+int(fn.Length)]
	nb := len(body) / bytecode.InstrSize
	n := int(fn.NumRegs)
	stacks, seen, why := handlerStacks(body)
	if why != "" {
		return nil, false
	}
	offToBlock := make(map[int]int, nb)
	for i := range nb {
		offToBlock[i*bytecode.InstrSize] = i
	}
	gen, kill, touch := make([]regSet, nb), make([]regSet, nb), make([]regSet, nb)
	// fallKill is what an instruction writes only on its fall-through edge: the item OpPyForIter
	// binds when the iterator yields.
	fallKill := make([]regSet, nb)
	succs := make([][]int, nb)
	exc := make([]int, nb)     // the handler an instruction may throw to, or -1
	bind := make([]regSet, nb) // what the runtime binds there: the exception, or a finally's pair
	for i := range nb {
		gen[i], kill[i], touch[i] = newRegSet(n), newRegSet(n), newRegSet(n)
		read := func(r uint16) {
			if int(r) < n {
				if !kill[i].has(r) {
					gen[i].add(r)
				}
				touch[i].add(r)
			}
		}
		write := func(r uint16) {
			if int(r) < n {
				kill[i].add(r)
				touch[i].add(r)
			}
		}
		op, a, b, c := bytecode.DecodeAt(body, i*bytecode.InstrSize)
		if !fnInstrEffects(art, fn, i, op, a, b, c, read, write) {
			return nil, false
		}
		fallKill[i] = newRegSet(n)
		if op == bytecode.OpPyForIter && int(c) < n {
			fallKill[i].add(c)
			touch[i].add(c)
		}
		for _, h := range reads {
			if uint32(i) >= h.Lo && uint32(i) < h.Hi {
				read(h.Reg)
			}
		}
		succs[i] = blockSuccs(body, nb, offToBlock, i, (i+1)*bytecode.InstrSize)
		exc[i] = -1
		if seen[i] && len(stacks[i]) > 0 {
			push := stacks[i][len(stacks[i])-1]
			_, _, hb, hc := bytecode.DecodeAt(body, push)
			exc[i] = bytecode.TargetAt(body, push) / bytecode.InstrSize
			bind[i] = newRegSet(n)
			if int(hb) < n {
				bind[i].add(hb)
				if hc == 1 && int(hb)+1 < n {
					bind[i].add(hb + 1)
				}
			}
		}
	}
	liveIn, liveOut, flow := make([]regSet, nb), make([]regSet, nb), make([]regSet, nb)
	for i := range nb {
		liveIn[i], liveOut[i], flow[i] = newRegSet(n), newRegSet(n), newRegSet(n)
		liveIn[i].or(gen[i])
	}
	for changed := true; changed; {
		changed = false
		for i := nb - 1; i >= 0; i-- {
			for _, s := range succs[i] {
				if s >= nb {
					continue
				}
				if liveOut[i].or(liveIn[s]) {
					changed = true
				}
				if s == i+1 {
					flow[i].orDiff(liveIn[s], fallKill[i])
				} else {
					flow[i].or(liveIn[s])
				}
			}
			if e := exc[i]; e >= 0 && e < nb {
				// A throw can leave before the instruction's writes: what the handler reads is live
				// in, and so after it as well.
				if liveIn[i].orDiff(liveIn[e], bind[i]) {
					changed = true
				}
				if liveOut[i].orDiff(liveIn[e], bind[i]) {
					changed = true
				}
			}
			if liveIn[i].orDiff(flow[i], kill[i]) {
				changed = true
			}
		}
	}
	// held is what may hold a value as control reaches each instruction: what a predecessor's edge to
	// it carries live, or, on an exception's edge, what the thrower had live or wrote.
	// What the runtime binds at a handler's entry stays as the old analysis leaves it.
	held, bound := make([]regSet, nb), make([]regSet, nb)
	for i := range nb {
		held[i], bound[i] = newRegSet(n), newRegSet(n)
	}
	for i := range nb {
		if !seen[i] {
			continue
		}
		for _, s := range succs[i] {
			if s < nb {
				held[s].or(liveOut[i])
			}
		}
		if e := exc[i]; e >= 0 && e < nb {
			held[e].or(liveIn[i])
			held[e].or(kill[i])
			bound[e].or(bind[i])
		}
	}
	deaths = make([][]uint16, nb)
	for i := range nb {
		if !seen[i] {
			continue
		}
		for r := uint16(0); int(r) < n; r++ {
			if liveOut[i].has(r) || !temp(r) {
				continue
			}
			if touch[i].has(r) || held[i].has(r) && !liveIn[i].has(r) && !bound[i].has(r) {
				deaths[i] = append(deaths[i], r)
			}
		}
	}
	return deaths, true
}

// handlerStacks is, per instruction index, the try-handler stack of this frame active when it
// executes: the OpPushHandler offsets whose records are on the handler stack, outermost first. It
// propagates over the control flow exactly as handlerDepths does (a handler's catch/finally target
// is seeded with the stack BEFORE its push: the runtime pops the record before dispatching there),
// but carries the stack, not only its depth. seen[i] is false for an instruction no path reaches.
// why is "" when the stacks are static, else what is not: two paths reaching one instruction with
// different stacks, a pop that finds none, or an edge off the end of the body.
func handlerStacks(body []byte) (stacks [][]int, seen []bool, why string) {
	n := len(body) / bytecode.InstrSize
	stacks = make([][]int, n)
	seen = make([]bool, n)
	type seed struct {
		i  int
		st []int
	}
	work := []seed{{0, nil}}
	for len(work) > 0 {
		s := work[len(work)-1]
		work = work[:len(work)-1]
		if s.i < 0 || s.i >= n {
			return nil, nil, "an edge off the end of the body"
		}
		if seen[s.i] {
			if !slices.Equal(stacks[s.i], s.st) {
				op, _, _, _ := bytecode.DecodeAt(body, s.i*bytecode.InstrSize)
				return nil, nil, fmt.Sprintf("two paths reach %s at +%d with handler stacks %v and %v",
					op, s.i*bytecode.InstrSize, stacks[s.i], s.st)
			}
			continue
		}
		seen[s.i], stacks[s.i] = true, s.st
		op, _, _, _ := bytecode.DecodeAt(body, s.i*bytecode.InstrSize)
		tgt := bytecode.TargetAt(body, s.i*bytecode.InstrSize) / bytecode.InstrSize
		next := s.st
		switch {
		case op == bytecode.OpPushHandler:
			work = append(work, seed{tgt, s.st})
			next = append(slices.Clip(s.st), s.i*bytecode.InstrSize) // a fresh array: siblings share s.st
		case op == bytecode.OpPopHandler:
			if len(s.st) == 0 {
				return nil, nil, fmt.Sprintf("a pop with no handler at +%d", s.i*bytecode.InstrSize)
			}
			next = s.st[: len(s.st)-1 : len(s.st)-1]
		case op == bytecode.OpReturn, op == bytecode.OpThrow,
			op == bytecode.OpThrowTypeError, op == bytecode.OpThrowReferenceError:
			continue
		case op == bytecode.OpJump:
			work = append(work, seed{tgt, s.st})
			continue
		case isControlJump(op):
			work = append(work, seed{tgt, s.st})
		}
		work = append(work, seed{s.i + 1, next})
	}
	return stacks, seen, ""
}

// isControlJump reports whether op is a bytecode branch (which ends a block).
func isControlJump(op bytecode.Op) bool {
	switch op {
	case bytecode.OpJump, bytecode.OpJumpIfTrue, bytecode.OpJumpIfFalse, bytecode.OpJumpIfNotNullish,
		bytecode.OpJumpIfNotLt, bytecode.OpJumpIfNotLte, bytecode.OpJumpIfNotGt, bytecode.OpJumpIfNotGte,
		bytecode.OpJumpIfStrictEq, bytecode.OpJumpIfStrictNeq,
		bytecode.OpPyJumpIfTrue, bytecode.OpPyJumpIfFalse, bytecode.OpPyRangeGuard, bytecode.OpPyForIter, bytecode.OpPySpecCheck, bytecode.OpPySpecKind:
		return true
	}
	return false
}
