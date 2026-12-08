package sre

// The matcher of sre_lib.h. Positions are indexes into the string; a mark or a repeat's last
// position of -1 is C's NULL.

// Char is a string's element: a byte of a bytes-like object or an ASCII str, or a code point.
type Char interface{ ~uint8 | ~int32 }

type repeat struct {
	count   int
	pc      int // the REPEAT operator's arguments, -1 for a possessive repeat
	lastPtr int
	prev    *repeat
}

// State is one match's state (SRE_STATE): the string, the slice searched, the marks.
type State[T Char] struct {
	Str         []T
	Start, End  int // the slice searched; matching begins at Ptr
	Ptr         int
	MatchAll    bool
	MustAdvance bool
	Mark        []int
	LastMark    int
	LastIndex   int

	repeat *repeat
	data   []int // the saved marks and repeat positions (sre_lib.h's data stack)
	ctxs   []mctx
	steps  uint32
	// Interrupted is checked every 4096 steps, as PyErr_CheckSignals; Limit bounds the backtracking
	// stacks' entries.
	Interrupted func() bool
	Limit       int
}

// NewState starts a match of a pattern with groups groups over str[start:end].
func NewState[T Char](str []T, start, end, groups int) *State[T] {
	s := new(State[T])
	s.Init(str, start, end, groups)
	return s
}

// Init starts a new match in s, as NewState does. It keeps s's Interrupted and Limit, and the room
// its stacks have grown.
func (s *State[T]) Init(str []T, start, end, groups int) {
	start = min(max(start, 0), len(str))
	end = min(max(end, 0), len(str))
	mark := s.Mark
	if cap(mark) < 2*groups {
		mark = make([]int, 2*groups)
	} else {
		mark = mark[:2*groups]
		clear(mark)
	}
	*s = State[T]{Str: str, Start: start, End: end, Ptr: start, Mark: mark, LastMark: -1, LastIndex: -1,
		data: s.data[:0], ctxs: s.ctxs[:0], Interrupted: s.Interrupted, Limit: s.Limit}
}

// Room is how many entries s's stacks hold room for.
func (s *State[T]) Room() int { return cap(s.data) + cap(s.ctxs) }

// Reset clears the marks and repeats between two matches (state_reset).
func (s *State[T]) Reset() {
	s.LastMark, s.LastIndex = -1, -1
	s.repeat = nil
	s.data = s.data[:0]
}

type mctx struct {
	count               int
	chr                 uint32
	rep                 *repeat
	lastmark, lastindex int
	pc, ptr             int
	toplevel            bool
	jump                int
}

const (
	jumpNone = iota
	jumpMaxUntil1
	jumpMaxUntil2
	jumpMaxUntil3
	jumpMinUntil1
	jumpMinUntil2
	jumpMinUntil3
	jumpRepeat
	jumpRepeatOne1
	jumpRepeatOne2
	jumpMinRepeatOne
	jumpBranch
	jumpAssert
	jumpAssertNot
	jumpPossRepeat1
	jumpPossRepeat2
	jumpAtomicGroup
)

func (s *State[T]) at(ptr int, at uint32) bool {
	end := s.End
	switch at {
	case atBeginning, atBeginningString:
		return ptr == 0
	case atBeginningLine:
		return ptr == 0 || isLinebreak(uint32(s.Str[ptr-1]))
	case atEnd:
		return end-ptr == 1 && isLinebreak(uint32(s.Str[ptr])) || ptr == end
	case atEndLine:
		return ptr == end || isLinebreak(uint32(s.Str[ptr]))
	case atEndString:
		return ptr == end
	}
	var word func(uint32) bool
	switch at {
	case atBoundary, atNonBoundary:
		word = isWord
	case atLocBoundary, atLocNonBoundary:
		word = locWord
	case atUniBoundary, atUniNonBoundary:
		word = uniWord
	default:
		return false
	}
	if end == 0 {
		return false
	}
	that := ptr > 0 && word(uint32(s.Str[ptr-1]))
	this := ptr < end && word(uint32(s.Str[ptr]))
	if at == atBoundary || at == atLocBoundary || at == atUniBoundary {
		return this != that
	}
	return this == that
}

// fits reports whether code point c is one T holds (sre_lib.h's SIZEOF_SRE_CHAR < 4 checks).
func fits[T Char](c uint32) bool { return uint32(T(c)) == c }

