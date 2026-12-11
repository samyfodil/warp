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

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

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
		return vm.buildMatchResultSpans(sp, sub, in)
	}
	m, rerr := prog.FindSubject(&in.subj, 0, sticky)
	if err := vm.reErr(rerr); err != nil {
		return value.Undefined, err
	}
	if m == nil {
		return value.Null, nil
	}
	return vm.buildMatchResult(m, sub, in, bits&value.ReHasIndices != 0)
}

// reLitContains is test() of a non-sticky pure-literal pattern on a String argument whose flat form is
// all ASCII: whether one of the literals occurs in its bytes, read in place (no Go copy, no Subject
// decoding). ok
// false: anything else, which the caller searches the ordinary way. arg was just flattened and
// classified (armStringFold), and nothing here allocates, so the view stays valid.
func (vm *VM) reLitContains(e reLitEntry, arg value.Value) (hit, ok bool) {
	if e.bits&value.ReSticky != 0 || !arg.IsString() {
		return false, false
	}
	prog, err := vm.regExpProg(e.cell)
	if err != nil || !prog.IsLiteralSet() {
		return false, false
	}
	ref := arg.Ref()
	if vm.isCons(ref) {
		if vm.readU32(ref, value.ConsRightOff) != value.ConsFlattened {
			return false, false
		}
		ref = vm.readU32(ref, value.ConsLeftOff)
	}
	if vm.mem.Cell(mem.Ref(ref)).Aux&value.StrAsciiMask != value.StrAsciiYes {
		return false, false
	}
	hit, ok, err = prog.ContainsASCII(vm.mem.ViewString(mem.Ref(ref)), vm.mem.InterruptFlag())
	return hit, ok && err == nil // stopped: the full path's search stops too, and throws
}

// regExpLitQuickTest is regExpLitCall(false, ...) for the case that can run no JS and throw nothing:
// the argument is already a String (ToString is the identity), the literal is in the memo (validated,
// with its shared cell) and exec is the intrinsic. ok false: the caller takes the full path. The native
// driver tries it BEFORE registering the exit -- the registration exists for a collector or a throw
// inside the exit, and neither can happen here: no safe point is reached and nothing can fail.
func (vm *VM) regExpLitQuickTest(srcRef, flagsRef uint32, arg value.Value) (value.Value, bool) {
	if !arg.IsString() || vm.reGroupsKey == 0 {
		return value.Undefined, false
	}
	mi := (srcRef*0x9E3779B1 ^ flagsRef) >> 29 & (reLitMemoN - 1)
	m := &vm.reLitMemo[mi]
	if m.src != srcRef || m.flags != flagsRef || m.e.cell == 0 || !vm.reLitExecPristine() {
		return value.Undefined, false
	}
	vm.hostCallDepth++
	armStringFold(vm, arg) // the inline arm's witness (see the note above regExpLitSlow)
	if hit, ok := vm.reLitContains(m.e, arg); ok {
		vm.hostCallDepth--
		if ZZRegExpLitHook != nil {
			ZZRegExpLitHook(false, true)
		}
		if ZZRegExpQuickHook != nil {
			ZZRegExpQuickHook(false)
		}
		return value.Bool(hit), true
	}
	sub, err := vm.reSubjectOfMode(arg, true)
	if err != nil { // unreachable for a String; take the full path, which raises it properly
		vm.hostCallDepth--
		return value.Undefined, false
	}
	res, err := vm.execRegExpFresh(m.e.cell, sub, true)
	vm.reSubjDone(sub)
	vm.hostCallDepth--
	if err != nil {
		return value.Undefined, false
	}
	if ZZRegExpLitHook != nil {
		ZZRegExpLitHook(false, true)
	}
	if ZZRegExpQuickHook != nil {
		ZZRegExpQuickHook(false)
	}
	return res, true
}

// regExpLitQuickExec is regExpLitCall(true, ...) for the case that can run no JS: the argument is
// already a String and the literal is in the memo. exec reads no property of R and calls nothing (it
// IS RegExpBuiltinExec), so what is left is the match and the result array. ok false: the caller
// takes the full path -- also when the result could not be allocated, which leaves nothing behind (a
// failed allocation is all-or-nothing, and the match itself writes nothing observable), so the full
// path, with the exit registered, raises it. Like regExpLitQuickTest, the native driver runs it before
// registering the exit: no collection can run inside (hostCallDepth) and nothing it does can throw.
func (vm *VM) regExpLitQuickExec(srcRef, flagsRef uint32, arg value.Value) (value.Value, bool) {
	if !arg.IsString() || vm.reGroupsKey == 0 || !reQuickExec {
		return value.Undefined, false
	}
	mi := (srcRef*0x9E3779B1 ^ flagsRef) >> 29 & (reLitMemoN - 1)
	m := &vm.reLitMemo[mi]
	if m.src != srcRef || m.flags != flagsRef || m.e.cell == 0 {
		return value.Undefined, false
	}
	vm.hostCallDepth++
	sub, err := vm.reSubjectOfMode(arg, true)
	if err != nil { // unreachable for a String; take the full path, which raises it properly
		vm.hostCallDepth--
		return value.Undefined, false
	}
	res, err := vm.execRegExpFresh(m.e.cell, sub, false)
	vm.reSubjDone(sub)
	vm.hostCallDepth--
	if err != nil {
		return value.Undefined, false
	}
	if ZZRegExpLitHook != nil {
		ZZRegExpLitHook(true, true)
	}
	if ZZRegExpQuickHook != nil {
		ZZRegExpQuickHook(true)
	}
	return res, true
}

// ZZRegExpQuickHook reports each test or exec the native driver answered without registering the
// exit (regExpLitQuickTest / regExpLitQuickExec). Probe seam, nil in production.
var ZZRegExpQuickHook func(exec bool)

// reQuickExec gates regExpLitQuickExec (SetRegExpQuickExecForTest).
var reQuickExec = true

// SetRegExpQuickExecForTest toggles the native driver's unregistered exec path; off, every exec exit
// is registered and runs regExpLitCall.
func SetRegExpQuickExecForTest(on bool) (restore func()) {
	old := reQuickExec
	reQuickExec = on
	return func() { reQuickExec = old }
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

// regExpLitQuickSplit is regExpLitSplit for the case that runs no JS: the receiver is a String, the
// literal is in the memo and split on it is pristine. ok false: the caller takes the registered path
// (also when the result could not be allocated; see regExpLitQuickExec).
func (vm *VM) regExpLitQuickSplit(srcRef, flagsRef uint32, recv value.Value) (value.Value, bool) {
	if !recv.IsString() || vm.reGroupsKey == 0 || !reQuickExec {
		return value.Undefined, false
	}
	mi := (srcRef*0x9E3779B1 ^ flagsRef) >> 29 & (reLitMemoN - 1)
	m := &vm.reLitMemo[mi]
	if m.src != srcRef || m.flags != flagsRef || m.e.cell == 0 || !vm.reLitSplitPristine() {
		return value.Undefined, false
	}
	vm.hostCallDepth++
	sub, err := vm.reSubjectOf(recv)
	if err != nil {
		vm.hostCallDepth--
		return value.Undefined, false
	}
	res, err := vm.reFastSplit(m.e.cell, sub, value.Undefined)
	vm.reSubjDone(sub)
	vm.hostCallDepth--
	if err != nil {
		return value.Undefined, false
	}
	if ZZRegExpSplitHook != nil {
		ZZRegExpSplitHook(true)
	}
	if ZZRegExpQuickHook != nil {
		ZZRegExpQuickHook(true)
	}
	return res, true
}
