package runtime

import (
	shared "github.com/samyfodil/warp/internal/vm"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/load"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
	"github.com/samyfodil/warp/internal/wtf8"
)

// Error stack traces (V8's `err.stack`).
//
// An Error records its stack when it is created, as V8 does: markErrorData, the one place every
// Error-family instance gets its [[ErrorData]] slot, walks the live JS stack and stores the rendered
// frames ("\n    at f (file:line:col)" per frame) as that slot's value. `get Error.prototype.stack`
// prefixes the error's own "Name: message" when it is read, so a name assigned after construction
// (`class E extends Error { constructor(m){ super(m); this.name = "E" } }`) shows, as in V8.
//
// Nothing here runs unless an Error is constructed. The walk reads state the tiers already keep:
//
//   - a frame's CALL RECORD (the slot at NumRegs) links it to its caller and says where the caller
//     resumes: a bytecode return pc (callerCallIP), or a native resume offset
//     (CompiledFn.CallSourcePCByResume). Bytecode and native records differ only in that decoding.
//   - a NATIVE segment parked at an exit to Go has an entry in the parked-exit registry
//     (exit_stack.go) naming its frame, function and the exit's
//     bytecode SourcePC. Every native→Go transition goes through an exit, so every suspended native
//     segment, and the one running the constructor, is found there. The emulator's entries are the
//     same, one frame each.
//   - a BYTECODE segment (one vm.dispatch invocation) keeps its running frame in vm.activeFrame, and
//     when it calls out to Go it publishes which instruction is making the call (pubCall →
//     callIPFrame/callIP). A dispatch entered from Go records what was active when it started
//     (stackSeg), because the interrupted loop's frame and pc are Go locals no walk can reach.
//
// Registry entries and stack segments interleave: a seg records the registry depth at its entry, so
// an exit at or above it happened inside that dispatch (a native callee of it) and is newer.
//
// The top bytecode frame of an error the engine raises itself (a TypeError from a property read) is
// captured before that instruction is known — the op did not call out, so nothing published it. The
// capture leaves the position open (stackFix), and dispatch's catch, which does know the throwing
// instruction, fills it in (applyStackFix).

// stackSeg is what a dispatch entered from Go interrupted: the active bytecode frame and function,
// the call it was making (ipFrame == frame, else unknown), and the parked-exit registry depth.
type stackSeg struct {
	frame     mem.Ref
	fn        uint32
	ipFrame   mem.Ref
	ip        int32
	exitTop   uint32
	dispFrame mem.Ref
	dispPC    int
}

// traceFrame is one reported frame: a flat function id and the bytecode instruction the frame is at
// (-1 when unknown), the receiver and the function object it ran with (undefined when it has none),
// and its frame flags. A walk also gives the activation's frame (0 for one with none of its own); a
// kept trace does not keep it.
type traceFrame struct {
	fn     uint32
	ip     int32
	recv   value.Value
	fnObj  value.Value
	flags  uint32
	frame  mem.Ref
	native bool // frame runs machine code (frameCaller)
}

const (
	frameConstruct uint32 = 1 << iota // a [[Construct]]
	// frameStrict: the frame's function is strict, or a frame above it is (V8's poisoning), so the
	// stack trace API exposes neither its receiver nor its function.
	frameStrict
)

// stackFix is a capture whose top frame's instruction was not known: obj is the error, frame the
// bytecode frame it was captured in, whose instruction dispatch's catch writes into obj's trace.
type stackFix struct {
	obj   uint32
	frame mem.Ref
}

// InternalScriptName is the script name a host gives code that must not appear in stack traces (an
// embedding's own JS helpers): its frames are skipped, as V8 skips its builtins' frames.
const InternalScriptName = "<warp internal>"

// stackWalkMax bounds one walk: a corrupt link must end a trace, never loop it.
const stackWalkMax = 1 << 16

// pendingHost is a host call from native code (hostCall) whose bookkeeping waits until something
// reads it: the handoff exit the collector and stack traces walk, its caller's stack segment and deopt
// frame, and the running activation (activeFrame, callIP and the rest), which an eager call sets to the
// caller. A builtin that captures no stack, runs no code and does not collect never needs any of it,
// and most builtins do none of that. Whatever reads or pushes one of them flushes first (flushHost),
// and sees what an eager call would have left.
type pendingHost struct {
	set   bool
	how   pendHow
	frame mem.Ref
	idx   int
	ip    uint32
	// A lazy call's (pendLazy) own: the callee's function cell, receiver, module, realm saves and stack top,
	// whether it constructs, and the frame mark, function cell and builtin calls (hostActs) it replaces
	// once its activation is made (activateHost).
	cell    uint32
	this    value.Value
	ctor    bool
	mid     int
	realm   int
	sp      uint64
	markOld uintptr
	cellOld uint32
	actsOld int
}

// pendHow is what made a pending host call, and so what flushing it makes of its activation.
type pendHow uint8

const (
	pendEager     pendHow = iota // hostCall: its host activation made when the call is
	pendParked                   // the driver made the handoff's exit
	pendFast                     // a fast variant's call (GoCall), whose activation and code are vm.fast's
	pendLazy                     // a call GoCall makes in place, its host activation made when read
	pendLazyAwake                // pendLazy with its host activation made (activateHost)
)

// hostSave is what a flushed host call (flushHost) replaced, which endHost puts back.
type hostSave struct {
	activeFrame, callIPFrame, dispFrame mem.Ref
	activeFunc                          uint32
	callIP                              int32
	dispPC                              int
	exit                                uint32
	pushed                              bool
	segs, deopts                        int
	// A lazy call (pendLazy) keeps what its return puts back: the stack top, running activation and module, the realm saves and frame mark.
	sp, cur        uint64
	mid, realmMark int
	markOld        uintptr
	cellOld        uint32
	actsOld        int
	found          hostFound // what the call found (foundSince)
}

// flushHost makes the pending host call's bookkeeping, if one is pending (makeHost).
func (vm *VM) flushHost() {
	if vm.pendHost.set {
		vm.makeHost()
	}
}

// activateHost makes a lazy pending call's (pendLazy) host activation the innermost: its frame mark,
// where the stack top stood when it was made, and its function cell replace the enclosing activation's,
// which the call's return gives back; a call of no function (goProxyGet) keeps the enclosing cell. What
// sets either (enterHostActivation, then the host call that follows it) makes it first.
func (vm *VM) activateHost() {
	if p := &vm.pendHost; p.set && p.how == pendLazy {
		p.how, p.markOld, p.cellOld, p.actsOld = pendLazyAwake, vm.hostFrameMark, vm.hostCell, vm.pushHostAct(p.cell, p.this, p.ctor)
		vm.hostFrameMark = uintptr(p.sp) - vm.mem.StackBase()
		if p.cell != 0 {
			vm.hostCell = p.cell
		}
	}
}

