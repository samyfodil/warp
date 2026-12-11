package runtime

// `/re/.test(s)` and `/re/.exec(s)` on a regexp literal, without the literal.
//
// A literal evaluates to a FRESH RegExp every time. The compiler emits OpRegExpLitTest /
// OpRegExpLitExec on the arm where the method guard (MGRegExpLitTest / MGRegExpLitExec) proved,
// before the argument was evaluated, that the fresh object's GET would yield the intrinsic
// (internal/compiler/regexplit.go); regExpLitCall then runs the method's own steps against the
// object the literal WOULD have built:
//
//	R is an ordinary object, [[Prototype]] the running realm's %RegExp.prototype%, one own property
//	`lastIndex` = 0 (writable data), [[OriginalSource]]/[[OriginalFlags]] the literal's, and nothing
//	else can reach it.
//
// RegExp.prototype.exec (22.2.6.2) is RegExpBuiltinExec(R, S) after the brand check (R has
// [[RegExpMatcher]]) and ToString. RegExp.prototype.test (22.2.6.16) is RegExpExec(R, S), whose first
// step is Get(R, "exec"): R owns only lastIndex, so that GET lands on %RegExp.prototype%.exec, and
// when that is still the intrinsic (reGuardOK, read AFTER ToString, which may run user code) it is
// RegExpBuiltinExec again. RegExpBuiltinExec reads lastIndex (an own data property holding 0: no user
// code, ToLength(0) = 0), the flags from [[OriginalFlags]], matches from 0 (anchored there when
// sticky) and, for g/y, writes lastIndex back -- onto R, which nothing can ever read. So the result is
// a function of the pattern, the flags and S alone.
//
// When exec is NOT the intrinsic at that point, R becomes observable (it is passed to the user's
// exec), so it is built then -- exactly the object the literal would have evaluated to, its creation
// as unobservable now as it would have been earlier -- and the spec path runs on it.

import "github.com/samyfodil/warp/internal/value"

// ZZRegExpLitHook reports every regExpLitCall: which method, and whether it ran without building the
// RegExp object. Probe seam, nil in production: tests use it to prove the fused path is taken (and
// refused where it must be), which an output comparison cannot.
var ZZRegExpLitHook func(exec, fused bool)

// regExpLitCall backs OpRegExpLitTest / OpRegExpLitExec on every tier: `/src/flags.test(arg)` or
// `.exec(arg)` for a literal (srcRef, flagsRef: its two pinned const strings) whose method GET the
// caller has already proved is the intrinsic.
func (vm *VM) regExpLitCall(exec bool, srcRef, flagsRef uint32, arg value.Value) (value.Value, error) {
	// GC stays off for the whole call, as for any host builtin (callHost): the subject's cached
	// String value and the match result under construction are Go locals, not roots, and ToString
	// or a user exec may run JS that reaches a safe point.
	vm.hostCallDepth++
	defer func() { vm.hostCallDepth-- }()
	if vm.reInternKeys() == 0 {
		return vm.regExpLitSlow(exec, srcRef, flagsRef, arg)
	}
	// The literal's evaluation comes first: an invalid pattern is its SyntaxError, before ToString.
	e, err := vm.reLitLookup(srcRef, flagsRef)
	if err != nil {
		return value.Undefined, err
	}
	if e.cell == 0 { // the memo is full: no shared cell to match against, so the ordinary object
		return vm.regExpLitSlow(exec, srcRef, flagsRef, arg)
	}
	if !exec {
		armStringFold(vm, arg) // the inline arm's witness (see the note above regExpLitSlow)
	}
	sub, err := vm.reSubjectOf(arg) // step 3: ToString(S), which may run user code
	if err != nil {
		return value.Undefined, err
	}
	var res value.Value
	if exec {
		res, err = vm.execRegExpFresh(e.cell, sub, false)
	} else if vm.reLitExecPristine() {
		res, err = vm.execRegExpFresh(e.cell, sub, true)
	} else {
		// test, with exec patched (by ToString, or before): R is observable now.
		if ZZRegExpLitHook != nil {
			ZZRegExpLitHook(false, false)
		}
		obj, oerr := vm.reLitObject(srcRef, e)
		if oerr != nil {
			vm.reSubjDone(sub)
			return value.Undefined, oerr
		}
		r, rerr := vm.regExpExecRaw(obj, sub, true)
		vm.reSubjDone(sub)
		if rerr != nil {
			return value.Undefined, rerr
		}
		return value.Bool(!r.null()), nil
	}
	vm.reSubjDone(sub)
	if ZZRegExpLitHook != nil {
		ZZRegExpLitHook(exec, true)
	}
	return res, err
}