// count is how many times the single-character pattern at pc matches from s.Ptr, at most max.
func (s *State[T]) count(code []uint32, pc int, max int) (int, error) {
	ptr, end := s.Ptr, s.End
	if max < end-ptr && max != MaxRepeat {
		end = ptr + max
	}
	str := s.Str
	switch code[pc] {
	case opIn:
		for ptr < end && charset(code, pc+2, uint32(str[ptr])) {
			ptr++
		}
	case opAny:
		for ptr < end && !isLinebreak(uint32(str[ptr])) {
			ptr++
		}
	case opAnyAll:
		ptr = end
	case opLiteral:
		chr := code[pc+1]
		if fits[T](chr) {
			for ptr < end && uint32(str[ptr]) == chr {
				ptr++
			}
		}
	case opLiteralIgnore:
		chr := code[pc+1]
		for ptr < end && lowerASCII(uint32(str[ptr])) == chr {
			ptr++
		}
	case opLiteralUniIgnore:
		chr := code[pc+1]
		for ptr < end && lowerUnicode(uint32(str[ptr])) == chr {
			ptr++
		}
	case opLiteralLocIgnore:
		chr := code[pc+1]
		for ptr < end && charLocIgnore(chr, uint32(str[ptr])) {
			ptr++
		}
	case opNotLiteral:
		chr := code[pc+1]
		if !fits[T](chr) {
			ptr = end
		} else {
			for ptr < end && uint32(str[ptr]) != chr {
				ptr++
			}
		}
	case opNotLiteralIgnore:
		chr := code[pc+1]
		for ptr < end && lowerASCII(uint32(str[ptr])) != chr {
			ptr++
		}
	case opNotLiteralUniIgnore:
		chr := code[pc+1]
		for ptr < end && lowerUnicode(uint32(str[ptr])) != chr {
			ptr++
		}
	case opNotLiteralLocIgnore:
		chr := code[pc+1]
		for ptr < end && !charLocIgnore(chr, uint32(str[ptr])) {
			ptr++
		}
	default:
		// A repeated single-character pattern of any other form.
		start := ptr
		for s.Ptr < end {
			i, err := s.match(code, pc, false)
			if err != nil {
				return 0, err
			}
			if i == 0 {
				break
			}
		}
		return s.Ptr - start, nil
	}
	return ptr - s.Ptr, nil
}

func (s *State[T]) push(vals ...int) error {
	if s.Limit > 0 && len(s.data)+len(vals)+len(s.ctxs)*8 > s.Limit {
		return ErrMemory
	}
	s.data = append(s.data, vals...)
	return nil
}

func (s *State[T]) markPush(lastmark int) error {
	if lastmark >= 0 {
		return s.push(s.Mark[:lastmark+1]...)
	}
	return nil
}

func (s *State[T]) markPop(lastmark int, discard bool) {
	if lastmark >= 0 {
		n := lastmark + 1
		copy(s.Mark[:n], s.data[len(s.data)-n:])
		if discard {
			s.data = s.data[:len(s.data)-n]
		}
	}
}

func (s *State[T]) markDiscard(lastmark int) {
	if lastmark >= 0 {
		s.data = s.data[:len(s.data)-(lastmark+1)]
	}
}

// Match matches the pattern at the start of the slice (sre_match): 1 matched, 0 did not.
func (s *State[T]) Match(code []uint32) (int, error) { return s.match(code, 0, true) }