// runningHostCell is the function cell of the host function running: a lazy pending call's own, until
// its activation is made.
func (vm *VM) runningHostCell() uint32 {
	if p := &vm.pendHost; p.set && p.how == pendLazy && p.cell != 0 {
		return p.cell
	}
	return vm.hostCell
}

// makeHost makes the pending host call's bookkeeping: its handoff exit, its caller's segment and
// deopt frame, and its activation the running one.
func (vm *VM) makeHost() {
	p := &vm.pendHost
	frame, idx, ip, parked := p.frame, p.idx, p.ip, p.how == pendParked
	lazy := p.how >= pendLazy
	if lazy {
		vm.activateHost()
	}
	p.set = false
	if p.how == pendFast {
		// The call's return ends what this makes (fastRestore).
		l := &vm.fast
		frame, idx, ip, parked = mem.Ref(uint32(l.cur)), int(uint32(l.cur>>32)), load.HandoffPC(l.code), false
		l.flushed, l.saves, l.lifted = true, len(vm.hostSaves), vm.hostLifted
	}
	s := hostSave{activeFrame: vm.activeFrame, callIPFrame: vm.callIPFrame, dispFrame: vm.dispFrame, activeFunc: vm.activeFunc,
		callIP: vm.callIP, dispPC: vm.dispPC, segs: len(vm.stackSegs), deopts: len(vm.deoptFrames),
	}
	if lazy {
		s.sp, s.cur, s.mid, s.realmMark, s.markOld = p.sp, uint64(frame)|uint64(idx)<<32, p.mid, p.realm, p.markOld
		s.cellOld, s.actsOld = p.cellOld, p.actsOld
	}
	s.found = vm.hostFound()
	if !parked {
		s.exit, s.pushed = vm.nat.PushHandoffExit(uint32(frame), idx, int32(ip)), true
	}
	vm.stackSegs = append(vm.stackSegs, stackSeg{frame: s.activeFrame, fn: s.activeFunc, ipFrame: s.callIPFrame, ip: s.callIP,
		exitTop: vm.exitDepth(), dispFrame: s.dispFrame, dispPC: s.dispPC})
	vm.deoptFrames = append(vm.deoptFrames, deoptFrame{frame: frame, slots: vm.nat.Fns[idx].Slots})
	vm.hostSaves = append(vm.hostSaves, s)
	vm.dispFrame = 0
	vm.activeFrame, vm.activeFunc = frame, uint32(idx)
	vm.callIPFrame, vm.callIP = frame, int32(ip)
}

// endHost ends the host calls flushed past n saves (flushHost): their bookkeeping goes, and what
// they replaced comes back.
func (vm *VM) endHost(n int) {
	s := vm.hostSaves[n]
	vm.hostSaves = vm.hostSaves[:n]
	vm.activeFrame, vm.callIPFrame, vm.dispFrame, vm.activeFunc = s.activeFrame, s.callIPFrame, s.dispFrame, s.activeFunc
	vm.callIP, vm.dispPC = s.callIP, s.dispPC
	vm.stackSegs = vm.stackSegs[:min(s.segs, len(vm.stackSegs))]
	vm.deoptFrames = vm.deoptFrames[:min(s.deopts, len(vm.deoptFrames))]
	if s.pushed {
		vm.nat.PopExit(s.exit)
	}
}

func (vm *VM) pushStackSeg(frame mem.Ref, fn uint32) {
	vm.flushHost()
	vm.stackSegs = append(vm.stackSegs, stackSeg{frame: frame, fn: fn, ipFrame: vm.callIPFrame, ip: vm.callIP, exitTop: vm.exitDepth(),
		dispFrame: vm.dispFrame, dispPC: vm.dispPC})
	vm.callIPFrame, vm.dispFrame = 0, 0
}

// popStackSegTo drops the segments from n up and restores the fields segment n saved, also when a
// panic skipped the pops of segments pushed above it.
func (vm *VM) popStackSegTo(n int) {
	vm.pendHost.set = false
	s := vm.stackSegs[n]
	vm.stackSegs = vm.stackSegs[:n]
	vm.callIPFrame, vm.callIP, vm.dispFrame, vm.dispPC = s.ipFrame, s.ip, s.dispFrame, s.dispPC
}

func (vm *VM) popStackSeg() {
	vm.pendHost.set = false
	if n := len(vm.stackSegs); n > 0 {
		s := vm.stackSegs[n-1]
		vm.stackSegs = vm.stackSegs[:n-1]
		vm.callIPFrame, vm.callIP, vm.dispFrame, vm.dispPC = s.ipFrame, s.ip, s.dispFrame, s.dispPC
	}
}

// pushCtorRoot records frame as one Go constructs a function in, returning the depth to drop back to.
func (vm *VM) pushCtorRoot(frame mem.Ref) int {
	n := len(vm.ctorRoots)
	vm.ctorRoots = append(vm.ctorRoots, frame)
	return n
}

// dropCtorRoots drops the frames recorded from depth n up, also those a panic left above it.
func (vm *VM) dropCtorRoots(n int) { vm.ctorRoots = vm.ctorRoots[:min(n, len(vm.ctorRoots))] }

// frameIP is the instruction bytecode frame (of flat function fn) stands at, from the call it published or
// the instruction its dispatch is stepping; -1 when neither names it.
func (vm *VM) frameIP(frame mem.Ref, fn uint32, ipFrame mem.Ref, ip int32, dispFrame mem.Ref, dispPC int) int32 {
	switch frame {
	case 0:
		return -1
	case ipFrame:
		return ip
	case dispFrame:
		if dispPC >= 0 {
			return int32((dispPC-int(vm.protoRef(fn).Entry))/bytecode.InstrSize - 1)
		}
	}
	return -1
}

// pubCall publishes that bytecode frame is calling out to Go from the instruction just before pc (the
// dispatch loop has already advanced past it). The caller clears callIPFrame when the call returns.
func (vm *VM) pubCall(frame mem.Ref, pc, entry int) {
	vm.callIPFrame, vm.callIP = frame, int32((pc-entry)/bytecode.InstrSize-1)
}

// exitDepth is the parked-exit registry's current top (0 when it does not exist yet).
func (vm *VM) exitDepth() uint32 {
	if vm.nat.ExitStack == 0 {
		return 0
	}
	return vm.readU32(vm.nat.ExitStack, shared.ExitTopOff)
}

