package kbuild

import (
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/mem"
)

// Raise ends the path raising exc with msg formatted with args (coreout.Raise's verbs): see
// coreout for what a raise, a room and a coercion leave the caller.
func (b *B) Raise(exc, msg string, args ...V) {
	if n := coreout.CountVerbs(msg); n != len(args) || n > coreout.MaxRaiseArgs {
		b.fail("raise %q takes %d arguments, given %d (at most %d)", msg, n, len(args), coreout.MaxRaiseArgs)
		return
	}
	id := len(b.raises)
	for i, r := range b.raises {
		if r == (coreout.Raise{Exc: exc, Msg: msg}) {
			id = i
		}
	}
	if id == len(b.raises) {
		b.raises = append(b.raises, coreout.Raise{Exc: exc, Msg: msg})
	}
	for i, a := range args {
		b.Store64(b.Const(0), int32(mem.HdrCoreArgs+8*i), a)
	}
	b.out(coreout.OutRaise, uint32(id))
}

// Room ends the path asking for an allocation buffer of need bytes.
func (b *B) Room(need V) {
	b.Store64(b.Const(0), int32(mem.HdrCoreArgs), need)
	b.out(coreout.OutRoom, 0)
}

// Coerce ends the path asking for argument arg's conversion by c.
func (b *B) Coerce(arg int, c coreout.Coerce) {
	b.Store64(b.Const(0), int32(mem.HdrCoreArgs), b.Const(uint64(c)))
	b.out(coreout.OutCoerce, uint32(arg))
}

// JSCoerceThis ends the path asking for the call's this to be converted by c (a JavaScript
// coercion: operand 0).
func (b *B) JSCoerceThis(c coreout.Coerce) {
	b.Store64(b.Const(0), int32(mem.HdrCoreArgs), b.Const(uint64(c)))
	b.out(coreout.OutCoerce, 0)
}

// JSCoerceArg ends the path asking for argument i of the call (a word, below Argc) to be converted
// by c: operand i+1.
func (b *B) JSCoerceArg(i V, c coreout.Coerce) {
	b.Store64(b.Const(0), int32(mem.HdrCoreArgs), b.Const(uint64(c)))
	b.Store64(b.Const(0), int32(mem.HdrCoreOut), b.Or(b.Const(uint64(coreout.OutCoerce)), b.Shl(b.Add(i, b.Const(1)), 32)))
	b.Decline()
}

// Owe ends the path asking for an owed log of n entries.
func (b *B) Owe(n V) {
	b.Store64(b.Const(0), int32(mem.HdrCoreArgs), n)
	b.out(coreout.OutOwe, 0)
}

// Callback ends the path asking for call c on x and y (y unused by a call of one operand): a run
// from the builtin's Go entry asks the caller for it, the next run resuming at state (never 0) and
// aux (Resume, ResumeAux) with the call's answer (CallAnswer); any other run declines. The path may
// have written what the state stands for: the next run resumes, it does not start again.
func (b *B) Callback(c coreout.Call, state, aux V, x, y Pair) {
	b.If(b.NotC(b.InGo()), b.Decline)
	z := b.Const(0)
	b.Store64(z, int32(mem.HdrCoreCallX), x.Kind)
	b.Store64(z, int32(mem.HdrCoreCallX+8), x.Payload)
	b.Store64(z, int32(mem.HdrCoreCallY), y.Kind)
	b.Store64(z, int32(mem.HdrCoreCallY+8), y.Payload)
	b.Store64(z, int32(mem.HdrCoreArgs), state)
	b.Store64(z, int32(mem.HdrCoreArgs+8), aux)
	b.out(coreout.OutCall, uint32(c))
}

// MaxCallJSArgs is the most arguments a CallJS passes.
const MaxCallJSArgs = 3

// CallJS ends the path asking for the call of fn with this and args, a JavaScript call that machine
// code makes in a frame of its own (coreout.OutCallJS, docs/94): the next run resumes at state (never
// 0) and aux (ResumeCall, ResumeAux) with the call's answer (CallAnswer) and first (CallFirst), which
// the frame holds while the callee runs. As after a Callback, the path may have written what the
// state stands for.
func (b *B) CallJS(state, aux V, first, fn, this Pair, args ...Pair) {
	if len(args) > MaxCallJSArgs {
		b.fail("CallJS takes at most %d arguments, given %d", MaxCallJSArgs, len(args))
		return
	}
	w := b.Add(b.Load64(b.Const(0), int32(mem.HdrStackSP)), b.Const(mem.FrameHeaderSize))
	put := func(slot int32, p Pair) {
		b.Store64(w, slot*mem.SlotSize, p.Kind)
		b.Store64(w, slot*mem.SlotSize+8, p.Payload)
	}
	num := b.Const(0)
	put(coreout.CallJSState, Pair{num, state})
	put(coreout.CallJSAux, Pair{num, aux})
	put(coreout.CallJSFirst, first)
	put(coreout.CallJSThis, this)
	put(coreout.CallJSFn, fn)
	for i, a := range args {
		put(coreout.CallJSArgs+int32(i), a)
	}
	b.out(coreout.OutCallJS, uint32(len(args)))
}

