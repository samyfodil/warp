// Package liveness is backward register liveness over a function's bytecode: which registers an
// instruction is the last to touch, for an interpreter that counts references (TempDeaths).
//
// instrEffects is a whitelist: an opcode it does not know makes the analysis refuse the function,
// never report less live than reality.
package liveness

import "github.com/samyfodil/warp/internal/bytecode"

// regSet is a bitset over a function's registers.
type regSet []uint64

func newRegSet(n int) regSet       { return make(regSet, (n+63)/64) }
func (s regSet) has(r uint16) bool { return s[int(r)/64]&(1<<(uint(r)%64)) != 0 }
func (s regSet) add(r uint16)      { s[int(r)/64] |= 1 << (uint(r) % 64) }

// orDiff sets s |= (o &^ mask) and reports whether s changed.
func (s regSet) orDiff(o, mask regSet) bool {
	changed := false
	for i := range s {
		nv := s[i] | (o[i] &^ mask[i])
		if nv != s[i] {
			s[i] = nv
			changed = true
		}
	}
	return changed
}

func (s regSet) or(o regSet) bool {
	changed := false
	for i := range s {
		if nv := s[i] | o[i]; nv != s[i] {
			s[i] = nv
			changed = true
		}
	}
	return changed
}

// instrEffects reports the registers instruction (op, a, b, c) reads and writes, via the two
// callbacks. It returns false for an opcode it does not model; the caller must then treat the
// whole function conservatively. "Writes" means the REGISTER is redefined; an op that mutates the
// object a register points at (OpSetProp on R[A]) READS the register.
func instrEffects(art *bytecode.Artifact, op bytecode.Op, a, b, c uint16, read func(uint16), write func(uint16)) bool {
	switch op {
	case bytecode.OpPyAdd, bytecode.OpPySub, bytecode.OpPyMul, bytecode.OpPyTrueDiv, bytecode.OpPyFloorDiv, bytecode.OpPyMod,
		bytecode.OpPyLt, bytecode.OpPyLe, bytecode.OpPyGt, bytecode.OpPyGe, bytecode.OpPyEq, bytecode.OpPyNe,
		bytecode.OpPyInPlaceAdd, bytecode.OpPyInPlaceSub, bytecode.OpPyInPlaceMul, bytecode.OpPyInPlaceTrueDiv,
		bytecode.OpPyInPlaceFloorDiv, bytecode.OpPyInPlaceMod,
		bytecode.OpPyLShift, bytecode.OpPyRShift, bytecode.OpPyAnd, bytecode.OpPyOr, bytecode.OpPyXor,
		bytecode.OpPyInPlaceLShift, bytecode.OpPyInPlaceRShift, bytecode.OpPyInPlaceAnd, bytecode.OpPyInPlaceOr, bytecode.OpPyInPlaceXor:
		read(b)
		read(c)
		write(a)
	case bytecode.OpPyNeg, bytecode.OpPyPos, bytecode.OpPyNot, bytecode.OpPyGetIter:
		read(b)
		write(a)
	case bytecode.OpPyGetGlobal: // B is a name
		write(a)
	case bytecode.OpPyCheckBound: // B is a name
		read(a)
	case bytecode.OpPyJumpIfTrue, bytecode.OpPyJumpIfFalse: // A is the target
		read(b)
	case bytecode.OpPySpecCheck: // A is the target
		read(b)
		read(c)
	case bytecode.OpPySpecKind: // A is the target, C a kind
		read(b)
	case bytecode.OpPyRebase:
		read(a)
		write(a + b)
	case bytecode.OpPyRangeGuard: // A is the target
		read(b)
		read(b + 1)
		read(b + 2)
	case bytecode.OpPyForIter:
		// A is the target. C is written only when the iterator yields; not modeling the write
		// over-approximates liveness, and keeps C live where the loop ends with it unchanged.
		read(b)
	case bytecode.OpPyCall, bytecode.OpPyCallMethod:
		for r := b; r <= b+c; r++ {
			read(r)
		}
		write(a)
	case bytecode.OpPyBuildList, bytecode.OpPyBuildTuple, bytecode.OpPyBuildDict:
		n := c
		if op == bytecode.OpPyBuildDict {
			n *= 2
		}
		for r := b; r < b+n; r++ {
			read(r)
		}
		write(a)
	case bytecode.OpPyGetAttr, bytecode.OpPyLoadMethod: // C is a name
		read(b)
		write(a)
		if op == bytecode.OpPyLoadMethod {
			write(a + 1)
		}
	case bytecode.OpPyGetItem, bytecode.OpPyContains, bytecode.OpPyIs:
		read(b)
		read(c)
		write(a)
	case bytecode.OpPySetAttr: // B is a name
		read(a)
		read(c)
	case bytecode.OpPyDelAttr: // B is a name
		read(a)
	case bytecode.OpPySetItem:
		read(a)
		read(b)
		read(c)
	case bytecode.OpPyDelItem, bytecode.OpPyListAppend:
		read(a)
		read(b)
	// The rest of the Python opcode set, as the interpreter runs each (py/runtime exec).
	case bytecode.OpPyPow, bytecode.OpPyMatMul, bytecode.OpPyInPlacePow, bytecode.OpPyInPlaceMatMul,
		bytecode.OpPyExcMatch, // A = whether R[B] matches the class R[C]
		bytecode.OpPyMatchMap: // R[C] the keys tuple, R[C+1] whether to keep the rest; read below
		read(b)
		read(c)
		if op == bytecode.OpPyMatchMap {
			read(c + 1)
		}
		write(a)
	case bytecode.OpPyInvert, bytecode.OpPyClassGet, // C is a name
		bytecode.OpPyImportFrom, // C is a name
		bytecode.OpPyToTuple, bytecode.OpPyAwaitable, bytecode.OpPyGetAIter, bytecode.OpPyGetANext,
		bytecode.OpPyMatchSeq, // C is the pattern's shape
		bytecode.OpPyAWithExit:
		read(b)
		write(a)
	case bytecode.OpPySetGlobal: // A is a name, C a flag
		read(b)
	case bytecode.OpPyDelGlobal, bytecode.OpPySetupAnnotations: // A is a name
	case bytecode.OpPyImport, // B is a name
		bytecode.OpPyClassNS, bytecode.OpPyLoadConstW: // B, C the constant's index
		write(a)
	case bytecode.OpPyClassDeref: // B an upvalue index, C a name; the closure register is the frame's
		write(a)
	case bytecode.OpPyUnpack: // R[A..A+C) the items of R[B]
		read(b)
		for i := uint16(0); i < c; i++ {
			write(a + i)
		}
	case bytecode.OpPyUnpackEx: // R[A] the source, then C items, a list, B items over R[A..A+C+1+B)
		read(a)
		for i := uint16(0); i <= c+b; i++ {
			write(a + i)
		}
	case bytecode.OpPyGetSlice: // R[A] = R[B][R[C]:R[C+1]:R[C+2]]
		read(b)
		read(c)
		read(c + 1)
		read(c + 2)
		write(a)
	case bytecode.OpPySetSlice: // R[A][R[B]:R[B+1]:R[B+2]] = R[C]
		read(a)
		read(b)
		read(b + 1)
		read(b + 2)
		read(c)
	case bytecode.OpPyDelSlice:
		read(a)
		read(b)
		read(b + 1)
		read(b + 2)
	case bytecode.OpPyBuildSet: // R[B..B+n), n the low 15 bits of C
		for i := uint16(0); i < c&^0x8000; i++ {
			read(b + i)
		}
		write(a)
	case bytecode.OpPyBuildString: // R[B..B+C)
		for i := uint16(0); i < c; i++ {
			read(b + i)
		}
		write(a)
	case bytecode.OpPyBuildSlice, bytecode.OpPyCallEx: // R[B], R[B+1], R[B+2]
		read(b)
		read(b + 1)
		read(b + 2)
		write(a)
	case bytecode.OpPyMatchClass: // the subject, the class, the count, the keyword names: R[B..B+4)
		read(b)
		read(b + 1)
		read(b + 2)
		read(b + 3)
		write(a)
	case bytecode.OpPyNamespace: // C pairs of key and value over R[B..B+2C)
		for i := uint16(0); i < 2*c; i++ {
			read(b + i)
		}
		write(a)
	case bytecode.OpPyMakeClass: // the body, the name, the bases, and with C=1 the keywords: R[B..)
		read(b)
		read(b + 1)
		read(b + 2)
		if c == 1 {
			read(b + 3)
		}
		write(a)
	case bytecode.OpPyCallKw: // the callee R[B], npos arguments, nkw values and nkw names after it
		npos, nkw := c&0xFF, c>>8&0x7F
		for r := b; r <= b+npos+2*nkw; r++ {
			read(r)
		}
		write(a)
	case bytecode.OpPySuper: // the function, and with C the object and the class: R[B..B+3)
		read(b)
		read(b + 1)
		read(b + 2)
		write(a)
	case bytecode.OpPySuperMethod: // R[B..B+3) as OpPySuper's, C a name
		read(b)
		read(b + 1)
		read(b + 2)
		write(a)
		write(a + 1)
	case bytecode.OpPyFormat: // R[B] converted by C's low bits, formatted by R[B+1] when C&4
		read(b)
		if c&4 != 0 {
			read(b + 1)
		}
		write(a)
	case bytecode.OpPyIntrinsic: // C names it; its arguments are R[B..B+argc)
		if int(c) >= len(bytecode.PyIntrinsics) {
			return false
		}
		for i := 0; i < bytecode.PyIntrinsics[c].Argc; i++ {
			read(b + uint16(i))
		}
		write(a)
	case bytecode.OpPySetAdd, bytecode.OpPyListExtend, bytecode.OpPySetUpdate, bytecode.OpPyDictUpdate,
		bytecode.OpPyWithExc, // R[A] the exit, R[B] the exception
		bytecode.OpPyRaise:   // R[A] the exception, R[B] its cause; C a flag
		read(a)
		read(b)
	case bytecode.OpPyDictMerge: // R[A] the dict, R[B] the mapping; R[A-2] the callee, for the message
		read(a)
		read(b)
		if a >= 2 {
			read(a - 2)
		}
	case bytecode.OpPyAssertFail: // with B=1, R[A] is the message
		if b == 1 {
			read(a)
		}
	case bytecode.OpPyWithExit, bytecode.OpPyImportStar:
		read(a)
	case bytecode.OpPyReraise: // R[A] whether to suppress, R[B] the exception
		read(a)
		read(b)
	case bytecode.OpPyWithEnter, bytecode.OpPyAWithEnter: // R[C] the bound exit, R[A] what enter returns
		read(b)
		write(c)
		write(a)
	case bytecode.OpPyAWithExc: // R[B] the exit, R[C] the exception
		read(b)
		read(c)
		write(a)
	case bytecode.OpPyYield: // R[B] the value; R[A] is the sent value, written on resume
		read(b)
		write(a)
	case bytecode.OpPyYieldFrom: // R[B] the delegate, R[A] what is sent in and what it returns
		read(a)
		read(b)
		write(a)
	case bytecode.OpConcatTemplate:
		// Untagged template: reads the N ToString'd substitutions R[c..c+N), writes R[a].
		// N == len(SegConsts)-1 lives in the site (B indexes art.Concats), so the read set needs the
		// artifact.
		for i := 0; i < len(art.Concats[b].SegConsts)-1; i++ {
			read(c + uint16(i))
		}
		write(a)
	case bytecode.OpNop, bytecode.OpJump, bytecode.OpThrowTypeError, bytecode.OpThrowReferenceError:
		// no register operands (targets / message constants only)
	case bytecode.OpPushHandler, bytecode.OpPopHandler:
		// No native register effects: the catch/finally bind registers (B / B+1) are written by
		// the RUNTIME at delivery. Not modeling that write only over-approximates liveness above
		// the push, never under.
	case bytecode.OpLoadConst, bytecode.OpLoadWideConst, bytecode.OpLoadUndef, bytecode.OpLoadHole, bytecode.OpLoadSmallInt,
		bytecode.OpLoadTDZ, bytecode.OpMakeFunc, bytecode.OpNewObject, bytecode.OpLoadThis,
		bytecode.OpLoadFuncObj, bytecode.OpGetGlobal, bytecode.OpGetGlobalLex,
		bytecode.OpGetUpval, bytecode.OpLoadUpvalBox, // B is an upvalue index, not a register
		bytecode.OpLoadClosureCtx, bytecode.OpLoadUpvals,
		bytecode.OpNewRegExp,       // B/C are the pattern/flags string constants, not registers
		bytecode.OpFreshPrivateKey, // B is a name constant
		bytecode.OpArrayChainInert,
		// OpNewArrayRes's B is a slot count, not a register.
		bytecode.OpNewArrayRes,
		bytecode.OpImportMeta: // the running module's meta object; no operands besides the destination
		write(a)
	case bytecode.OpMov, bytecode.OpNeg, bytecode.OpNot, bytecode.OpBitNot, bytecode.OpToNum,
		bytecode.OpTypeof, bytecode.OpToNumeric, bytecode.OpToString, bytecode.OpToStringLength,
		bytecode.OpStrCallLen,  // A=dst B=x; C is the "String" name const, not a register
		bytecode.OpStrCall,     // A=dst B=x; C is the "String" name const, not a register
		bytecode.OpNumCall,     // A=dst B=x; C is the "Number" name const, not a register
		bytecode.OpTypeofIs,    // A=dst B=x; C is the type-name string const, not a register
		bytecode.OpNullishTest, // A=dst B=x; C is an immediate kind-bitmask, not a register
		bytecode.OpToObject,
		bytecode.OpToPropertyKey, bytecode.OpInc, bytecode.OpGetBox, bytecode.OpEnumKeys,
		bytecode.OpNewCtx, bytecode.OpGetCtx, // C is a slot count / slot index
		bytecode.OpCopyCtx, bytecode.OpCtxParent,
		bytecode.OpIterInit,
		bytecode.OpForOfFastGuard,   // A=dst B=src; reads src, writes the eligibility bool
		bytecode.OpForOfMapGuard,    // A=dst B=src
		bytecode.OpArrayMethodGuard, // A=dst B=recv; C is a method id, not a register
		bytecode.OpFuncIs,           // A=dst B=fn; C is a FuncProto index
		bytecode.OpClosureUpvalBox,  // A=dst B=fn; C is an upvalue index
		bytecode.OpIntrinsicIs,      // A=dst B=v; C is a push-table slot
		bytecode.OpArrayPlainLen,    // A=dst B=arr
		bytecode.OpArrayLen,         // A=dst B=arr
		bytecode.OpArrayCreate:      // A=dst B=len
		read(b)
		write(a)
	case bytecode.OpAdd, bytecode.OpSub, bytecode.OpMul, bytecode.OpDiv, bytecode.OpMod, bytecode.OpPow,
		bytecode.OpBitAnd, bytecode.OpBitOr, bytecode.OpBitXor, bytecode.OpShl, bytecode.OpShr, bytecode.OpUShr,
		bytecode.OpEq, bytecode.OpNeq, bytecode.OpStrictEq, bytecode.OpStrictNeq,
		bytecode.OpLt, bytecode.OpLte, bytecode.OpGt, bytecode.OpGte,
		bytecode.OpInstanceof, bytecode.OpIn, bytecode.OpArrayHas, bytecode.OpArrayNumGet, bytecode.OpGetIndex, bytecode.OpCtorResult,
		bytecode.OpAddStrLength,                      // R[A] = length-of(R[B] + R[C])
		bytecode.OpGetPrivate, bytecode.OpHasPrivate, // C is the key REGISTER (per-evaluation keys)
		bytecode.OpGetPrivateMethod, bytecode.OpHasPrivateMethod,
		bytecode.OpMapIterNext: // A=dst B=map C=from (A may be C)
		read(b)
		read(c)
		write(a)
	case bytecode.OpMapEntryKV: // A,A+1=key,value B=map C=next
		read(b)
		read(c)
		write(a)
		write(a + 1)
	case bytecode.OpSuperGet:
		// A=dst, C=computed. B is the key REGISTER only when computed; otherwise it is a name
		// constant index. `this` and the running function object are frame METADATA, not registers,
		// so they are neither read nor written here (SvcSuperGet reads them through HdrCurrent).
		if c == 1 {
			read(b)
		}
		write(a)
	case bytecode.OpGetProp, bytecode.OpDeleteProp: // C / B+C carry a name constant
		read(b)
		write(a)
	case bytecode.OpDeleteIndex:
		read(b)
		read(c)
		write(a)
	case bytecode.OpSetGlobal, bytecode.OpSetGlobalLex, // A=name const, B=src
		bytecode.OpSetUpval: // A=upvalue index, B=src
		read(b)
	case bytecode.OpSetProp, bytecode.OpDefineProp, bytecode.OpDefineMethod,
		bytecode.OpDefineGetter, bytecode.OpDefineSetter, bytecode.OpClearEnum: // B=name const
		read(a)
		if op != bytecode.OpClearEnum {
			read(c)
		}
	case bytecode.OpSetIndex, bytecode.OpDefineIndex, bytecode.OpDefineGetterIndex, bytecode.OpDefineSetterIndex,
		bytecode.OpSetPrivate, bytecode.OpAddPrivate, bytecode.OpSetPrivateMethod: // B is the key REGISTER
		read(a)
		read(b)
		read(c)
	case bytecode.OpClearEnumIndex, bytecode.OpSetProto, bytecode.OpSetProtoObj, bytecode.OpSetHome,
		bytecode.OpSetFnName, bytecode.OpSetBox, bytecode.OpAppendElem, bytecode.OpAppendSpread,
		bytecode.OpSetCtx, // C is a slot index
		bytecode.OpSpread:
		read(a)
		read(b)
	case bytecode.OpReturn, bytecode.OpThrow, bytecode.OpCheckTDZ, bytecode.OpCheckCoercible,
		bytecode.OpFinishNamespace: // rebuilds the object R[A] points at, in place
		read(a)
	case bytecode.OpJumpIfTrue, bytecode.OpJumpIfFalse, bytecode.OpJumpIfNotNullish:
		read(b)
	case bytecode.OpJumpIfNotLt, bytecode.OpJumpIfNotLte, bytecode.OpJumpIfNotGt, bytecode.OpJumpIfNotGte,
		bytecode.OpJumpIfStrictEq, bytecode.OpJumpIfStrictNeq:
		read(b)
		read(c)
	case bytecode.OpBoxLocal:
		read(a)
		write(a)
	case bytecode.OpBoxLocals:
		for r := a; r < a+b; r++ {
			read(r)
			write(r)
		}
	case bytecode.OpGetIterator: // C is a bitmask; C&2 caches the [[NextMethod]] into A+1
		read(b)
		write(a)
		if c&2 != 0 {
			write(a + 1)
		}
	case bytecode.OpIterNext: // C is the cached-next REGISTER
		read(b)
		read(c)
		write(a)
	case bytecode.OpIterStep, bytecode.OpIterToArray: // B+1 is the cached [[NextMethod]]; C is the done REGISTER (read, then updated)
		read(b)
		read(b + 1)
		read(c)
		write(a)
		write(c)
	case bytecode.OpIterClose: // A=iter, B=done; C is a bitmask
		read(a)
		read(b)
	case bytecode.OpForOfFastClose: // A=src, B=idx; no register written
		read(a)
		read(b)
	case bytecode.OpCall, bytecode.OpConstruct:
		for i := uint16(0); i < c+2; i++ { // this, callee, then C args
			read(b + i)
		}
		write(a)
	case bytecode.OpMathFloor, bytecode.OpMathCeil, bytecode.OpMathTrunc, bytecode.OpMathAbs, bytecode.OpMathSqrt,
		bytecode.OpMathRound,
		bytecode.OpIsArray, bytecode.OpIsInteger, bytecode.OpIsFinite, bytecode.OpIsNaN, bytecode.OpArrayPush,
		bytecode.OpStrCharCodeAt:
		// A=dst=base, B=base; the fixed 1-arg method-call frame [this=base, fn=base+1, x=base+2].
		read(b)
		read(b + 1)
		read(b + 2)
		write(a)
	case bytecode.OpMathMax, bytecode.OpMathMin:
		// A=dst=base, B=base; the fixed 2-arg method-call frame [this=base, fn=base+1, a=base+2, b=base+3].
		read(b)
		read(b + 1)
		read(b + 2)
		read(b + 3)
		write(a)
	case bytecode.OpBuiltinFold:
		// A=dst=base, B=base, C=a BUILTIN FOLD ROW ID — never a register. The frame is the ordinary
		// method call's [this=base, fn=base+1, args…=base+2…], whose width is the row's arity, so the
		// read set comes from the TABLE (internal/bytecode/builtinfold.go) rather than from C.
		read(b)
		read(b + 1)
		for i := 0; i < bytecode.BuiltinFoldRowOf(int(c)).Argc; i++ {
			read(b + 2 + uint16(i))
		}
		write(a)
	case bytecode.OpMethodGuard:
		// A=dst, B=recv, C=a METHOD-GUARD ROW ID — never a register (see
		// internal/bytecode/methodguard.go). The probe reads only the receiver.
		read(b)
		write(a)
	case bytecode.OpRegExpLitTest, bytecode.OpRegExpLitExec:
		// A=dst=base, B/C the pattern/flags string constants (not registers). Only the argument
		// R[base+2] is read: `this` is the undefined marker and fn the proved intrinsic, neither used.
		read(a + 2)
		write(a)
	case bytecode.OpRegExpLitSplit:
		// A=dst=base, B/C the pattern/flags string constants. Only the receiver R[base] is read: fn is
		// the proved intrinsic, unused.
		read(a)
		write(a)
	case bytecode.OpMapReduce:
		// A=dst=base, B=base; the fixed 5-register frame [a=base, fnMap=base+1, f=base+2, h=base+3, init=base+4].
		read(b)
		read(b + 1)
		read(b + 2)
		read(b + 3)
		read(b + 4)
		write(a)
	case bytecode.OpCallSpread:
		read(b)
		read(b + 1)
		read(b + 2)
		write(a)
	case bytecode.OpNewArray:
		for i := uint16(0); i < c; i++ {
			read(b + i)
		}
		write(a)
	case bytecode.OpRestArray:
		read(b)
		write(a)
	case bytecode.OpForInAlive: // A = the visit flag, B the key, C the object
		read(b)
		read(c)
		write(a)

	// The rest of the opcode set. TestInstrEffectsCoversEveryOpcode keeps the model complete: a
	// missing opcode would refuse the function. Model a write only when the op writes the register
	// on EVERY non-throwing completion. A conditional write is no kill, and a throw needs no care:
	// the exceptional edges join the handler's liveness into the whole block.
	case bytecode.OpGenStart, bytecode.OpAwaitModuleDeps:
		// No register operands. GenStart parks the frame (the body resumes on the bytecode tier and
		// reads its slots, which the fall-through edge to the body carries); AwaitModuleDeps settles
		// the running module's dependencies.
	case bytecode.OpLoadNewTarget, bytecode.OpSuperBase, bytecode.OpTemplateObject, // B is a template site index
		bytecode.OpDeleteGlobal,     // B is a name constant
		bytecode.OpModuleDepPending, // reads the running module's state only
		bytecode.OpSaveLexEnv:       // copies the frame's lexEnv METADATA slot into R[A]
		write(a)
	case bytecode.OpYield: // A=dst (the resume value, written on resume) B=src; C is a flag
		read(b)
		write(a)
	case bytecode.OpYieldStar: // writes the resume value and mode into A, A+1 on every resume
		read(b)
		write(a)
		write(a + 1)
	case bytecode.OpYieldStarResume: // B=iter, B+1 its cached next method; C, C+1 the value and mode
		read(b)
		read(b + 1)
		read(c)
		read(c + 1)
		write(a)
		write(a + 1)
	case bytecode.OpDisposeMethod, // A=dst B=src; C is a flag
		bytecode.OpNsRawGet,      // A=dst B=namespace; C is a name constant
		bytecode.OpRequireModule, // A=dst B=specifier; C is the phase
		bytecode.OpSuperCallSpread:
		read(b)
		write(a)
	case bytecode.OpImport, bytecode.OpImportSource, bytecode.OpImportDefer, // B=specifier C=options
		bytecode.OpSuperGetB,                   // B=base C=key
		bytecode.OpWithHas, bytecode.OpWithGet: // B=name REGISTER C=with object
		read(b)
		read(c)
		write(a)
	case bytecode.OpDisposeMerge:
		// A, A+1 = the pending completion (kind, value), B = the dispose error. A+1 is written on both
		// arms; A only when the completion was not already a throw.
		read(a)
		read(a + 1)
		read(b)
		write(a + 1)
	case bytecode.OpAsyncCloseCall: // A=dst B=iter C=the skip flag REGISTER, written
		read(b)
		write(a)
		write(c)
	case bytecode.OpSuperCall: // super(R[B..B+C-1]); the `this` box read is fnInstrEffects'
		for i := uint16(0); i < c; i++ {
			read(b + i)
		}
		write(a)
	case bytecode.OpSuperCallT: // ctor R[B], this box R[B+1], new.target R[B+2], args R[B+3]
		read(b)
		read(b + 1)
		read(b + 2)
		read(b + 3)
		write(a)
	case bytecode.OpConstructSpread: // OpCallSpread's layout: B, B+1 the callee, B+2 the spread array
		read(b)
		read(b + 1)
		read(b + 2)
		write(a)
	case bytecode.OpSuperSet: // A is the key REGISTER only when computed (C=1)
		if c == 1 {
			read(a)
		}
		read(b)
	case bytecode.OpMarkPrivate, // B is the per-evaluation private key REGISTER
		bytecode.OpReexportStar: // A, B the two namespaces
		read(a)
		read(b)
	case bytecode.OpAliasImport:
		// R[A] is rebound to the namespace R[B]'s export box, or left alone when there is none: a
		// conditional write, so no kill. C is a name constant.
		read(b)
	case bytecode.OpDefinePrivateGetter, bytecode.OpDefinePrivateSetter, // A=target B=key REGISTER C=fn
		bytecode.OpSuperSetB, // A=base B=key C=value
		bytecode.OpWithSet:   // A=with object B=name REGISTER C=value
		read(a)
		read(b)
		read(c)
	case bytecode.OpInstallPrivAccessor: // A=obj B=key REGISTER C=getter C+1=setter
		read(a)
		read(b)
		read(c)
		read(c + 1)
	case bytecode.OpInheritHome, bytecode.OpCheckSuperCtor, bytecode.OpAsyncCloseCheck, bytecode.OpIterResultCheck,
		bytecode.OpPushWithEnv,   // R[A] is the with object
		bytecode.OpRestoreLexEnv: // R[A] becomes the frame's lexEnv
		read(a)
	case bytecode.OpExitParamScope, bytecode.OpPopBlockEnv:
		// frame metadata only (lexEnv = varEnv, lexEnv = its parent)
	default:
		return false // unmodeled: the caller treats every register as live
	}
	return true
}