// parkedExit is one registry entry, decoded.
type parkedExit struct {
	off   uint32
	frame uint32
	fn    uint32
	pc    int32
}

// parkedExits decodes the registry, oldest first; nil when it is absent or poisoned (a trace then
// simply lacks the native segments).
func (vm *VM) parkedExits() []parkedExit {
	es := vm.nat.ExitStack
	if es == 0 {
		return nil
	}
	top := vm.readU32(es, shared.ExitTopOff)
	if top == shared.PoisonTop {
		return nil
	}
	var out []parkedExit
	for off := uint32(shared.ExitHdrSize); off < top; {
		w0 := vm.mem.ReadU64(mem.Ref(es), int(off))
		w1 := vm.mem.ReadU64(mem.Ref(es), int(off)+8)
		w2 := vm.mem.ReadU64(mem.Ref(es), int(off)+16)
		out = append(out, parkedExit{off: off, frame: uint32(w0), fn: uint32(w0 >> 32), pc: int32(uint32(w2)) - 1})
		off += uint32(shared.ExitEntrySize + 16*int(w1>>32))
	}
	return out
}

// inStack reports whether frame is a mem-stack frame (not a generator's heap frame).
func (vm *VM) inStack(frame mem.Ref) bool {
	sp := uintptr(vm.mem.ReadUint64(mem.HdrStackSP))
	return uintptr(frame) < sp && uintptr(frame) >= sp-vm.mem.StackUsed()
}

// frameCaller is the frame that called frame, of flat function fn and running machine code when
// native, with its function, the instruction the call stands at and whether it runs machine code; ok
// is false for an activation Go entered. A caller in the stack sits below its callee; a generator's
// or async function's heap frame calls from wherever the heap put it.
func (vm *VM) frameCaller(frame mem.Ref, fn uint32, native bool) (caller mem.Ref, cfn uint32, ip int32, cnative, ok bool) {
	if !vm.inStack(frame) {
		// A heap frame (generator / async body) is entered from Go, but for the first segment of an async
		// call machine code made, whose caller goes on, as a synchronous caller does.
		acct := mem.Ref(0)
		if native {
			acct = vm.asyncCharge(frame, int(fn))
		}
		if acct == 0 {
			return 0, 0, 0, false, false
		}
		c := vm.mem.ReadUint64(acct + jitcore.AsyncCallCaller)
		cfn = uint32(c >> 32)
		return mem.Ref(uint32(c)), cfn, int32(vm.nativePCAt(int(cfn), int(uint32(vm.mem.ReadUint64(acct+jitcore.AsyncCallSite))))), true, true
	}
	if native {
		nf := vm.nativeFn(int(fn))
		if nf == nil {
			return 0, 0, 0, false, false
		}
		c, f, off, _ := vm.readNativeCallRecord(frame, nf.NumRegs)
		if _, osr := vm.osrRecord(frame); !osr || uint32(f) != shared.SentinelFunc {
			if c == 0 || uint32(f) == shared.SentinelFunc || c >= frame && vm.inStack(c) {
				return 0, 0, 0, false, false
			}
			return c, uint32(f), int32(vm.nativePCAt(f, off)), true, true
		}
	}
	c, retFunc, retPC, _ := vm.bytecodeCallRecord(frame, fn)
	if c == 0 || retPC == 0 || retFunc == shared.SentinelFunc || c >= frame && vm.inStack(c) || int(retFunc) >= len(vm.fnMid) {
		return 0, 0, 0, false, false // a Go-entered root: bindArgsAndDispatch writes retPC 0
	}
	_, cnative = vm.deoptSlots(c)
	return c, retFunc, int32(vm.callerCallIP(retFunc, retPC)), cnative, true
}

// constructsAt reports whether instruction ip of flat function fn is a [[Construct]]: new or super().
func (vm *VM) constructsAt(fn uint32, ip int32) bool {
	p := vm.protoRef(fn)
	if ip < 0 || uint32(ip)*bytecode.InstrSize >= p.Length {
		return false
	}
	op, _, _, _ := bytecode.DecodeAt(vm.modules[vm.fnRefMid(fn)].art.Code, int(p.Entry)+int(ip)*bytecode.InstrSize)
	switch op {
	case bytecode.OpConstruct, bytecode.OpConstructSpread, bytecode.OpSuperCall, bytecode.OpSuperCallSpread, bytecode.OpSuperCallT:
		return true
	}
	return false
}

// traceFrameOf is frame, of flat function fn at instruction ip, as a trace keeps it: with the receiver
// and the function it runs. Top-level code runs no function object, and V8 calls eval code with no
// receiver, which a sloppy callee takes as the global object.
func (vm *VM) traceFrameOf(frame mem.Ref, fn uint32, ip int32, construct bool) traceFrame {
	p := vm.protoRef(fn)
	f := traceFrame{fn: fn, ip: ip, recv: vm.readThis(frame, p.NumRegs), fnObj: vm.readFuncObj(frame, p.NumRegs), frame: frame}
	if !f.fnObj.IsFunction() || vm.fnRefIdx(fn) == 0 {
		f.fnObj = value.Undefined
	}
	if vm.fnRefIdx(fn) == 0 && vm.modules[vm.fnRefMid(fn)].isEval() {
		f.recv = value.Undefined
		if !p.Strict {
			f.recv = value.NewObject(vm.globalObj)
		}
	}
	if f.recv.IsMissing() {
		f.recv = value.Undefined // a derived constructor's before super()
	}
	if construct {
		f.flags |= frameConstruct
	}
	if frame != 0 && frame == vm.evalResolve {
		f.flags |= frameEvalResolve
	}
	return f
}

// walkStack reports the live JS frames, innermost first, to emit until it returns false. The
// returned frame is the bytecode frame the innermost frame was taken from when its instruction was
// unknown (0 otherwise) — the stackFix candidate.
func (vm *VM) walkStack(emit func(traceFrame) bool) (openTop mem.Ref) {
	if h := &vm.hostIntr; h.top != nil {
		return vm.walkStackFrom(h.topRef, *h.top, emit)
	}
	return vm.walkStackFrom(0, traceFrame{}, emit)
}