// match is SRE(match), its recursion an explicit stack of contexts: a call of the matcher on a
// sub-pattern pushes one and goes to entrance; its return pops it and resumes the caller after
// the call, at the label its jump names.
func (s *State[T]) match(code []uint32, pc int, toplevel bool) (int, error) {
	end := s.End
	str := s.Str
	base := len(s.ctxs)
	s.ctxs = append(s.ctxs, mctx{toplevel: toplevel, jump: jumpNone})
	ci := base
	var (
		ret, ptr, i, j, p, e int
		op                   uint32
		rep                  *repeat
		repeatOfTail         *repeat
	)
	// call pushes a context for a match of the sub-pattern at next, which returns to jump.
	call := func(jump, next int, top bool) error {
		s.ctxs[ci].pc, s.ctxs[ci].ptr = pc, ptr
		if s.Limit > 0 && len(s.ctxs)*8+len(s.data) > s.Limit {
			return ErrMemory
		}
		s.ctxs = append(s.ctxs, mctx{pc: next, toplevel: top, jump: jump})
		ci = len(s.ctxs) - 1
		pc = next
		return nil
	}
	lastmarkSave := func() { s.ctxs[ci].lastmark, s.ctxs[ci].lastindex = s.LastMark, s.LastIndex }
	lastmarkRestore := func() { s.LastMark, s.LastIndex = s.ctxs[ci].lastmark, s.ctxs[ci].lastindex }
	ctx := func() *mctx { return &s.ctxs[ci] }

entrance:
	ptr = s.Ptr
	if code[pc] == opInfo {
		// <INFO> <1=skip> <2=flags> <3=min> ...
		if code[pc+3] != 0 && end-ptr < int(code[pc+3]) {
			goto failure
		}
		pc += int(code[pc+1]) + 1
	}

dispatch:
	s.steps++
	if s.steps&0xfff == 0 && s.Interrupted != nil && s.Interrupted() {
		return 0, ErrInterrupted
	}
	op = code[pc]
	pc++
	switch op {
	case opMark:
		// <MARK> <gid>
		i = int(code[pc])
		if i&1 != 0 {
			s.LastIndex = i/2 + 1
		}
		if i > s.LastMark {
			for j = s.LastMark + 1; j < i; j++ {
				s.Mark[j] = -1
			}
			s.LastMark = i
		}
		s.Mark[i] = ptr
		pc++
		goto dispatch

	case opLiteral:
		if ptr >= end || uint32(str[ptr]) != code[pc] {
			goto failure
		}
		pc++
		ptr++
		goto dispatch

	case opNotLiteral:
		if ptr >= end || uint32(str[ptr]) == code[pc] {
			goto failure
		}
		pc++
		ptr++
		goto dispatch

	case opSuccess:
		if ctx().toplevel && (s.MatchAll && ptr != s.End || s.MustAdvance && ptr == s.Start) {
			goto failure
		}
		s.Ptr = ptr
		goto success

	case opAt:
		if !s.at(ptr, code[pc]) {
			goto failure
		}
		pc++
		goto dispatch

	case opCategory:
		if ptr >= end || !category(code[pc], uint32(str[ptr])) {
			goto failure
		}
		pc++
		ptr++
		goto dispatch

	case opAny:
		if ptr >= end || isLinebreak(uint32(str[ptr])) {
			goto failure
		}
		ptr++
		goto dispatch

	case opAnyAll:
		if ptr >= end {
			goto failure
		}
		ptr++
		goto dispatch

	case opIn:
		// <IN> <skip> <set>
		if ptr >= end || !charset(code, pc+1, uint32(str[ptr])) {
			goto failure
		}
		pc += int(code[pc])
		ptr++
		goto dispatch

	case opLiteralIgnore:
		if ptr >= end || lowerASCII(uint32(str[ptr])) != code[pc] {
			goto failure
		}
		pc++
		ptr++
		goto dispatch

	case opLiteralUniIgnore:
		if ptr >= end || lowerUnicode(uint32(str[ptr])) != code[pc] {
			goto failure
		}
		pc++
		ptr++
		goto dispatch

	case opLiteralLocIgnore:
		if ptr >= end || !charLocIgnore(code[pc], uint32(str[ptr])) {
			goto failure
		}
		pc++
		ptr++
		goto dispatch

	case opNotLiteralIgnore:
		if ptr >= end || lowerASCII(uint32(str[ptr])) == code[pc] {
			goto failure
		}
		pc++
		ptr++
		goto dispatch

	case opNotLiteralUniIgnore:
		if ptr >= end || lowerUnicode(uint32(str[ptr])) == code[pc] {
			goto failure
		}
		pc++
		ptr++
		goto dispatch

	case opNotLiteralLocIgnore:
		if ptr >= end || charLocIgnore(code[pc], uint32(str[ptr])) {
			goto failure
		}
		pc++
		ptr++
		goto dispatch

	case opInIgnore:
		if ptr >= end || !charset(code, pc+1, lowerASCII(uint32(str[ptr]))) {
			goto failure
		}
		pc += int(code[pc])
		ptr++
		goto dispatch

	case opInUniIgnore:
		if ptr >= end || !charset(code, pc+1, lowerUnicode(uint32(str[ptr]))) {
			goto failure
		}
		pc += int(code[pc])
		ptr++
		goto dispatch

	case opInLocIgnore:
		if ptr >= end || !charsetLocIgnore(code, pc+1, uint32(str[ptr])) {
			goto failure
		}
		pc += int(code[pc])
		ptr++
		goto dispatch

	case opJump, opInfo:
		pc += int(code[pc])
		goto dispatch

	case opBranch:
		// <BRANCH> <0=skip> code <JUMP> ... <NULL>
		lastmarkSave()
		if s.repeat != nil {
			if err := s.markPush(ctx().lastmark); err != nil {
				return 0, err
			}
		}
		goto branchTry

	case opRepeatOne:
		// <REPEAT_ONE> <skip> <1=min> <2=max> item <SUCCESS> tail
		if int(code[pc+1]) > end-ptr {
			goto failure
		}
		s.Ptr = ptr
		i, err := s.count(code, pc+3, int(code[pc+2]))
		if err != nil {
			return 0, err
		}
		ctx().count = i
		ptr += i
		if i < int(code[pc+1]) {
			goto failure
		}
		if code[pc+int(code[pc])] == opSuccess && ptr == s.End && !(ctx().toplevel && s.MustAdvance && ptr == s.Start) {
			s.Ptr = ptr
			goto success
		}
		lastmarkSave()
		if s.repeat != nil {
			if err := s.markPush(ctx().lastmark); err != nil {
				return 0, err
			}
		}
		if code[pc+int(code[pc])] == opLiteral {
			ctx().chr = code[pc+int(code[pc])+1]
			goto repeatOneLiteral
		}
		goto repeatOneGeneral

	case opMinRepeatOne:
		// <MIN_REPEAT_ONE> <skip> <1=min> <2=max> item <SUCCESS> tail
		if int(code[pc+1]) > end-ptr {
			goto failure
		}
		s.Ptr = ptr
		if code[pc+1] == 0 {
			ctx().count = 0
		} else {
			i, err := s.count(code, pc+3, int(code[pc+1]))
			if err != nil {
				return 0, err
			}
			if i < int(code[pc+1]) {
				goto failure
			}
			ctx().count = i
			ptr += i
		}
		if code[pc+int(code[pc])] == opSuccess && !(ctx().toplevel && (s.MatchAll && ptr != s.End || s.MustAdvance && ptr == s.Start)) {
			s.Ptr = ptr
			goto success
		}
		lastmarkSave()
		if s.repeat != nil {
			if err := s.markPush(ctx().lastmark); err != nil {
				return 0, err
			}
		}
		goto minRepeatOneTry

	case opPossessiveRepeatOne:
		// <POSSESSIVE_REPEAT_ONE> <skip> <1=min> <2=max> item <SUCCESS> tail
		if ptr+int(code[pc+1]) > end {
			goto failure
		}
		s.Ptr = ptr
		i, err := s.count(code, pc+3, int(code[pc+2]))
		if err != nil {
			return 0, err
		}
		ctx().count = i
		ptr += i
		if i < int(code[pc+1]) {
			goto failure
		}
		pc += int(code[pc])
		if code[pc] == opSuccess && ptr == s.End && !(ctx().toplevel && s.MustAdvance && ptr == s.Start) {
			s.Ptr = ptr
			goto success
		}
		goto dispatch

	case opRepeat:
		// <REPEAT> <skip> <1=min> <2=max> <3=repeat_index> item <UNTIL> tail
		ctx().rep = &repeat{count: -1, pc: pc, prev: s.repeat, lastPtr: -1}
		s.repeat = ctx().rep
		s.Ptr = ptr
		if err := call(jumpRepeat, pc+int(code[pc]), ctx().toplevel); err != nil {
			return 0, err
		}
		goto entrance

	case opMaxUntil:
		// <REPEAT> <skip> <1=min> <2=max> item <MAX_UNTIL> tail
		ctx().rep = s.repeat
		if ctx().rep == nil {
			return 0, ErrIllegal
		}
		s.Ptr = ptr
		rep = ctx().rep
		ctx().count = rep.count + 1
		if ctx().count < int(code[rep.pc+1]) {
			rep.count = ctx().count
			if err := call(jumpMaxUntil1, rep.pc+3, ctx().toplevel); err != nil {
				return 0, err
			}
			goto entrance
		}
		if (ctx().count < int(code[rep.pc+2]) || code[rep.pc+2] == MaxRepeat) && s.Ptr != rep.lastPtr {
			rep.count = ctx().count
			lastmarkSave()
			if err := s.markPush(ctx().lastmark); err != nil {
				return 0, err
			}
			if err := s.push(rep.lastPtr); err != nil {
				return 0, err
			}
			rep.lastPtr = s.Ptr
			if err := call(jumpMaxUntil2, rep.pc+3, ctx().toplevel); err != nil {
				return 0, err
			}
			goto entrance
		}
		goto maxUntilTail

	case opMinUntil:
		// <REPEAT> <skip> <1=min> <2=max> item <MIN_UNTIL> tail
		ctx().rep = s.repeat
		if ctx().rep == nil {
			return 0, ErrIllegal
		}
		s.Ptr = ptr
		rep = ctx().rep
		ctx().count = rep.count + 1
		if ctx().count < int(code[rep.pc+1]) {
			rep.count = ctx().count
			if err := call(jumpMinUntil1, rep.pc+3, ctx().toplevel); err != nil {
				return 0, err
			}
			goto entrance
		}
		// See if the tail matches.
		s.repeat = rep.prev
		lastmarkSave()
		if s.repeat != nil {
			if err := s.markPush(ctx().lastmark); err != nil {
				return 0, err
			}
		}
		if err := call(jumpMinUntil2, pc, ctx().toplevel); err != nil {
			return 0, err
		}
		goto entrance

	case opPossessiveRepeat:
		// <POSSESSIVE_REPEAT> <skip> <1=min> <2=max> pattern <SUCCESS> tail
		s.Ptr = ptr
		ctx().rep = &repeat{count: -1, pc: -1, prev: s.repeat, lastPtr: -1}
		s.repeat = ctx().rep
		ctx().count = 0
		goto possMin

	case opAtomicGroup:
		// <ATOMIC_GROUP> <skip> pattern <SUCCESS> tail
		s.Ptr = ptr
		if err := call(jumpAtomicGroup, pc+1, false); err != nil {
			return 0, err
		}
		goto entrance

	case opGroupref, opGrouprefIgnore, opGrouprefUniIgnore, opGrouprefLocIgnore:
		i = int(code[pc]) * 2
		if i >= s.LastMark {
			goto failure
		}
		p, e = s.Mark[i], s.Mark[i+1]
		if p < 0 || e < 0 || e < p {
			goto failure
		}
		for ; p < e; p++ {
			if ptr >= end {
				goto failure
			}
			a, b := uint32(str[ptr]), uint32(str[p])
			switch op {
			case opGrouprefIgnore:
				a, b = lowerASCII(a), lowerASCII(b)
			case opGrouprefUniIgnore:
				a, b = lowerUnicode(a), lowerUnicode(b)
			case opGrouprefLocIgnore:
				a, b = lowerLocale(a), lowerLocale(b)
			}
			if a != b {
				goto failure
			}
			ptr++
		}
		pc++
		goto dispatch

	case opGrouprefExists:
		// <GROUPREF_EXISTS> <group> <skip> codeyes <JUMP> codeno ...
		i = int(code[pc]) * 2
		if i >= s.LastMark {
			pc += int(code[pc+1])
			goto dispatch
		}
		if p, e = s.Mark[i], s.Mark[i+1]; p < 0 || e < 0 || e < p {
			pc += int(code[pc+1])
			goto dispatch
		}
		pc += 2
		goto dispatch

	case opAssert:
		// <ASSERT> <skip> <back> <pattern>
		if ptr < int(code[pc+1]) {
			goto failure
		}
		s.Ptr = ptr - int(code[pc+1])
		if err := call(jumpAssert, pc+2, false); err != nil {
			return 0, err
		}
		goto entrance

	case opAssertNot:
		// <ASSERT_NOT> <skip> <back> <pattern>
		if ptr >= int(code[pc+1]) {
			s.Ptr = ptr - int(code[pc+1])
			lastmarkSave()
			if s.repeat != nil {
				if err := s.markPush(ctx().lastmark); err != nil {
					return 0, err
				}
			}
			if err := call(jumpAssertNot, pc+2, false); err != nil {
				return 0, err
			}
			goto entrance
		}
		pc += int(code[pc])
		goto dispatch

	case opFailure:
		goto failure
	}
	return 0, ErrIllegal

branchTry:
	// Try each alternative from pc; a literal or set at its start skips it at once.
	for ; code[pc] != 0; pc += int(code[pc]) {
		if code[pc+1] == opLiteral && (ptr >= end || uint32(str[ptr]) != code[pc+2]) {
			continue
		}
		if code[pc+1] == opIn && (ptr >= end || !charset(code, pc+3, uint32(str[ptr]))) {
			continue
		}
		s.Ptr = ptr
		if err := call(jumpBranch, pc+1, ctx().toplevel); err != nil {
			return 0, err
		}
		goto entrance
	}
	if s.repeat != nil {
		s.markDiscard(ctx().lastmark)
	}
	goto failure

repeatOneLiteral:
	// The tail starts with a literal: skip the positions where it cannot match.
	for ctx().count >= int(code[pc+1]) && (ptr >= end || uint32(str[ptr]) != ctx().chr) {
		ptr--
		ctx().count--
	}
	if ctx().count < int(code[pc+1]) {
		if s.repeat != nil {
			s.markDiscard(ctx().lastmark)
		}
		goto failure
	}
	s.Ptr = ptr
	if err := call(jumpRepeatOne1, pc+int(code[pc]), ctx().toplevel); err != nil {
		return 0, err
	}
	goto entrance

repeatOneGeneral:
	if ctx().count < int(code[pc+1]) {
		if s.repeat != nil {
			s.markDiscard(ctx().lastmark)
		}
		goto failure
	}
	s.Ptr = ptr
	if err := call(jumpRepeatOne2, pc+int(code[pc]), ctx().toplevel); err != nil {
		return 0, err
	}
	goto entrance

minRepeatOneTry:
	if code[pc+2] == MaxRepeat || ctx().count <= int(code[pc+2]) {
		s.Ptr = ptr
		if err := call(jumpMinRepeatOne, pc+int(code[pc]), ctx().toplevel); err != nil {
			return 0, err
		}
		goto entrance
	}
	if s.repeat != nil {
		s.markDiscard(ctx().lastmark)
	}
	goto failure

maxUntilTail:
	// Cannot match more repeated items here: make sure the tail matches.
	s.repeat = ctx().rep.prev
	if err := call(jumpMaxUntil3, pc, ctx().toplevel); err != nil {
		return 0, err
	}
	goto entrance

possMin:
	// Check for the minimum required matches.
	if ctx().count < int(code[pc+1]) {
		if err := call(jumpPossRepeat1, pc+3, false); err != nil {
			return 0, err
		}
		goto entrance
	}
	// ptr -1 so the loop is entered once.
	ptr = -1
	goto possMore

possMore:
	if (ctx().count < int(code[pc+2]) || code[pc+2] == MaxRepeat) && s.Ptr != ptr {
		lastmarkSave()
		if err := s.markPush(ctx().lastmark); err != nil {
			return 0, err
		}
		ptr = s.Ptr
		if err := call(jumpPossRepeat2, pc+3, false); err != nil {
			return 0, err
		}
		goto entrance
	}
	goto possDone

possDone:
	s.repeat = ctx().rep.prev
	pc += int(code[pc]) + 1
	ptr = s.Ptr
	goto dispatch

success:
	ret = 1
	goto exit

failure:
	ret = 0

exit:
	{
		jump := s.ctxs[ci].jump
		s.ctxs = s.ctxs[:ci]
		if ci == base {
			return ret, nil
		}
		ci--
		pc, ptr = s.ctxs[ci].pc, s.ctxs[ci].ptr
		switch jump {
		case jumpBranch:
			if ret != 0 {
				if s.repeat != nil {
					s.markDiscard(ctx().lastmark)
				}
				goto success
			}
			if s.repeat != nil {
				s.markPop(ctx().lastmark, false)
			}
			lastmarkRestore()
			pc += int(code[pc])
			goto branchTry
		case jumpRepeatOne1:
			if ret != 0 {
				if s.repeat != nil {
					s.markDiscard(ctx().lastmark)
				}
				goto success
			}
			if s.repeat != nil {
				s.markPop(ctx().lastmark, false)
			}
			lastmarkRestore()
			ptr--
			ctx().count--
			goto repeatOneLiteral
		case jumpRepeatOne2:
			if ret != 0 {
				if s.repeat != nil {
					s.markDiscard(ctx().lastmark)
				}
				goto success
			}
			if s.repeat != nil {
				s.markPop(ctx().lastmark, false)
			}
			lastmarkRestore()
			ptr--
			ctx().count--
			goto repeatOneGeneral
		case jumpMinRepeatOne:
			if ret != 0 {
				if s.repeat != nil {
					s.markDiscard(ctx().lastmark)
				}
				goto success
			}
			if s.repeat != nil {
				s.markPop(ctx().lastmark, false)
			}
			lastmarkRestore()
			s.Ptr = ptr
			i, err := s.count(code, pc+3, 1)
			if err != nil {
				return 0, err
			}
			if i == 0 {
				if s.repeat != nil {
					s.markDiscard(ctx().lastmark)
				}
				goto failure
			}
			ptr++
			ctx().count++
			goto minRepeatOneTry
		case jumpRepeat:
			s.repeat = ctx().rep.prev
			if ret != 0 {
				goto success
			}
			goto failure
		case jumpMaxUntil1:
			if ret != 0 {
				goto success
			}
			rep = ctx().rep
			rep.count = ctx().count - 1
			s.Ptr = ptr
			goto failure
		case jumpMaxUntil2:
			rep = ctx().rep
			rep.lastPtr = s.data[len(s.data)-1]
			s.data = s.data[:len(s.data)-1]
			if ret != 0 {
				s.markDiscard(ctx().lastmark)
				goto success
			}
			s.markPop(ctx().lastmark, true)
			lastmarkRestore()
			rep.count = ctx().count - 1
			s.Ptr = ptr
			goto maxUntilTail
		case jumpMaxUntil3:
			s.repeat = ctx().rep // restore repeat before return
			if ret != 0 {
				goto success
			}
			s.Ptr = ptr
			goto failure
		case jumpMinUntil1:
			if ret != 0 {
				goto success
			}
			rep = ctx().rep
			rep.count = ctx().count - 1
			s.Ptr = ptr
			goto failure
		case jumpMinUntil2:
			repeatOfTail = s.repeat
			s.repeat = ctx().rep // restore repeat before return
			if ret != 0 {
				if repeatOfTail != nil {
					s.markDiscard(ctx().lastmark)
				}
				goto success
			}
			if repeatOfTail != nil {
				s.markPop(ctx().lastmark, true)
			}
			lastmarkRestore()
			s.Ptr = ptr
			rep = ctx().rep
			if ctx().count >= int(code[rep.pc+2]) && code[rep.pc+2] != MaxRepeat || s.Ptr == rep.lastPtr {
				goto failure
			}
			rep.count = ctx().count
			if err := s.push(rep.lastPtr); err != nil {
				return 0, err
			}
			rep.lastPtr = s.Ptr
			if err := call(jumpMinUntil3, rep.pc+3, ctx().toplevel); err != nil {
				return 0, err
			}
			goto entrance
		case jumpMinUntil3:
			rep = ctx().rep
			rep.lastPtr = s.data[len(s.data)-1]
			s.data = s.data[:len(s.data)-1]
			if ret != 0 {
				goto success
			}
			rep.count = ctx().count - 1
			s.Ptr = ptr
			goto failure
		case jumpPossRepeat1:
			if ret != 0 {
				ctx().count++
				goto possMin
			}
			s.Ptr = ptr
			s.repeat = ctx().rep.prev
			goto failure
		case jumpPossRepeat2:
			if ret != 0 {
				s.markDiscard(ctx().lastmark)
				ctx().count++
				goto possMore
			}
			s.markPop(ctx().lastmark, true)
			lastmarkRestore()
			s.Ptr = ptr
			goto possDone
		case jumpAtomicGroup:
			if ret == 0 {
				s.Ptr = ptr
				goto failure
			}
			pc += int(code[pc])
			ptr = s.Ptr
			goto dispatch
		case jumpAssert:
			if ret == 0 {
				goto failure
			}
			pc += int(code[pc])
			goto dispatch
		case jumpAssertNot:
			if ret != 0 {
				if s.repeat != nil {
					s.markDiscard(ctx().lastmark)
				}
				goto failure
			}
			if s.repeat != nil {
				s.markPop(ctx().lastmark, true)
			}
			lastmarkRestore()
			pc += int(code[pc])
			goto dispatch
		}
	}
	return 0, ErrIllegal
}