// ResumeCall is Resume for a kernel that calls through CallJS: a run machine code makes again past
// one (coreout.InResume) resumes as a run from Go does.
func (b *B) ResumeCall() V {
	s := b.Var(b.Const(0))
	out := b.Zext32(b.Load64(b.Const(0), int32(mem.HdrCoreOut)))
	b.If(b.Or2(b.Eq(out, b.Const(uint64(coreout.InGo))), b.Eq(out, b.Const(uint64(coreout.InResume)))), func() {
		s.Set(b.Load64(b.Const(0), int32(mem.HdrCoreResume)))
	})
	return s.Get()
}

// Resume is the state the run resumes at after a Callback, 0 for a fresh run.
func (b *B) Resume() V {
	s := b.Var(b.Const(0))
	b.If(b.InGo(), func() { s.Set(b.Load64(b.Const(0), int32(mem.HdrCoreResume))) })
	return s.Get()
}

// ResumeAux is the aux word of the Callback the run resumes after; read it only when Resume is not 0.
func (b *B) ResumeAux() V { return b.Load64(b.Const(0), int32(mem.HdrCoreResumeAux)) }

// CallAnswer is the answer of the Callback the run resumes after; read it only when Resume is not 0.
// The caller holds it until the builtin returns.
func (b *B) CallAnswer() Pair {
	return Pair{b.Load64(b.Const(0), int32(mem.HdrCoreCallX)), b.Load64(b.Const(0), int32(mem.HdrCoreCallX+8))}
}

// CallFirst is the first operand of the Callback the run resumes after, which the caller holds
// until the builtin returns; read it only when Resume is not 0.
func (b *B) CallFirst() Pair {
	return Pair{b.Load64(b.Const(0), int32(mem.HdrCoreCallY)), b.Load64(b.Const(0), int32(mem.HdrCoreCallY+8))}
}

// fullArgc makes Argc a core builtin's whole argument count: the ops register holds 16 bits of it, a
// run from the Go entry of more than that many arguments puts the count at mem.HdrCoreArgc and 0xFFFF
// in the register.
func (b *B) fullArgc() {
	raw := V{b.argc}
	n := b.Var(raw)
	b.If(b.Eq(raw, b.Const(coreout.ArgcSaturated)), func() {
		b.If(b.InGo(), func() { n.Set(b.Load64(b.Const(0), int32(mem.HdrCoreArgc))) })
	})
	b.argc = n.Get().v
}

// Table is the arena address of table t, which the path asks the caller to make when it is not
// there (coreout.OutTable).
func (b *B) Table(t coreout.Table) V {
	var word int32
	switch t {
	case coreout.TableUnicode:
		word = mem.HdrUniTab
	case coreout.TableJSCase:
		word = mem.HdrJSCaseTab
	case coreout.TableJSNorm:
		word = mem.HdrJSNormTab
	case coreout.TableMath:
		word = mem.HdrMathTab
	default:
		b.fail("no table %d", t)
		return b.Const(0)
	}
	addr := b.Load64(b.Const(0), word)
	b.If(b.Zero(addr), func() { b.out(coreout.OutTable, uint32(t)) })
	return addr
}

// Poll ends the path asking the caller to poll when an interrupt is requested (the flag in the low
// half of the word at mem.HdrInterrupt), as a long loop of a builtin in Go polls. The run is made
// again when there is nothing to stop it: the path has written nothing a run sees (coreout.OutPoll).
func (b *B) Poll() {
	b.If(b.NonZero(b.Load32(b.Const(0), int32(mem.HdrInterrupt))), func() { b.out(coreout.OutPoll, 0) })
}

// PollAt is Poll for a path that may have written what a run sees: the run made again resumes at
// state (never 0) and aux (Resume, ResumeAux), as after a Callback. A run from machine code must not
// reach it having written, as it is made again from the Go entry from the start.
func (b *B) PollAt(state, aux V) {
	b.If(b.NonZero(b.Load32(b.Const(0), int32(mem.HdrInterrupt))), func() {
		z := b.Const(0)
		b.Store64(z, int32(mem.HdrCoreArgs), state)
		b.Store64(z, int32(mem.HdrCoreArgs+8), aux)
		b.out(coreout.OutPoll, 1)
	})
}

// PollAtFirst is PollAt for a path that has written over a value its answer needs: the run made again
// has first at CallFirst, as after a Callback whose first operand it was.
func (b *B) PollAtFirst(state, aux V, first Pair) {
	b.If(b.NonZero(b.Load32(b.Const(0), int32(mem.HdrInterrupt))), func() {
		z := b.Const(0)
		b.Store64(z, int32(mem.HdrCoreArgs), state)
		b.Store64(z, int32(mem.HdrCoreArgs+8), aux)
		b.Store64(z, int32(mem.HdrCoreCallX), first.Kind)
		b.Store64(z, int32(mem.HdrCoreCallX+8), first.Payload)
		b.out(coreout.OutPoll, 2)
	})
}

// InGo is whether the run is one from the builtin's Go entry (coreout.InGo).
func (b *B) InGo() C {
	return b.Eq(b.Zext32(b.Load64(b.Const(0), int32(mem.HdrCoreOut))), b.Const(uint64(coreout.InGo)))
}

func (b *B) out(o coreout.Out, operand uint32) {
	b.Store64(b.Const(0), int32(mem.HdrCoreOut), b.Const(uint64(o)|uint64(operand)<<32))
	b.Decline()
}