// walkStackFrom is walkStack from a native frame running in place, topRef, that no exit or
// segment names: a loop's yield exit, which parks nothing.
func (vm *VM) walkStackFrom(topRef mem.Ref, top traceFrame, emit func(traceFrame) bool) (openTop mem.Ref) {
	vm.flushHost()
	seen := map[mem.Ref]bool{}
	first := true
	// The builtin calls yet to show are hostActs[actLo..actHi]; each waits for the host frames newer
	// than it, nextHF being the newest host frame not yet shown.
	nextHF, actHi, actLo := len(vm.hostFrames)-1, -1, 0
	showActs := func(above int) bool {
		for ; actHi >= actLo && vm.hostActs[actHi].hf > above; actHi-- {
			first = false
			if !vm.emitBuiltin(vm.hostActs[actHi], emit) {
				return false
			}
		}
		return true
	}
	chain := func(frame mem.Ref, fn uint32, ip int32, native bool) bool {
		for n := 0; n < stackWalkMax; n++ {
			if int(fn) >= len(vm.fnMid) || seen[frame] {
				return true
			}
			seen[frame] = true
			first = false
			caller, cfn, cip, cnative, ok := vm.frameCaller(frame, fn, native)
			construct := slices.Contains(vm.ctorRoots, frame)
			executor := ok && native && vm.kernelExecutor(frame, fn)
			if ok && !executor {
				construct = vm.constructsAt(cfn, cip)
			}
			t := vm.traceFrameOf(frame, fn, ip, construct)
			if vm.isKernelCont(fn) {
				t = vm.kernelContTrace(frame)
			}
			t.native = native
			if !vm.emitInlined(t, emit) {
				return false
			}
			if g, found := vm.genStepFrame(frame, fn, native); found && !emit(g) {
				return false
			}
			if !ok { // the segment's Go-entered root, under the builtin that entered it
				act, at, found := vm.enteringBuiltin(frame)
				switch {
				case !found && vm.drainedFinally(t.fnObj):
					return vm.emitBuiltin(hostAct{cell: vm.objInternal(vm.boundHosts[bhFinallyThunk].Ref()), this: value.Undefined}, emit)
				case !found:
					return true
				case at < 0:
					return vm.emitBuiltin(act, emit)
				}
				if !showActs(-1) {
					return false
				}
				actHi, actLo = at, vm.builtinRun(at)
				return showActs(nextHF)
			}
			if executor && !vm.emitBuiltin(hostAct{cell: vm.objInternal(vm.promiseCtor.Ref()), this: value.Undefined, ctor: true}, emit) {
				return false
			}
			if cf, found := vm.callFrame(caller, cfn, cip); found && !emit(cf) {
				return false
			}
			frame, fn, ip, native = caller, cfn, cip, cnative
		}
		return true
	}

	if topRef != 0 && !chain(topRef, top.fn, top.ip, true) {
		return openTop
	}
	if topRef == 0 && vm.directBuiltin() {
		actHi = len(vm.hostActs) - 1
		actLo = vm.builtinRun(actHi)
		if !showActs(nextHF) {
			return openTop
		}
	}
	exits := vm.parkedExits()
	segs := vm.stackSegs
	k, e := len(segs)-1, len(exits)-1
	cur, curFn := vm.activeFrame, vm.activeFunc
	curIP := vm.frameIP(cur, curFn, vm.callIPFrame, vm.callIP, vm.dispFrame, vm.dispPC)
	hostLevel := -1
	for {
		var segTop uint32
		if k >= 0 {
			segTop = segs[k].exitTop
		}
		if hostLevel != k+1 {
			hostLevel = k + 1
			for i := len(vm.hostFrames) - 1; i >= 0; i-- {
				if h := vm.hostFrames[i]; h.level == hostLevel {
					if !showActs(i) {
						return openTop
					}
					first = false
					if h.gen != 0 {
						f := vm.asyncFrame(h.gen)
						f.flags &^= frameAsync
						if !emit(f) {
							return openTop
						}
						continue
					}
					flags := frameHostCall
					if vm.hostFrameMods[h.fn&^hostFrameBit].hostConstruct {
						flags |= frameConstruct
					}
					if !emit(traceFrame{fn: h.fn, ip: -1, recv: h.this, fnObj: h.fnObj, flags: flags}) {
						return openTop
					}
				}
			}
			for nextHF >= 0 && vm.hostFrames[nextHF].level >= hostLevel {
				nextHF--
			}
			if !showActs(nextHF) {
				return openTop
			}
		}
		if e >= 0 && exits[e].off >= segTop {
			x := exits[e]
			e--
			if !chain(mem.Ref(x.frame), x.fn, x.pc, true) {
				return openTop
			}
			continue
		}
		if k < 0 {
			return openTop
		}
		if cur != 0 {
			if first && curIP < 0 {
				openTop = cur
			}
			_, native := vm.deoptSlots(cur)
			if !chain(cur, curFn, curIP, native) {
				return openTop
			}
		}
		s := segs[k]
		k--
		cur, curFn = s.frame, s.fn
		curIP = vm.frameIP(s.frame, s.fn, s.ipFrame, s.ip, s.dispFrame, s.dispPC)
	}
}

// stackTraceLimit reads the running realm's Error.stackTraceLimit as V8 does: a Number, floored and
// clamped at 0 (so Infinity keeps every frame); anything else means "capture nothing" (ok false).
// It reads the own data property only, never running a getter from inside an Error's construction.
func (vm *VM) stackTraceLimit() (limit int, ok bool) {
	proto := vm.errProtos["Error"]
	if proto == 0 {
		return 0, false
	}
	ctor, found := vm.ownDataValue(proto, "constructor")
	if !found || !ctor.IsObjectLike() {
		return 0, false
	}
	v, found := vm.ownDataValue(ctor.Ref(), "stackTraceLimit")
	if v.IsSmi() {
		v = v.SmiToNumber()
	}
	if !found || !v.IsNumber() {
		return 0, false
	}
	f := v.Number()
	switch {
	case math.IsNaN(f) || f <= 0:
		return 0, true
	case f >= stackWalkMax:
		return stackWalkMax, true
	}
	return int(f), true
}

// ownDataValue is objRef's own DATA property name, without running anything.
func (vm *VM) ownDataValue(objRef uint32, name string) (value.Value, bool) {
	k, err := vm.internPropKey(name)
	if err != nil {
		return value.Undefined, false
	}
	cell, off, flags, found := vm.ownEntry(objRef, k)
	if !found || flags&value.PropAccessor != 0 {
		return value.Undefined, false
	}
	return vm.entryValue(cell, off), true
}

// traceSkip is the frames a capture drops before it keeps any, as V8's FrameSkipMode: none, the
// first (first), or every frame up to and including the innermost activation of the function to,
// all of them when it has none.
type traceSkip struct {
	to    uint32
	first bool
}