// reLitExecPristine reports whether Get(R, "exec") on a fresh literal object would return the running
// realm's %RegExp.prototype.exec%: R owns only lastIndex, so it is the prototype's exec probe alone.
// Reported through ZZRegExpFastHook as a reNeedExec check, like every other pristine decision.
func (vm *VM) reLitExecPristine() bool {
	ok := vm.reGuards(reNeedExec)
	if ZZRegExpFastHook != nil {
		ZZRegExpFastHook(reNeedExec, ok)
	}
	return ok
}

// The lowering's inline matcher for an anchored literal's test() (internal/compile/lower_regexplit.go)
// reads the subject's bytes only from a FLAT cell carrying the StrAsciiYes witness, and refuses to this
// exit otherwise. Nothing on the exit path sets that witness, so the test paths flatten and classify a
// String argument first (armStringFold) and the next test of the same string takes the inline arm.
// ToString is the identity for a String, so nothing observable is reordered; a flatten failure is
// dropped (reSubjectOf reports it).

// regExpLitSlow is the ordinary evaluation: build the literal's object and run the intrinsic on it.
func (vm *VM) regExpLitSlow(exec bool, srcRef, flagsRef uint32, arg value.Value) (value.Value, error) {
	if ZZRegExpLitHook != nil {
		ZZRegExpLitHook(exec, false)
	}
	obj, err := vm.newRegExpConst(srcRef, flagsRef)
	if err != nil {
		return value.Undefined, err
	}
	args := []value.Value{arg}
	if exec {
		return hostRegExpExec(vm, obj, args)
	}
	return hostRegExpTest(vm, obj, args)
}

// execRegExpFresh is RegExpBuiltinExec(R, S) for an R that is a fresh literal object over the
// TagRegExp cell `cell` (see the file comment): lastIndex reads 0, every lastIndex write is dropped,
// and the match starts at 0, anchored there for a sticky pattern. existsOnly (test) answers a
// Bool and builds no result; otherwise the result array, or null.
func (vm *VM) execRegExpFresh(cell uint32, sub *reSubject, existsOnly bool) (value.Value, error) {
	bits := vm.readU32(cell, value.ReFlagsOff)
	prog, cerr := vm.regExpProg(cell)
	if cerr != nil { // what RegExpBuiltinExec raises (execRegExpCore)
		return value.Undefined, &ThrownError{Value: mustError(vm, "SyntaxError", cerr.Error())}
	}
	sticky := bits&value.ReSticky != 0
	in, err := vm.reInputOf(sub, bits)
	if err != nil {
		return value.Undefined, err
	}
	own := vm.regExpOwned(cell)
	var rerr error
	if existsOnly {
		var hit bool
		var mi int
		switch {
		case sticky && own != nil:
			mi, _, rerr = own.FindSpan(&in.subj, 0, true)
			hit = mi >= 0
		case sticky:
			mi, _, rerr = prog.FindSpan(&in.subj, 0, true)
			hit = mi >= 0
		case own != nil:
			hit, rerr = own.MatchSubject(&in.subj, 0)
		default:
			hit, rerr = prog.MatchSubject(&in.subj, 0)
		}
		if err := vm.reErr(rerr); err != nil {
			return value.Undefined, err
		}
		if hit {
			vm.reMatched(prog, bits, sub, 0, sticky)
		}
		return value.Bool(hit), nil
	}
	if bits&value.ReHasIndices == 0 && !prog.NamedGroups() {
		var sp []int
		if own != nil {
			sp, rerr = own.FindGroupSpans(&in.subj, 0, sticky, vm.reSpans)
		} else {
			sp, rerr = prog.FindGroupSpans(&in.subj, 0, sticky, vm.reSpans)
		}
		if err := vm.reErr(rerr); err != nil {
			return value.Undefined, err
		}
		if sp == nil {
			return value.Null, nil
		}
		vm.reSpans = sp
		vm.reMatched(prog, bits, sub, 0, sticky)
		return vm.buildMatchResultSpans(sp, sub, in)
	}
	m, rerr := prog.FindSubject(&in.subj, 0, sticky)
	if err := vm.reErr(rerr); err != nil {
		return value.Undefined, err
	}
	if m == nil {
		return value.Null, nil
	}
	vm.reMatched(prog, bits, sub, 0, sticky)
	return vm.buildMatchResult(m, sub, in, bits&value.ReHasIndices != 0)
}