// fnInstrEffects is instrEffects plus the opcodes whose register reads need the function and the
// artifact rather than the operands alone. OpMakeClosure reads the captured parent-LOCAL registers,
// per the child proto's Upvalues (a transitive capture reads no register). OpEnvPublish reads the
// box of every binding in the function's env shape (no operands; the shape is the function's
// EnvShapeIdx). false means the op is not modeled.
//
// The direct-eval ops (name resolution through the Environment Record chain, the env pushes, a
// direct eval) read EVERY register: a direct eval runs arbitrary code against the caller's frame,
// so the whole window is the bound that needs no argument. Their register writes are their
// operands'.
//
// A derived constructor that exposes `this` to arrows keeps `this` canonical in a box, register
// DerivedThisBoxReg-1, which super() writes through (super.go superCall) and [[Construct]] reads
// after the body returns (super.go, the finalThis read): OpSuperCall(Spread) and OpReturn read it.
func fnInstrEffects(art *bytecode.Artifact, fn bytecode.FuncProto, ip int, op bytecode.Op, a, b, c uint16,
	read func(uint16), write func(uint16)) bool {
	readAll := func() {
		for r := uint16(0); r < fn.NumRegs; r++ {
			read(r)
		}
	}
	switch op {
	case bytecode.OpGetEnvName, bytecode.OpGetEnvRef, bytecode.OpDeleteName: // A=dst; B a name constant
		readAll()
		write(a)
		return true
	case bytecode.OpGetEnvNameForCall: // A = this, A+1 = the callee
		readAll()
		write(a)
		write(a + 1)
		return true
	case bytecode.OpSetEnvName, bytecode.OpSetEnvRef, bytecode.OpEnvDefine,
		bytecode.OpPushBlockEnv, bytecode.OpEnterBodyEnv, bytecode.OpEnterLexEnv:
		readAll()
		return true
	case bytecode.OpDirectEval, bytecode.OpDirectEvalSpread: // OpCall's / OpCallSpread's layout at A
		readAll()
		write(a)
		return true
	case bytecode.OpReturn, bytecode.OpSuperCall, bytecode.OpSuperCallSpread:
		if fn.DerivedCtor && fn.DerivedThisBoxReg != 0 {
			read(fn.DerivedThisBoxReg - 1)
		}
		return instrEffects(art, op, a, b, c, read, write)
	case bytecode.OpMakeClosure:
		for _, uv := range art.Funcs[bytecode.FuncAt(art.Code, int(fn.Entry)+ip*bytecode.InstrSize)].Upvalues {
			if uv.FromParentLocal {
				read(uv.Index)
			}
		}
		if c != 0 {
			read(c - 1) // the context the closure keeps
		}
		write(a)
		return true
	case bytecode.OpPyMakeFunc: // B the function, R[C] and R[C+1] its defaults; its cells are read too
		if int(b) >= len(art.Funcs) {
			return false
		}
		for _, uv := range art.Funcs[b].Upvalues {
			if uv.FromParentLocal {
				read(uv.Index)
			}
		}
		read(c)
		read(c + 1)
		write(a)
		return true
	case bytecode.OpEnvPublish:
		if int(fn.EnvShapeIdx) >= len(art.EnvShapes) {
			return false
		}
		for _, r := range art.EnvShapes[fn.EnvShapeIdx].Regs {
			read(r)
		}
		return true
	}
	return instrEffects(art, op, a, b, c, read, write)
}