// skipThrough is the skip V8 makes for caller (captureStackTrace's constructorOpt, an Error
// constructor's new.target): through caller's frame when caller is a function of its own (not bound,
// not a proxy), else the first frame, the builtin's own.
func (vm *VM) skipThrough(caller value.Value) traceSkip {
	if caller.IsFunction() {
		if cell := vm.objInternal(caller.Ref()); cell != 0 && vm.mem.Cell(mem.Ref(cell)).Tag == value.TagFuncCell {
			return traceSkip{to: caller.Ref()}
		}
	}
	return traceSkip{first: true}
}

// captureTrace collects up to limit reportable frames, past those skip drops (which count hidden
// frames too, as in V8).
//
// The running job's async frames follow the stack's (captureAsync), while there is room.
//
// openTop is walkStack's open top frame, and only when that frame is frames[0].
func (vm *VM) captureTrace(limit int, skip traceSkip) (frames []traceFrame, openTop mem.Ref) {
	skipping, skipFirst := skip.to != 0, skip.first
	walked, topKept := 0, false
	var strict uint32
	emit := func(f traceFrame) bool {
		walked++
		if skipFirst {
			skipFirst = false
			return true
		}
		if skipping {
			if f.fnObj.IsFunction() && f.fnObj.Ref() == skip.to {
				skipping = false
			}
			return true
		}
		if f.fn&hostFrameBit == 0 && !vm.frameVisible(f.fn, f.ip) {
			return true
		}
		if len(frames) >= limit {
			return false
		}
		topKept = topKept || walked == 1
		if vm.frameFnStrict(f) {
			strict = frameStrict
		}
		f.flags |= strict
		frames = append(frames, f)
		return true
	}
	openTop = vm.walkStack(emit)
	if len(frames) < limit {
		vm.captureAsync(emit)
	}
	if skipping {
		frames = nil
	}
	if !topKept {
		openTop = 0
	}
	return frames, openTop
}

// frameVisible hides the frames of a host's internal helper scripts (InternalScriptName), and a
// module's top level at ip while it has not reached its body. V8 evaluates the modules a module
// requests before it runs the module (InnerModuleEvaluation), so no frame of the module is on the
// stack then. This engine's module <main> requests them from its prologue.
func (vm *VM) frameVisible(fn uint32, ip int32) bool {
	m := vm.modules[vm.fnRefMid(fn)]
	if m.art.SourceName == InternalScriptName {
		return false
	}
	return ip < 0 || vm.fnRefIdx(fn) != 0 || ip >= m.bodyStart()
}

// bodyStart is the instruction index where the module's <main> starts its body: past the prologue
// that requests its dependencies, OpGenStart, and the loop after it that awaits the pending ones (the
// compiler's module prologue). 0 for code that requests no module.
func (m *module) bodyStart() int32 {
	if m.bodyStartSet {
		return m.bodyStartAt
	}
	m.bodyStartSet = true
	if m.art.ModuleRecord == nil || len(m.art.ModuleRecord.Requested) == 0 || len(m.art.Funcs) == 0 {
		return 0
	}
	main := &m.art.Funcs[0]
	code := m.art.Code[main.Entry : main.Entry+main.Length]
	n := int32(len(code) / bytecode.InstrSize)
	start := int32(-1)
	for i := int32(0); i < n; i++ {
		op, _, _, _ := bytecode.DecodeAt(code, int(i)*bytecode.InstrSize)
		if start < 0 {
			if op == bytecode.OpGenStart {
				start = i + 1
				m.bodyStartAt = start
			}
			continue
		}
		if op == bytecode.OpJump && int32(bytecode.TargetAt(code, int(i)*bytecode.InstrSize)/bytecode.InstrSize) == start {
			m.bodyStartAt = i + 1
			break
		}
	}
	return m.bodyStartAt
}

// StackFrame is one frame of a stack trace: its function's name ("" for top-level and anonymous
// code), the script it is in as a trace names it and that script's id (V8's StackFrame::GetScriptId),
// and the 1-based line and column (0 when unknown). IsEval is V8's StackFrame::IsEval: the code is
// eval's or a Function's body.
type StackFrame struct {
	FunctionName string
	ScriptName   string
	ScriptID     int
	Line, Column int
	IsEval       bool
}

// frameInfo is what a trace shows of frame f, its function named as V8's StackFrame::GetFunctionName
// names it.
func (vm *VM) frameInfo(f traceFrame) StackFrame {
	m, _ := vm.frameProto(f)
	sf := StackFrame{FunctionName: vm.frameFunctionName(f), ScriptName: scriptDisplayName(m.resourceName()),
		ScriptID: m.scriptID}
	sf.Line, sf.Column = vm.frameLineCol(f)
	return sf
}

// frameLineCol is where frame f runs, 1-based; 0, 0 when unknown.
func (vm *VM) frameLineCol(f traceFrame) (line, col int) {
	m, _ := vm.frameProto(f)
	if m.hostLine != 0 {
		return m.hostLine, m.hostColumn
	}
	if f.ip >= 0 && m.art.Source != "" {
		if pos, ok := vm.frameSourcePos(f); ok {
			return m.lineCol(int(pos) - 1)
		}
	}
	return 0, 0
}

// renderFrames formats frames the way V8 does: "\n    at name (file:line:col)", or
// "\n    at file:line:col" for top-level and anonymous code.
func (vm *VM) renderFrames(frames []traceFrame) string {
	var b strings.Builder
	for _, f := range frames {
		b.WriteString("\n    at ")
		b.WriteString(vm.renderFrame(f))
	}
	return b.String()
}

// renderFrame is one frame of a stack as V8's SerializeJSStackFrame writes it: "name (file:line:col)",
// or "file:line:col" for top-level and anonymous code; an eval's origin leads its location. An async
// frame's line starts "async ", and a promise combinator's is "async Promise.all (index 1)".
func (vm *VM) renderFrame(f traceFrame) string {
	var prefix string
	if f.flags&frameAsync != 0 {
		prefix = "async "
		if c := vm.combinatorName(f); c != "" {
			return prefix + "Promise." + c + " (index " + strconv.Itoa(int(f.ip)) + ")"
		}
	}
	sf := vm.frameInfo(f)
	loc := vm.frameLocation(f, sf)
	name := vm.frameName(f)
	if name == "" {
		return prefix + loc
	}
	return prefix + name + " (" + loc + ")"
}

// CurrentStack is the current call stack, innermost first, at most limit frames of it (V8's
// StackTrace::CurrentStackTrace). A frame of a script with no name (eval code, new Function) has
// ScriptName "", as V8's StackFrame::GetScriptName gives such a frame no name.
func (vm *VM) CurrentStack(limit int) []StackFrame {
	frames, _ := vm.liveFrames(limit)
	return vm.stackFrames(frames)
}

