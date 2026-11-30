package sre

// Validate checks code against the shapes re's compiler generates (sre.c's _validate), so the
// matcher never reads outside it: every jump forward and inside its block, charsets well formed,
// group numbers within groups.
func Validate(code []uint32, groups int) bool {
	if groups < 0 || groups > MaxGroups || len(code) == 0 || code[len(code)-1] != opSuccess {
		return false
	}
	return validateInner(code, 0, len(code)-1, groups) == 0
}

type vstate struct {
	code []uint32
	pc   int
	end  int
	ok   bool
}

func (v *vstate) next() uint32 {
	if v.pc >= v.end {
		v.ok = false
		return 0
	}
	x := v.code[v.pc]
	v.pc++
	return x
}

// skip reads a skip count adj short of the block, which must fit before end.
func (v *vstate) skip(adj uint32) uint32 {
	if v.pc >= v.end {
		v.ok = false
		return 0
	}
	s := v.code[v.pc]
	if uint64(s-adj) > uint64(v.end-v.pc) {
		v.ok = false
		return 0
	}
	v.pc++
	return s
}

func validateCharset(code []uint32, pc, end int) bool {
	v := &vstate{code: code, pc: pc, end: end, ok: true}
	for v.pc < v.end {
		op := v.next()
		if !v.ok {
			return false
		}
		switch op {
		case opNegate:
		case opLiteral:
			v.next()
		case opRange, opRangeUniIgnore:
			v.next()
			v.next()
		case opCharset:
			if 256/32 > v.end-v.pc {
				return false
			}
			v.pc += 256 / 32
		case opBigCharset:
			arg := v.next()
			if !v.ok || 256/4 > v.end-v.pc {
				return false
			}
			for i := 0; i < 256; i++ {
				if (code[v.pc+i/4]>>(8*(i%4)))&0xff >= arg {
					return false
				}
			}
			v.pc += 256 / 4
			if uint64(arg)*(256/32) > uint64(v.end-v.pc) {
				return false
			}
			v.pc += int(arg) * (256 / 32)
		case opCategory:
			if arg := v.next(); arg > catUniNotLinebreak {
				return false
			}
		default:
			return false
		}
		if !v.ok {
			return false
		}
	}
	return true
}