// Search finds the first match in the slice (SRE(search)): 1 found, with Start where it starts.
func (s *State[T]) Search(code []uint32) (int, error) {
	ptr, end := s.Start, s.End
	str := s.Str
	pc := 0
	var prefixLen, prefixSkip, prefix, overlap, set int
	set = -1
	flags := uint32(0)
	if ptr > end {
		return 0, nil
	}
	if code[0] == opInfo {
		// <INFO> <1=skip> <2=flags> <3=min> <4=max> <5=prefix info>
		flags = code[2]
		if code[3] != 0 && end-ptr < int(code[3]) {
			return 0, nil
		}
		if code[3] > 1 {
			end -= int(code[3]) - 1
			if end <= ptr {
				end = ptr
			}
		}
		if flags&infoPrefix != 0 {
			// <length> <skip> <prefix data> <overlap data>
			prefixLen, prefixSkip = int(code[5]), int(code[6])
			prefix = 7
			overlap = prefix + prefixLen - 1
		} else if flags&infoCharset != 0 {
			set = 5
		}
		pc = 1 + int(code[1])
	}
	if prefixLen == 1 {
		c := code[prefix]
		if !fits[T](c) {
			return 0, nil
		}
		end = s.End
		s.MustAdvance = false
		for ptr < end {
			for uint32(str[ptr]) != c {
				if ptr++; ptr >= end {
					return 0, nil
				}
			}
			s.Start, s.Ptr = ptr, ptr+prefixSkip
			if flags&infoLiteral != 0 {
				return 1, nil
			}
			st, err := s.match(code, pc+2*prefixSkip, false)
			if st != 0 || err != nil {
				return st, err
			}
			ptr++
			s.LastMark, s.LastIndex = -1, -1
		}
		return 0, nil
	}
	if prefixLen > 1 {
		end = s.End
		if prefixLen > end-ptr {
			return 0, nil
		}
		for k := 0; k < prefixLen; k++ {
			if !fits[T](code[prefix+k]) {
				return 0, nil
			}
		}
		for ptr < end {
			c := code[prefix]
			for {
				x := uint32(str[ptr])
				ptr++
				if x == c {
					break
				}
				if ptr >= end {
					return 0, nil
				}
			}
			if ptr >= end {
				return 0, nil
			}
			i := 1
			s.MustAdvance = false
			for {
				if uint32(str[ptr]) == code[prefix+i] {
					if i++; i != prefixLen {
						if ptr++; ptr >= end {
							return 0, nil
						}
						continue
					}
					// A potential match.
					s.Start, s.Ptr = ptr-(prefixLen-1), ptr-(prefixLen-prefixSkip-1)
					if flags&infoLiteral != 0 {
						return 1, nil
					}
					st, err := s.match(code, pc+2*prefixSkip, false)
					if st != 0 || err != nil {
						return st, err
					}
					if ptr++; ptr >= end {
						return 0, nil
					}
					s.LastMark, s.LastIndex = -1, -1
				}
				i = int(code[overlap+i])
				if i == 0 {
					break
				}
			}
		}
		return 0, nil
	}
	if set >= 0 {
		end = s.End
		s.MustAdvance = false
		for {
			for ptr < end && !charset(code, set, uint32(str[ptr])) {
				ptr++
			}
			if ptr >= end {
				return 0, nil
			}
			s.Start, s.Ptr = ptr, ptr
			st, err := s.match(code, pc, false)
			if st != 0 || err != nil {
				return st, err
			}
			ptr++
			s.LastMark, s.LastIndex = -1, -1
		}
	}
	s.Start, s.Ptr = ptr, ptr
	st, err := s.match(code, pc, true)
	s.MustAdvance = false
	if err != nil {
		return 0, err
	}
	if st == 0 && code[pc] == opAt && (code[pc+1] == atBeginning || code[pc+1] == atBeginningString) {
		s.Start, s.Ptr = end, end
		return 0, nil
	}
	for st == 0 && ptr < end {
		ptr++
		s.LastMark, s.LastIndex = -1, -1
		s.Start, s.Ptr = ptr, ptr
		if st, err = s.match(code, pc, false); err != nil {
			return 0, err
		}
	}
	return st, nil
}