// IncumbentGlobal is the global object of the realm whose code is running: the realm of the
// innermost JS frame's function, or of its script for top-level code, as V8's
// Isolate::GetIncumbentContext is the context of the script that called into the host. With no JS
// frame, it is the running realm's.
func (vm *VM) IncumbentGlobal() value.Value {
	g := vm.globalObj
	if vm.realmsByGlobal != nil {
		vm.walkStack(func(f traceFrame) bool {
			if f.flags&frameBuiltin != 0 || f.fn&hostFrameBit != 0 || int(f.fn) >= len(vm.fnMid) {
				return true
			}
			if f.fnObj.IsFunction() {
				g = vm.functionRealmOrCurrent(f.fnObj)
			} else if m := vm.modules[vm.fnRefMid(f.fn)]; vm.realmsByGlobal[m.scopeObj] != nil {
				g = m.scopeObj
			}
			return false
		})
	}
	if g == 0 {
		return value.Undefined
	}
	return value.NewObject(g)
}

// scriptDisplayName is how a frame names the script it is in. The engine's own anonymous units
// (eval code, new Function, ShadowRealm evaluate, an unnamed Script) show as V8's "<anonymous>".
// resourceName is the name m's frames report.
func (m *module) resourceName() string {
	if m.resource != "" {
		return m.resource
	}
	return m.art.SourceName
}

// scriptName is V8's Script::name of m's script: "" for the engine's own units that have none (eval
// code, new Function, ShadowRealm evaluate), else resourceName's.
func (m *module) scriptName() string {
	if m.isEval() {
		return ""
	}
	switch n := m.resourceName(); n {
	case dynamicFunctionSource, "<ShadowRealm>":
		return ""
	default:
		return n
	}
}

func scriptDisplayName(name string) string {
	switch name {
	case "", "<eval>", "<Function>", "<ShadowRealm>":
		return "<anonymous>"
	}
	return name
}

// lineCol maps a byte offset in the module's source to a 1-based line and a 1-based column counted
// in UTF-16 code units, as V8 reports them, placed by the unit's ScriptOrigin offsets. The line table
// and the UTF-16 marks are built on first use.
func (m *module) lineCol(off int) (line, col int) {
	src := m.art.Source
	if off < 0 || off > len(src) {
		return 0, 0
	}
	if m.lineStarts == nil {
		m.buildPositions(src)
	}
	l := sort.Search(len(m.lineStarts), func(i int) bool { return m.lineStarts[i] > off }) - 1
	col = m.u16Offset(src, off) - m.u16Offset(src, m.lineStarts[l]) + 1
	if l == 0 {
		col += m.columnOffset
	}
	return l + 1 + m.lineOffset, col
}

// u16MarkStride is the bytes between UTF-16 marks: the most a column lookup decodes.
const u16MarkStride = 1024

type u16Mark struct{ pos, u16 int }

// buildPositions scans src once for its line starts and, unless it is all ASCII, its UTF-16 marks.
func (m *module) buildPositions(src string) {
	starts := []int{0}
	ascii := true
	for i := 0; i < len(src); i++ {
		switch c := src[i]; c {
		case '\n':
			starts = append(starts, i+1)
		case '\r':
			if i+1 < len(src) && src[i+1] == '\n' {
				i++
			}
			starts = append(starts, i+1)
		default:
			if c >= 0x80 {
				ascii = false
				if c == 0xE2 && i+2 < len(src) && src[i+1] == 0x80 && (src[i+2] == 0xA8 || src[i+2] == 0xA9) {
					i += 2 // U+2028 / U+2029 are line terminators too
					starts = append(starts, i+1)
				}
			}
		}
	}
	m.lineStarts = starts
	if ascii {
		return
	}
	marks := []u16Mark{{0, 0}}
	u16, next := 0, u16MarkStride
	for i := 0; i < len(src); {
		if i >= next {
			marks = append(marks, u16Mark{i, u16})
			next = i + u16MarkStride
		}
		r, n := utf8.DecodeRuneInString(src[i:])
		i += n
		u16++
		if r >= 0x10000 {
			u16++
		}
	}
	m.u16Marks = marks
}

// u16Offset is the UTF-16 offset of byte offset off in src.
func (m *module) u16Offset(src string, off int) int {
	if m.u16Marks == nil {
		return off
	}
	k := sort.Search(len(m.u16Marks), func(i int) bool { return m.u16Marks[i].pos > off }) - 1
	u16 := m.u16Marks[k].u16
	for s := src[m.u16Marks[k].pos:off]; s != ""; {
		if s[0] < utf8.RuneSelf {
			s = s[1:]
			u16++
			continue
		}
		r, n := utf8.DecodeRuneInString(s)
		s = s[n:]
		u16++
		if r >= 0x10000 {
			u16++
		}
	}
	return u16
}

// errorStackData is the [[ErrorData]] value for a new error: the trace of the stack it is made on
// (callsite.go), or True when Error.stackTraceLimit says to capture none. When messages keep a
// stack trace, the frames of the error's detailed one go in its errorDetailKey (messagestack.go).
func (vm *VM) errorStackData(obj uint32, skip traceSkip) (value.Value, error) {
	// A newer capture supersedes a pending fix: the older error is not the one about to be thrown, and
	// once collected its ref may be this error's.
	vm.stackFix = stackFix{}
	limit, ok := vm.stackTraceLimit()
	if !ok {
		if !vm.captureDetail {
			return value.True, nil
		}
		frames, openTop := vm.liveFrames(vm.detailLimit)
		if openTop != 0 {
			vm.stackFix = stackFix{obj: obj, frame: openTop}
		}
		return value.True, vm.keepDetail(obj, frames)
	}
	frames, openTop := vm.captureTrace(vm.detailCapture(limit), skip)
	if vm.captureDetail {
		if err := vm.keepDetail(obj, frames); err != nil {
			return value.Undefined, err
		}
	}
	trace, err := vm.newTrace(frames[:min(limit, len(frames))])
	if err != nil {
		return value.Undefined, err
	}
	if openTop != 0 && len(frames) > 0 {
		vm.stackFix = stackFix{obj: obj, frame: openTop}
	}
	return trace, nil
}

