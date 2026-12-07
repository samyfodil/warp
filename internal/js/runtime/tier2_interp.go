package runtime

import (
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/tier2"
	"github.com/samyfodil/warp/internal/value"
)

// SetTier2InterpForTest runs every bytecode-tier activation the tier-2 builder takes through the
// tier-2 IR interpreter (tier2.Interp) instead, so a suite diffs the IR against the bytecode tier:
// each function is built without feedback at its first call, then again with the profile the
// interpreter recorded at its third call and after each deopt (at most three times). dump prints
// every function built. Tests only.
func SetTier2InterpForTest(on, dump bool) (restore func()) {
	saved, savedDump := tier2Hook, tier2Dump
	tier2Hook, tier2Dump = nil, dump
	if on {
		tier2Hook = tier2InterpRun
	}
	return func() { tier2Hook, tier2Dump = saved, savedDump }
}

var tier2Dump bool

// SetTier2InterpOSRForTest makes the interpreter hook (SetTier2InterpForTest) enter each function
// as an activation moving onto tier-2 code at a loop would: the bytecode tier runs it up to its
// first backward jump, and the IR built for an entry there (tier2.Options.OSR) runs the rest.
// Tests only.
func SetTier2InterpOSRForTest(on bool) (restore func()) {
	saved := tier2OSR
	tier2OSR = on
	return func() { tier2OSR = saved }
}

var tier2OSR bool

// tier2Stats counts what the interpreter hook did.
var tier2Stats struct {
	built, declined, runs, deopts, optimized atomic.Int64
	buildNanos, slowest                      atomic.Int64
	slowestName                              atomic.Value
}

const (
	tier2ProfileCalls = 3
	tier2MaxRebuilds  = 3
)

// tier2VMState is one VM's tier-2 state: the profile and each function's build.
type tier2VMState struct {
	osr  map[uint64]*tier2.Func // OSR builds by function and entry, nil = declined
	prof *tier2.Profile
	fns  map[uint32]*tier2FnState
	byFn map[uint32]*tier2.Fn
}

type tier2FnState struct {
	calls, rebuilds int
	declined        bool
	f               *tier2.Func
	withProfile     bool
}

// tier2Last is the state of the VM that ran last: one entry, so a suite of thousands of VMs keeps
// none of them alive. A VM that comes back after another starts over (a fresh profile).
var tier2Last struct {
	sync.Mutex
	vm *VM
	s  *tier2VMState
}

func tier2StateOf(vm *VM) *tier2VMState {
	tier2Last.Lock()
	defer tier2Last.Unlock()
	if tier2Last.vm != vm {
		tier2Last.vm = vm
		tier2Last.s = &tier2VMState{prof: tier2.NewProfile(), fns: map[uint32]*tier2FnState{}, byFn: map[uint32]*tier2.Fn{},
			osr: map[uint64]*tier2.Func{}}
	}
	return tier2Last.s
}

// fnOf is the tier-2 view of flat function ref.
func (s *tier2VMState) fnOf(vm *VM, ref uint32) *tier2.Fn {
	if f, ok := s.byFn[ref]; ok {
		return f
	}
	m := vm.modules[vm.fnRefMid(ref)]
	f := &tier2.Fn{Art: m.art, Idx: int(ref - m.fnBase), Ref: ref, Proto: vm.protoRef(ref)}
	s.byFn[ref] = f
	return f
}

func (s *tier2VMState) build(vm *VM, ref uint32, fs *tier2FnState, withProfile bool) {
	var fb tier2.Feedback
	if withProfile {
		fb = s.prof
	}
	t0 := time.Now()
	f, err := tier2.Build(s.fnOf(vm, ref), fb, tier2.DefaultOptions())
	if err == nil {
		err = tier2.Optimize(f)
	}
	el := int64(time.Since(t0))
	tier2Stats.buildNanos.Add(el)
	if el > tier2Stats.slowest.Load() {
		tier2Stats.slowest.Store(el)
		tier2Stats.slowestName.Store(s.fnOf(vm, ref).Proto.Name)
	}
	var d *tier2.Declined
	switch {
	case errors.As(err, &d):
		if tier2Dump {
			println(d.Error())
		}
		fs.declined = true
		tier2Stats.declined.Add(1)
	case err != nil:
		panic(err)
	default:
		if tier2Dump {
			println(f.String())
		}
		fs.f, fs.withProfile = f, withProfile
		tier2Stats.built.Add(1)
		if withProfile {
			tier2Stats.optimized.Add(1)
		}
	}
}

