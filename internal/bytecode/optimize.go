package bytecode

import "sort"

// Optimize cleans one function body in place, after the compiler has emitted and patched all of
// it. It never moves an instruction: a deleted one becomes OpNop, so every jump target, handler
// range, line and span row and register-liveness row keyed by instruction index stays valid. It
// threads a jump through a jump that leads straight on, folds a branch on a register the previous
// instruction just loaded a constant into, drops a jump to the next instruction, and clears what no
// path reaches. With lines (a body's line table, instruction-indexed), a branch threads through a
// jump only when that jump has no line of its own or shares the branch's, as CPython's flowgraph
// does, so tracing still sees every line a path runs.
func Optimize(code []byte, lines []PosEntry) {
	n := len(code) / InstrSize
	if n == 0 {
		return
	}
	threadJumps(code, n, lines)
	foldConstBranches(code, n)
	for pc := range n {
		w := code[pc*InstrSize:]
		if op, _, _, _ := DecodeAt(code, pc*InstrSize); op == OpJump && TargetAt(code, pc*InstrSize) == (pc+1)*InstrSize {
			EncodeInto(w, OpNop, 0, 0, 0)
		}
	}
	clearUnreachable(code, n)
}

// threadJumps retargets each branch that lands on an OpJump to that jump's destination. A branch
// keeps its direction: one that went forward never becomes a back edge and a back edge never
// becomes a forward jump, so loop structure (and what tiers key on it) is untouched. A handler
// install is left alone.
func threadJumps(code []byte, n int, lines []PosEntry) {
	for pc := range n {
		off := pc * InstrSize
		op, _, _, _ := DecodeAt(code, off)
		if !op.HasTarget() || op == OpPushHandler {
			continue
		}
		t := TargetAt(code, off)
		dest := t
		line := lineRow(lines, pc)
		for hops := 0; hops < n && dest/InstrSize < n; hops++ {
			if next, _, _, _ := DecodeAt(code, dest); next != OpJump {
				break
			}
			if l := lineRow(lines, dest/InstrSize); l != 0 && l != NoLine && l != line {
				break
			}
			nt := TargetAt(code, dest)
			if nt == dest {
				break
			}
			dest = nt
		}
		if dest != t && (t <= off) == (dest <= off) {
			encodeTarget(code[off:off+InstrSize], dest/InstrSize)
		}
	}
}

// lineRow is the Pos of the line-table row instruction pc falls in, 0 without a table or a row.
func lineRow(lines []PosEntry, pc int) uint32 {
	k := sort.Search(len(lines), func(k int) bool { return int(lines[k].IP) > pc }) - 1
	if k < 0 {
		return 0
	}
	return lines[k].Pos
}

// branchTargets marks every instruction some branch or handler install can land on.
func branchTargets(code []byte, n int) []bool {
	targets := make([]bool, n+1)
	for pc := range n {
		if op, _, _, _ := DecodeAt(code, pc*InstrSize); op.HasTarget() {
			targets[TargetAt(code, pc*InstrSize)/InstrSize] = true
		}
	}
	return targets
}

// foldConstBranches decides OpJumpIfTrue and OpJumpIfFalse when the instruction just before them,
// which no branch lands past, loaded undefined or a small integer into the tested register. The
// load stays; the branch becomes an OpJump or OpNop.
func foldConstBranches(code []byte, n int) {
	targets := branchTargets(code, n)
	for pc := 1; pc < n; pc++ {
		off := pc * InstrSize
		op, _, reg, _ := DecodeAt(code, off)
		if (op != OpJumpIfTrue && op != OpJumpIfFalse) || targets[pc] {
			continue
		}
		var truth bool
		switch lop, dst, imm, _ := DecodeAt(code, off-InstrSize); {
		case lop == OpLoadUndef && dst == reg:
		case lop == OpLoadSmallInt && dst == reg:
			truth = imm != 0
		default:
			continue
		}
		if truth != (op == OpJumpIfTrue) {
			EncodeInto(code[off:off+InstrSize], OpNop, 0, 0, 0)
			continue
		}
		t := TargetAt(code, off)
		EncodeInto(code[off:off+InstrSize], OpJump, 0, 0, 0)
		encodeTarget(code[off:off+InstrSize], t/InstrSize)
	}
}

// clearUnreachable turns into OpNop every instruction no path from the entry reaches: control
// falls through any instruction but OpJump, OpReturn and OpThrow, and a branch or handler install
// reaches its target. The last instruction stays when it ends a block, so a body still ends in one.
func clearUnreachable(code []byte, n int) {
	live := make([]bool, n)
	work := []int{0}
	for len(work) > 0 {
		pc := work[len(work)-1]
		work = work[:len(work)-1]
		for pc < n && !live[pc] {
			live[pc] = true
			op, _, _, _ := DecodeAt(code, pc*InstrSize)
			if op.HasTarget() {
				if t := TargetAt(code, pc*InstrSize) / InstrSize; t < n && !live[t] {
					work = append(work, t)
				}
			}
			if op.EndsBlock() {
				break
			}
			pc++
		}
	}
	for pc := range n {
		op, _, _, _ := DecodeAt(code, pc*InstrSize)
		if !live[pc] && !(pc == n-1 && op.EndsBlock()) {
			EncodeInto(code[pc*InstrSize:], OpNop, 0, 0, 0)
		}
	}
}