// applyStackFix gives the error of an open capture (errorStackData) its top frame's instruction, once
// dispatch's catch knows which instruction threw it. Anything else thrown just drops the pending fix.
func (vm *VM) applyStackFix(thrown value.Value, frame mem.Ref, ip int) {
	fix := vm.stackFix
	vm.stackFix = stackFix{}
	if !thrown.IsObjectLike() || thrown.Ref() != fix.obj || frame != fix.frame {
		return
	}
	if vm.captureDetail {
		vm.fixDetail(fix.obj, frame, int32(ip))
	}
	if trace, _, ok := vm.privateSlot(fix.obj, errorDataKey); ok && trace.IsObjectLike() {
		switch frames := vm.traceFrames(trace); {
		case len(frames) == 0: // the detailed trace's capture
		case frames[0].fn&hostFrameBit == 0 && len(inlineRunsAt(vm.protoRef(frames[0].fn), int32(ip))) > 0:
			frames[0].frame = frame
			vm.inlineStackFix(thrown, frames, int32(ip))
		default:
			vm.defineIndexValue(trace, value.Number(1), value.Number(float64(ip))) // frame 0's instruction; a number allocates nothing
		}
	}
}

// inlineStackFix is applyStackFix for a top frame that turned out to run inlined calls: its trace
// becomes frames with the frames of those calls above the top one, a builtin's poisoning those under
// it, as captureTrace would have made it.
func (vm *VM) inlineStackFix(thrown value.Value, frames []traceFrame, ip int32) {
	out := vm.atInstr(frames, ip)
	n := len(out) - len(frames) + 1
	var strict uint32
	for i := range out[:n] {
		if vm.frameFnStrict(out[i]) {
			strict = frameStrict
		}
		out[i].flags = out[i].flags&^frameStrict | strict
	}
	for i := range out[n:] {
		out[n+i].flags |= strict
	}
	if limit, ok := vm.stackTraceLimit(); ok && len(out) > limit {
		out = out[:limit]
	}
	locals := vm.PushHostLocal(thrown)
	if trace, err := vm.newTrace(out); err == nil {
		vm.setPrivateSlot(thrown.Ref(), errorDataKey, trace)
	}
	vm.TruncateHostLocals(locals)
}

// atInstr is frames with the top one, whose activation is frames[0].frame, at instruction ip: the
// frames of the calls it runs inlined there come above it (emitInlined).
func (vm *VM) atInstr(frames []traceFrame, ip int32) []traceFrame {
	top := frames[0]
	top.ip = ip
	var out []traceFrame
	vm.emitInlined(top, func(f traceFrame) bool {
		out = append(out, f)
		return true
	})
	return append(out, frames[1:]...)
}

// errorStackOf is `get Error.prototype.stack` for an object with [[ErrorData]]: undefined when it
// captured no frames, else its stack (callsite.go).
func (vm *VM) errorStackOf(this value.Value, data value.Value) (value.Value, error) {
	if !data.IsObjectLike() {
		return value.Undefined, nil // captured with a non-Number Error.stackTraceLimit: V8 has no stack
	}
	return vm.errorStack(this, data, errorStackKey)
}

// captureTraceFor is Error.captureStackTrace's trace: the frames below constructorOpt (all of them
// when it is a function that is not running), else below captureStackTrace's own; none when
// Error.stackTraceLimit is not a Number. When messages keep a stack trace, detail is the frames of
// the target's detailed one (messagestack.go).
func (vm *VM) captureTraceFor(ctorOpt value.Value) (trace value.Value, detail []traceFrame, err error) {
	limit, ok := vm.stackTraceLimit()
	if !ok {
		if vm.captureDetail {
			detail, _ = vm.liveFrames(vm.detailLimit)
		}
		trace, err = vm.newTrace(nil)
		return trace, detail, err
	}
	frames, _ := vm.captureTrace(vm.detailCapture(limit), vm.skipThrough(ctorOpt))
	if vm.captureDetail {
		detail = frames
	}
	trace, err = vm.newTrace(frames[:min(limit, len(frames))])
	return trace, detail, err
}

// NoSideEffectsToString is V8's Object::NoSideEffectsToString: a string for v that runs no JS, the
// one noSideEffectsToMaybeString makes, else "[object Tag]" by v's data @@toStringTag or its builtin
// tag.
func (vm *VM) NoSideEffectsToString(v value.Value) string {
	if s, ok := vm.noSideEffectsToMaybeString(v); ok {
		return s
	}
	ref := v.Ref()
	tag := vm.builtinTag(ref)
	if vm.symToStringTag != 0 {
		for r, depth := ref, 0; r != 0 && depth < 64; depth++ {
			var ok bool
			if r, ok = vm.skipInterceptor(r); !ok {
				break
			}
			if cell, off, flags, found := vm.ownEntry(r, vm.symToStringTag); found {
				if t := vm.entryValue(cell, off); flags&value.PropAccessor == 0 && t.IsString() {
					tag = vm.strContentBE(t.Ref())
				}
				break
			}
			r = vm.readU32(r, value.ObjProtoOff)
		}
	}
	return "[object " + tag + "]"
}

// noSideEffectsToMaybeString is V8's Object::NoSideEffectsToMaybeString: a primitive is its ToString
// (a Symbol its descriptive string); a proxy is NoSideEffectsToString of its target; a function is
// its source text, or V8's native rendering, shortened past 128 units; an error (to V8, anything with
// a captured stack, so Error.captureStackTrace's targets too), or an object whose toString is
// Error.prototype.toString, is "Name: message" from data properties; an object whose toString is
// Object.prototype.toString is "#<Ctor>" by its constructor's name. Any other object has none.
func (vm *VM) noSideEffectsToMaybeString(v value.Value) (string, bool) {
	if !v.IsObjectLike() {
		return vm.toString(v), true
	}
	ref := v.Ref()
	if cell := vm.objInternal(ref); cell != 0 && vm.mem.Cell(mem.Ref(cell)).Tag == value.TagProxy {
		for depth := 0; depth < 64; depth++ {
			cell := vm.objInternal(ref)
			if cell == 0 || vm.mem.Cell(mem.Ref(cell)).Tag != value.TagProxy {
				break
			}
			ref = vm.readU32(cell, value.ProxyTargetOff)
		}
		return vm.NoSideEffectsToString(value.NewObject(ref)), true
	}
	if s, ok := vm.functionText(ref); ok {
		return omitLong(s), true
	}
	dataString := func(name string) (string, bool) {
		if x, ok := vm.dataProperty(ref, name); ok && x.IsString() {
			return vm.strContentBE(x.Ref()), true
		}
		return "", false
	}
	toString, _ := vm.dataProperty(ref, "toString")
	if vm.hasErrorData(ref) || vm.hasCapturedTrace(ref) || vm.isRecordedHost(toString, vm.errToStringHosts) {
		name, _ := dataString("name")
		msg, _ := dataString("message")
		switch {
		case msg == "":
			return name, true
		case name == "":
			return msg, true
		}
		return name + ": " + msg, true
	}
	if vm.isRecordedHost(toString, vm.objToStringHosts) {
		if c, ok := vm.dataProperty(ref, "constructor"); ok && c.IsFunction() {
			if s := vm.functionName(c.Ref()); s != "" {
				return "#<" + s + ">", true
			}
		}
	}
	return "", false
}