// `s.split(/re/)` (OpRegExpLitSplit) runs on the arm where the method guard proved, at the GET's
// position, that s is a String whose `split` is the running realm's intrinsic, and nothing observable
// has happened since (the literal's evaluation is unobservable). String.prototype.split(separator)
// then reads, in order: GetMethod(R, @@split) -- R owns only lastIndex, so %RegExp.prototype%[@@split]
// -- and calls it with (s, undefined); that is RegExp.prototype[@@split], which on a fresh literal
// (own writable lastIndex 0, the realm's prototype) reads nothing but the properties reNeedSplit
// guards: ToString(s) is the identity, the species constructor is %RegExp%, the flags getter reads the
// eight flag getters, and every exec of its splitter is RegExpBuiltinExec (rePristine's argument, with
// the receiver half true by construction). When those probes and @@split's hold, the result is
// reFastSplit's over the literal's shared cell, a function of the pattern, the flags and s alone.
// Otherwise R becomes observable, so it is built -- exactly the object the literal would have been --
// and split's own steps run on it.

// reLitSplitPristine reports whether split on a fresh literal would reach reFastSplit (see above).
func (vm *VM) reLitSplitPristine() bool {
	ok := vm.reGuards(reNeedSplit | 1<<reGuardSplit)
	if ZZRegExpFastHook != nil {
		ZZRegExpFastHook(reNeedSplit|1<<reGuardSplit, ok)
	}
	return ok
}

// ZZRegExpSplitHook reports every regExpLitSplit: whether it ran without building the RegExp object.
// Probe seam, nil in production.
var ZZRegExpSplitHook func(fused bool)

// regExpLitSplit backs OpRegExpLitSplit on every tier: `recv.split(/src/flags)` where the method guard
// proved recv a String whose split is the intrinsic.
func (vm *VM) regExpLitSplit(srcRef, flagsRef uint32, recv value.Value) (value.Value, error) {
	vm.hostCallDepth++ // GC off for the call, as for any host builtin (see regExpLitCall)
	defer func() { vm.hostCallDepth-- }()
	if vm.reInternKeys() != 0 && recv.IsString() {
		// The literal's evaluation: an invalid pattern raises its SyntaxError here, as the argument.
		e, err := vm.reLitLookup(srcRef, flagsRef)
		if err != nil {
			return value.Undefined, err
		}
		if e.cell != 0 && vm.reLitSplitPristine() {
			sub, err := vm.reSubjectOf(recv) // ToString of a String: the identity
			if err != nil {
				return value.Undefined, err
			}
			res, err := vm.reFastSplit(e.cell, sub, value.Undefined)
			vm.reSubjDone(sub)
			if ZZRegExpSplitHook != nil {
				ZZRegExpSplitHook(true)
			}
			return res, err
		}
	}
	if ZZRegExpSplitHook != nil {
		ZZRegExpSplitHook(false)
	}
	sep, err := vm.newRegExpConst(srcRef, flagsRef)
	if err != nil {
		return value.Undefined, err
	}
	return stringPrototypeSplitFn(vm, recv, []value.Value{sep})
}