// tier2InterpRun is tier2Hook: the activation of funcRef in frame runs on the IR interpreter.
func tier2InterpRun(vm *VM, frame mem.Ref, funcRef uint32) (int, error, bool) {
	if vm.useNative {
		return 0, nil, false // the diff is against the bytecode tier; a native VM's loops move onto baseline code
	}
	s := tier2StateOf(vm)
	if tier2OSR {
		return tier2OSRRun(vm, frame, funcRef, s)
	}
	fs := s.fns[funcRef]
	if fs == nil {
		fs = &tier2FnState{}
		s.fns[funcRef] = fs
	}
	if fs.declined {
		return 0, nil, false
	}
	fs.calls++
	switch {
	case fs.f == nil:
		s.build(vm, funcRef, fs, false)
	case fs.calls == tier2ProfileCalls && !fs.withProfile:
		s.build(vm, funcRef, fs, true)
	}
	if fs.declined {
		return 0, nil, false
	}
	h := &tier2Host{vm: vm, s: s, frame: frame, ref: funcRef, proto: vm.protoRef(funcRef)}
	in := tier2.Interp{Prof: s.prof}
	tier2Stats.runs.Add(1)
	ip, err := in.Run(fs.f, h)
	if in.Deopts > 0 {
		tier2Stats.deopts.Add(int64(in.Deopts))
		if fs.rebuilds < tier2MaxRebuilds {
			fs.rebuilds++
			s.build(vm, funcRef, fs, true)
		}
	}
	return ip, err, true
}

// tier2OSRRun steps the activation of funcRef on the bytecode tier up to its first backward jump,
// then runs the rest on the IR built with that jump as its entry.
func tier2OSRRun(vm *VM, frame mem.Ref, funcRef uint32, s *tier2VMState) (int, error, bool) {
	fn := s.fnOf(vm, funcRef)
	j := -1
	for ip := 0; ip < fn.Len() && j < 0; ip++ {
		if op, _, _, _ := fn.Instr(ip); op.HasTarget() && op != bytecode.OpPushHandler && fn.Target(ip) <= ip {
			j = ip
		}
	}
	if j < 0 {
		return 0, nil, false
	}
	key := uint64(funcRef)<<32 | uint64(j)
	f, seen := s.osr[key]
	if !seen {
		opt := tier2.DefaultOptions()
		opt.OSR = j
		t0 := time.Now()
		var err error
		if f, err = tier2.Build(fn, s.prof, opt); err == nil {
			err = tier2.Optimize(f)
		}
		tier2Stats.buildNanos.Add(int64(time.Since(t0)))
		var d *tier2.Declined
		switch {
		case errors.As(err, &d):
			f = nil
			tier2Stats.declined.Add(1)
		case err != nil:
			panic(err)
		default:
			tier2Stats.built.Add(1)
		}
		s.osr[key] = f
	}
	if f == nil {
		return 0, nil, false
	}
	h := &tier2Host{vm: vm, s: s, frame: frame, ref: funcRef, proto: fn.Proto}
	// No backward jump comes before j: the steps only go forward, to j or out of the body.
	ip := 0
	for ip < j {
		if op, _, _, _ := fn.Instr(ip); op == bytecode.OpReturn || op == bytecode.OpThrow {
			return ip, nil, true
		}
		next, err := h.Step(ip)
		if err != nil {
			return ip, err, true
		}
		ip = next
	}
	if ip != j {
		return ip, nil, true
	}
	in := tier2.Interp{Prof: s.prof}
	tier2Stats.runs.Add(1)
	pc, err := in.Run(f, h)
	tier2Stats.deopts.Add(int64(in.Deopts))
	return pc, err, true
}

// tier2Host is tier2.Host over a bytecode-tier frame.
type tier2Host struct {
	vm    *VM
	s     *tier2VMState
	frame mem.Ref
	ref   uint32
	proto *bytecode.FuncProto
}