// validateInner is 0 when code[pc:end] is valid, -1 when not, and 1 when it is and ends with a JUMP.
func validateInner(code []uint32, pc, end, groups int) int {
	if pc > end {
		return -1
	}
	v := &vstate{code: code, pc: pc, end: end, ok: true}
	fail := func() int { return -1 }
	for v.pc < v.end {
		op := v.next()
		if !v.ok {
			return fail()
		}
		switch op {
		case opMark:
			if arg := v.next(); uint64(arg) > 2*uint64(groups)+1 {
				return fail()
			}
		case opLiteral, opNotLiteral, opLiteralIgnore, opNotLiteralIgnore, opLiteralUniIgnore,
			opNotLiteralUniIgnore, opLiteralLocIgnore, opNotLiteralLocIgnore:
			v.next()
		case opSuccess, opFailure, opAny, opAnyAll:
		case opAt:
			if arg := v.next(); arg > atUniNonBoundary {
				return fail()
			}
		case opIn, opInIgnore, opInUniIgnore, opInLocIgnore:
			skip := v.skip(0)
			if !v.ok || skip < 2 || !validateCharset(code, v.pc, v.pc+int(skip)-2) || code[v.pc+int(skip)-2] != opFailure {
				return fail()
			}
			v.pc += int(skip) - 1
		case opInfo:
			// <INFO> <1=skip> <2=flags> <3=min> <4=max> [prefix or charset]
			skip := v.skip(0)
			if !v.ok || skip < 1 {
				return fail()
			}
			newcode := v.pc + int(skip) - 1
			flags := v.next()
			v.next()
			v.next()
			if !v.ok || flags&^(infoPrefix|infoLiteral|infoCharset) != 0 || flags&infoPrefix != 0 && flags&infoCharset != 0 ||
				flags&infoLiteral != 0 && flags&infoPrefix == 0 {
				return fail()
			}
			if flags&infoPrefix != 0 {
				n := v.next()
				v.next()
				if !v.ok || uint64(n) > uint64(newcode-v.pc) {
					return fail()
				}
				v.pc += int(n)
				if uint64(n) > uint64(newcode-v.pc) {
					return fail()
				}
				for i := 0; i < int(n); i++ {
					if code[v.pc+i] >= n {
						return fail()
					}
				}
				v.pc += int(n)
			}
			if flags&infoCharset != 0 {
				if !validateCharset(code, v.pc, newcode-1) || code[newcode-1] != opFailure {
					return fail()
				}
				v.pc = newcode
			} else if v.pc != newcode {
				return fail()
			}
		case opBranch:
			target := -1
			for {
				skip := v.skip(0)
				if !v.ok {
					return fail()
				}
				if skip == 0 {
					break
				}
				if skip < 3 || validateInner(code, v.pc, v.pc+int(skip)-3, groups) != 0 {
					return fail()
				}
				v.pc += int(skip) - 3
				if v.next() != opJump || !v.ok {
					return fail()
				}
				skip = v.skip(0)
				if !v.ok || skip < 1 {
					return fail()
				}
				if target < 0 {
					target = v.pc + int(skip) - 1
				} else if v.pc+int(skip)-1 != target {
					return fail()
				}
			}
			if v.pc != target {
				return fail()
			}
		case opRepeatOne, opMinRepeatOne, opPossessiveRepeatOne:
			skip := v.skip(0)
			min, max := v.next(), v.next()
			if !v.ok || min > max || skip < 4 || validateInner(code, v.pc, v.pc+int(skip)-4, groups) != 0 {
				return fail()
			}
			v.pc += int(skip) - 4
			if v.next() != opSuccess || !v.ok {
				return fail()
			}
		case opRepeat, opPossessiveRepeat:
			skip := v.skip(0)
			min, max := v.next(), v.next()
			if !v.ok || min > max || skip < 3 || validateInner(code, v.pc, v.pc+int(skip)-3, groups) != 0 {
				return fail()
			}
			v.pc += int(skip) - 3
			last := v.next()
			if !v.ok || op == opPossessiveRepeat && last != opSuccess || op == opRepeat && last != opMaxUntil && last != opMinUntil {
				return fail()
			}
		case opAtomicGroup:
			skip := v.skip(0)
			if !v.ok || skip < 2 || validateInner(code, v.pc, v.pc+int(skip)-2, groups) != 0 {
				return fail()
			}
			v.pc += int(skip) - 2
			if v.next() != opSuccess || !v.ok {
				return fail()
			}
		case opGroupref, opGrouprefIgnore, opGrouprefUniIgnore, opGrouprefLocIgnore:
			if arg := v.next(); !v.ok || uint64(arg) >= uint64(groups) {
				return fail()
			}
		case opGrouprefExists:
			if arg := v.next(); !v.ok || uint64(arg) >= uint64(groups) {
				return fail()
			}
			skip := v.skip(1)
			if !v.ok || skip < 1 {
				return fail()
			}
			v.pc-- // the skip is relative to the first argument
			rc := validateInner(code, v.pc+1, v.pc+int(skip)-1, groups)
			if rc == 1 {
				v.pc += int(skip) - 2 // after the JUMP, at <skipno>
				skip = v.skip(0)
				if !v.ok || skip < 1 {
					return fail()
				}
				rc = validateInner(code, v.pc, v.pc+int(skip)-1, groups)
			}
			if rc != 0 {
				return fail()
			}
			v.pc += int(skip) - 1
		case opAssert, opAssertNot:
			skip := v.skip(0)
			v.next() // 0 for lookahead, the width for lookbehind
			if !v.ok || skip < 2 {
				return fail()
			}
			v.pc--
			if validateInner(code, v.pc+1, v.pc+int(skip)-2, groups) != 0 {
				return fail()
			}
			v.pc += int(skip) - 2
			if v.next() != opSuccess || !v.ok {
				return fail()
			}
		case opJump:
			if v.pc+1 != v.end {
				return fail()
			}
			return 1
		default:
			return fail()
		}
		if !v.ok {
			return fail()
		}
	}
	return 0
}