// Effects reports the registers instruction ip (op, a, b, c) of function fn may read and the registers
// it writes on every non-throwing completion, via the two callbacks, as the analysis models them.
// false means the op is not modeled.
func Effects(art *bytecode.Artifact, fn *bytecode.FuncProto, ip int, op bytecode.Op, a, b, c uint16, read, write func(uint16)) bool {
	return fnInstrEffects(art, *fn, ip, op, a, b, c, read, write)
}

// blockSuccs is block k's successor blocks in the CFG (nb blocks; end is k's end offset): a
// return has none, a jump its target, a conditional jump its target and the fall-through, anything
// else the fall-through.
func blockSuccs(body []byte, nb int, offToBlock map[int]int, k, end int) []int {
	lastOff := end - bytecode.InstrSize
	lastOp, _, _, _ := bytecode.DecodeAt(body, lastOff)
	switch lastOp {
	case bytecode.OpReturn:
		return nil // no successors
	case bytecode.OpJump:
		return []int{offToBlock[bytecode.TargetAt(body, lastOff)]}
	case bytecode.OpJumpIfTrue, bytecode.OpJumpIfFalse, bytecode.OpJumpIfNotNullish,
		bytecode.OpJumpIfNotLt, bytecode.OpJumpIfNotLte, bytecode.OpJumpIfNotGt, bytecode.OpJumpIfNotGte,
		bytecode.OpJumpIfStrictEq, bytecode.OpJumpIfStrictNeq,
		bytecode.OpPyJumpIfTrue, bytecode.OpPyJumpIfFalse, bytecode.OpPyRangeGuard, bytecode.OpPyForIter, bytecode.OpPySpecCheck, bytecode.OpPySpecKind:
		s := []int{offToBlock[bytecode.TargetAt(body, lastOff)]}
		if k+1 < nb {
			s = append(s, k+1)
		}
		return s
	default:
		if k+1 < nb {
			return []int{k + 1}
		}
		return nil
	}
}

// liveInSetsWith is liveInSets over a given per-instruction effects model.