// omitLong is a function's text as V8 puts it in a message: past 128 UTF-16 units, its first 111,
// "...<omitted>..." and its last 2.
func omitLong(s string) string {
	if len(s) <= 128 { // a string has at least as many bytes as UTF-16 units
		return s
	}
	u := wtf8.Decode(s)
	if len(u) <= 128 {
		return s
	}
	return wtf8.Encode(u[:111]) + "...<omitted>..." + wtf8.Encode(u[len(u)-2:])
}

// dataProperty is V8's JSReceiver::GetDataProperty: the value of the data property name found on
// ref's prototype chain, without running a getter (an accessor, or a proxy on the way, finds none;
// an intercepted object's interceptor is skipped).
func (vm *VM) dataProperty(ref uint32, name string) (value.Value, bool) {
	v, _, ok := vm.dataPropertyAt(ref, name)
	return v, ok
}

// dataPropertyAt is dataProperty and the object of ref's chain that holds the property.
func (vm *VM) dataPropertyAt(ref uint32, name string) (value.Value, uint32, bool) {
	k, err := vm.internPropKey(name)
	if err != nil {
		return value.Undefined, 0, false
	}
	for depth := 0; ref != 0 && depth < 64; depth++ {
		var ok bool
		if ref, ok = vm.skipInterceptor(ref); !ok {
			return value.Undefined, 0, false
		}
		if cell, off, flags, found := vm.ownEntry(ref, k); found {
			if flags&value.PropAccessor != 0 {
				return value.Undefined, 0, false
			}
			return vm.entryValue(cell, off), ref, true
		}
		ref = vm.readU32(ref, value.ObjProtoOff)
	}
	return value.Undefined, 0, false
}

// skipInterceptor is where a lookup that skips interceptors, as V8's LookupIterator does with
// PROTOTYPE_CHAIN_SKIP_INTERCEPTOR, goes on at ref: an intercepted object's target, which holds its
// own properties and prototype, else ref itself; ok is false at a proxy, where it finds nothing.
func (vm *VM) skipInterceptor(ref uint32) (uint32, bool) {
	t, h, isProxy := vm.proxyParts(ref)
	if !isProxy {
		return ref, true
	}
	if vm.interceptorOf(h) == nil {
		return 0, false
	}
	return t, true
}

// functionText is V8's Function::ToString of a function ref, ok false when ref is no function: a
// JS function's source text; a bound function's, or a builtin's, native rendering.
func (vm *VM) functionText(ref uint32) (string, bool) {
	cell := vm.objInternal(ref)
	if cell == 0 {
		return "", false
	}
	switch vm.mem.Cell(mem.Ref(cell)).Tag {
	case value.TagBound:
		return "function () { [native code] }", true
	case value.TagFuncCell:
		if vm.readU32(cell, value.FuncKindOff) == value.FuncKindJS {
			if fp := vm.protoRef(vm.readU32(cell, value.FuncTargetOff)); fp.SourceText != "" {
				return fp.SourceText, true
			}
		}
		return "function " + vm.functionName(ref) + "() { [native code] }", true
	}
	return "", false
}

// functionName is the name a function was made with (V8's SharedFunctionInfo name): a JS function's
// declared or inferred name, a builtin's own data "name".
func (vm *VM) functionName(ref uint32) string {
	cell := vm.objInternal(ref)
	if cell != 0 && vm.mem.Cell(mem.Ref(cell)).Tag == value.TagFuncCell && vm.readU32(cell, value.FuncKindOff) == value.FuncKindJS {
		return vm.protoRef(vm.readU32(cell, value.FuncTargetOff)).Name
	}
	if n, ok := vm.ownDataValue(ref, "name"); ok && n.IsString() {
		return vm.strContentBE(n.Ref())
	}
	return ""
}

// builtinTag is V8's JSReceiver::class_name of an object, read without running JS: the tag
// NoSideEffectsToString falls back to when no data @@toStringTag names one.
func (vm *VM) builtinTag(ref uint32) string {
	if isArr, _ := vm.isArray(value.NewObject(ref)); isArr {
		return "Array"
	}
	switch {
	case vm.isArgumentsObject(ref):
		return "Arguments"
	case vm.hasErrorData(ref):
		return "Error"
	case vm.isDateObject(ref):
		return "Date"
	}
	if _, ok := vm.regExpInternal(value.NewObject(ref)); ok {
		return "RegExp"
	}
	if prim, ok := vm.boxedPrimitive(ref); ok {
		switch {
		case prim.IsBool():
			return "Boolean"
		case prim.IsNumber():
			return "Number"
		case prim.IsString():
			return "String"
		case prim.IsBigInt():
			return "BigInt"
		case prim.IsSymbol():
			return "Symbol"
		}
	}
	if cell := vm.objInternal(ref); cell != 0 {
		switch vm.mem.Cell(mem.Ref(cell)).Tag {
		case value.TagTypedArray:
			return taCodecs[vm.readU32(cell, value.TAKindOff)].name
		case value.TagArrayBuffer:
			if vm.readU32(cell, value.ABFlagsOff)&value.ABShared != 0 {
				return "SharedArrayBuffer"
			}
			return "ArrayBuffer"
		case value.TagMapTable:
			return "Map"
		case value.TagSetTable:
			return "Set"
		case value.TagWeakMapTable:
			return "WeakMap"
		case value.TagWeakSetTable:
			return "WeakSet"
		case value.TagGenerator:
			return "Generator"
		}
	}
	return "Object"
}

// recordHost appends the host-table id of the function at obj[name] to ids.
func (vm *VM) recordHost(obj uint32, name string, ids *[]uint32) error {
	fn, err := vm.getMember(obj, name)
	if err != nil {
		return err
	}
	id := vm.readU32(vm.objInternal(fn.Ref()), value.FuncTargetOff)
	vm.keepHostID(id)
	*ids = append(*ids, id)
	return nil
}

// isRecordedHost reports whether fn is the host function of one of ids.
func (vm *VM) isRecordedHost(fn value.Value, ids []uint32) bool {
	if !fn.IsFunction() {
		return false
	}
	cell := vm.objInternal(fn.Ref())
	if cell == 0 || vm.mem.Cell(mem.Ref(cell)).Tag != value.TagFuncCell || vm.readU32(cell, value.FuncKindOff) != value.FuncKindHost {
		return false
	}
	id := vm.readU32(cell, value.FuncTargetOff)
	for _, h := range ids {
		if h == id {
			return true
		}
	}
	return false
}