func (h *tier2Host) Reg(r uint16) value.Value           { return h.vm.getReg(h.frame, r) }
func (h *tier2Host) SetReg(r uint16, v value.Value)     { h.vm.setReg(h.frame, r, v) }
func (h *tier2Host) This() value.Value                  { return h.vm.readThis(h.frame, h.proto.NumRegs) }
func (h *tier2Host) Truthy(v value.Value) bool          { return h.vm.toBoolean(v) }
func (h *tier2Host) KindBit(v value.Value) uint         { return h.vm.kindBit(v) }
func (h *tier2Host) StrictEquals(v, w value.Value) bool { return h.vm.strictEquals(v, w) }

// Poll is the bytecode tier's check between instructions (dispatchLoop's), at a back edge.
func (h *tier2Host) Poll() error {
	vm := h.vm
	if vm.hostCallDepth == vm.hostLifted && vm.mem.HeapPressure() {
		vm.collect()
	}
	if vm.intrArmed || vm.profiling {
		if vm.deadlineTick++; vm.deadlineTick&8191 == 0 {
			if vm.mem.InterruptRequested() {
				return vm.interruptErr()
			}
			if vm.deadlinePassed() {
				return ErrDeadlineExceeded
			}
		}
	}
	return nil
}

func (h *tier2Host) Const(i int) value.Value {
	return value.FromPair(h.vm.mem.ReadSlot(h.vm.constSlot(uint32(i))))
}

func (h *tier2Host) FuncObj() value.Value { return h.vm.readFuncObj(h.frame, h.proto.NumRegs) }

func (h *tier2Host) UpvalBox(fn value.Value, i int) value.Value {
	return value.NewBox(h.vm.upvalBoxAt(h.vm.readU32(h.vm.objInternal(fn.Ref()), value.FuncUpvalsOff), uint16(i)))
}

func (h *tier2Host) ReadBox(box value.Value) value.Value { return h.vm.readBox(box.Ref()) }
func (h *tier2Host) WriteBox(box, v value.Value)         { h.vm.writeBox(box.Ref(), v) }

func (h *tier2Host) Step(ip int) (int, error) {
	var next int
	_, err := h.vm.dispatchSteps(h.frame, int(h.ref), int(h.proto.Entry)+ip*bytecode.InstrSize, h.vm.handlerSP(), &next)
	return next / bytecode.InstrSize, err
}

func (h *tier2Host) FnOf(v value.Value) (*tier2.Fn, bool) {
	vm := h.vm
	if !v.IsFunction() {
		return nil, false
	}
	cell := vm.objInternal(v.Ref())
	if cell == 0 || vm.mem.Cell(mem.Ref(cell)).Tag != value.TagFuncCell || vm.readU32(cell, value.FuncKindOff) != value.FuncKindJS {
		return nil, false
	}
	target := vm.readU32(cell, value.FuncTargetOff)
	if p := vm.protoRef(target); p.IsAsync || p.IsGenerator || p.IsClassCtor {
		return nil, false
	}
	return h.s.fnOf(vm, target), true
}

// Resume runs an inlined callee's frame that deopted: a fresh frame of fn holding regs, this and
// its function object, run on the bytecode tier from instruction pc to its return.
func (h *tier2Host) Resume(fn *tier2.Fn, pc int, regs []value.Value, this, fnObj value.Value) (value.Value, error) {
	vm, p := h.vm, fn.Proto
	f, err := vm.pushFrame(frameSlots(p))
	if err != nil {
		return value.Undefined, err
	}
	defer vm.mem.PopFrame(f)
	for r, v := range regs {
		vm.setReg(f, uint16(r), v)
	}
	vm.writeThis(f, p.NumRegs, this)
	if storesFuncObj(p) {
		vm.writeFuncObj(f, p.NumRegs, fnObj)
	}
	vm.writeCallRecord(f, p.NumRegs, h.frame, h.ref, 0, 0)
	base := vm.handlerSP()
	res, rerr := vm.dispatch(f, int(fn.Ref), int(p.Entry)+pc*bytecode.InstrSize, base)
	vm.setHandlerSP(base)
	return res, rerr
}
