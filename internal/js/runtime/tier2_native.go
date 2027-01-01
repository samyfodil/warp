//go:build arm64 || amd64

package runtime

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"sync"

	"github.com/samyfodil/warp/internal/baseline"
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/load"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/tier2"
	"github.com/samyfodil/warp/internal/value"
	shared "github.com/samyfodil/warp/internal/vm"
)

// tier2State is a VM's second tier (docs/74): its compiler, each flat function's state, and the
// compiles a background goroutine runs and publishes for the JS thread to install.
type tier2State struct {
	c baseline.Tier2Compiler
	// sync compiles on the JS thread at the tick that queues a function (SetTier2ForTest).
	sync      bool
	warm, hot uint32
	state     []uint8

	// cells is each warm function's feedback cell (baseline.Linker.SetRecording) and snaps the copies of
	// it each compile's code checks shapes against (tier2Feedback); returns counts the ticks of each
	// function with tier-2 code (tier2MaxReturns).
	cells   map[int]mem.Ref
	snaps   map[int][]mem.Ref
	returns map[int]int
	// deopts is each function's deopt counts (baseline.Tier2Request.Deopts) and deoptFlag the word code
	// sets past the limit (DeoptFlag), generic the instructions a function's next compile builds with no
	// guard, recompiles how many times it was compiled again for them.
	deopts     map[int]mem.Ref
	deoptFlag  mem.Ref
	generic    map[int][]bool
	recompiles map[int]int
	// waits counts the windows a warm function's recording body recorded nothing in (tier2MaxWaits).
	waits map[int]int
	// wentHot has the functions that ticked hot while their recording body still compiled: they are
	// hot for the profile record (saveProfiles) whether or not the body got installed.
	wentHot map[int]bool

	// stress is SetTier2DeoptStressForTest's n and stressCell its countdown's cell, 0 until a compile
	// needs it.
	stress     uint32
	stressCell mem.Ref

	mu      sync.Mutex
	queue   []*tier2Job
	done    []*tier2Job
	running bool

	// links is each function's baseline link, for compiles that may inline it, and exits the frames
	// each function's tier-2 code has Go push for its deopts (baseline.Deopt), numbered in order.
	links map[int]*tier2Link
	exits map[int][]baseline.Deopt
	// births is each function's inline births, numbered in order, and birthCells their sites' caches
	// (baseline.Tier2Request.Births); birthSpill is the cell their slow paths keep the registers in,
	// spilled slots of it roots while one collects (tier2Birth), 0 otherwise.
	births     map[int][]baseline.Birth
	birthCells map[int][]mem.Ref
	birthSpill mem.Ref
	spilled    int

	// stats' histograms are declines, reverts, deoptOps and refused.
	stats                                Tier2Stats
	declines, reverts, deoptOps, refused map[string]uint64
}

// Tier2Stats counts a VM's second-tier events.
type Tier2Stats struct {
	// Recording functions got warm and a body recording their sites' feedback.
	Recording uint64
	// Queued functions went hot; Installed got their tier-2 code, Declined kept their baseline code.
	Queued, Installed, Declined uint64
	// Entries are calls a counter tick moved onto tier-2 code at the function's entry, OSR running
	// activations moved there at a back edge.
	Entries, OSR uint64
	// Panics are background compiles that panicked, each declined.
	Panics uint64
	// Reverted functions went back to their baseline code for good (tier2MaxReturns).
	Reverted uint64
	// Reoptimized functions were compiled again with the instructions whose guards kept deoptimizing
	// made generic (tier2Deopts).
	Reoptimized uint64
	// Inlined are the calls the installed tier-2 code has their callee built into, FrameExits the
	// deopts inside them that had Go push their frames, Overflows those whose frames did not fit,
	// Bails the times Go left a template run on pushed frames for the callee's own code.
	Inlined, FrameExits, Overflows, Bails uint64
	// Births are the exits of tier-2 code to have Go make an object it births inline (or to fill a
	// virtual birth's cache), Virtual the births of installed code that make no object (escape
	// analysis), Materialized the objects deoptimizations made that the code never had.
	Births, Virtual, Materialized uint64
	// Declines and Reverts count the functions Declined and Reverted by reason, Deopts the guards'
	// deoptimizations by the instruction they were made from, Refused the calls installed code left
	// generic by why their callee was not built in.
	Declines, Reverts, Deopts, Refused map[string]uint64
}

// declined counts a function declined for why.
func (t *tier2State) declined(why string) {
	t.stats.Declined++
	t.declines[why]++
}

// reverted counts a function put back on its baseline code for why.
func (t *tier2State) reverted(why string) {
	t.stats.Reverted++
	t.reverts[why]++
}

// The second tier's per-function states: a warm function's recording body is being compiled
// (t2Recording), then it runs it (t2Warm).
const (
	t2Cold uint8 = iota
	t2Recording
	t2Warm
	t2Queued
	t2Done
	t2Declined
)

// tier2MaxOps is the most instructions a function the second tier compiles has.
var tier2MaxOps = 20000

// tier2MaxReturns is the most ticks a function with tier-2 code takes before it goes back to its
// baseline code for good (tier2Revert). With the code installed, only activations in its baseline
// code (or an earlier body) count: one that left the body, by a deoptimization, a caught throw or a
// handoff's branch, and loops on. A tier-2 compiler's deoptimization should take a weight off the
// counter too, so that a function whose body keeps failing its guards ticks.
var tier2MaxReturns = 32

// tier2DoneTicks is the fewest calls and back edges between two ticks of a function with tier-2 code.
const tier2DoneTicks = 1000

// A tier2Src is what a function's newest code was placed from, the base of its next body, and the
// first bytes of its baseline code, whose entry check the bodies' entry jump replaced.
type tier2Src struct {
	code   *baseline.Tier2Code
	entry0 []byte
}

// A tier2Job is one function's compile: the request, built on the JS thread and finished by the
// background goroutine, and its result. A job with a feedback cell links the warm function's recording
// body (baseline.Linker.LinkRecordingBody) instead of its tier-2 code.
type tier2Job struct {
	idx    int
	base   *shared.Fn // the code the compile replaces
	cell   mem.Ref
	entry0 []byte // tier2Src.entry0
	req    baseline.Tier2Request
	code   *baseline.Tier2Code
	err    error
}

// initTier2 sets up the second tier New's options or SetTier2ForTest ask for, where there is baseline
// code and the compiler is registered.
func (vm *VM) initTier2() {
	name, sync, calls := vm.t2name, false, uint32(0)
	if tier2Forced.name != "" {
		name, sync, calls = tier2Forced.name, true, max(tier2Forced.calls, 1)
	}
	if name == "" || !vm.useNative {
		return
	}
	c := baseline.Tier2(name)
	if c == nil {
		return
	}
	t := &tier2State{c: c, sync: sync, warm: tier2Warm, hot: tier2Hot, cells: map[int]mem.Ref{}, snaps: map[int][]mem.Ref{}, returns: map[int]int{},
		deopts: map[int]mem.Ref{}, generic: map[int][]bool{}, recompiles: map[int]int{}, waits: map[int]int{}, wentHot: map[int]bool{},
		stress: tier2Stress, declines: map[string]uint64{}, reverts: map[string]uint64{}, deoptOps: map[string]uint64{},
		refused: map[string]uint64{},
		links:   map[int]*tier2Link{}, exits: map[int][]baseline.Deopt{}, births: map[int][]baseline.Birth{}, birthCells: map[int][]mem.Ref{}}
	if sync {
		t.warm, t.hot = calls, max(tier2Forced.hot, calls)
	}
	vm.t2 = t
}

// Tier2Stats reports the VM's second-tier events; ok is false when it runs no second tier.
func (vm *VM) Tier2Stats() (s Tier2Stats, ok bool) {
	t := vm.t2
	if t == nil {
		return Tier2Stats{}, false
	}
	s = t.stats
	s.Declines, s.Reverts, s.Deopts = maps.Clone(t.declines), maps.Clone(t.reverts), maps.Clone(t.deoptOps)
	s.Refused = maps.Clone(t.refused)
	for idx := range t.deopts {
		vm.tier2DeoptCounts(idx, func(_ int, op bytecode.Op, n uint32) { s.Deopts[op.String()] += uint64(n) })
	}
	return s, true
}

// tier2Counters is the TierCountersConst slot of art's constant pool: a pinned cell of one counter per
// function, each counting down to the function's first tick, or undefined with no second tier.
func (vm *VM) tier2Counters(art *bytecode.Artifact) (value.Value, error) {
	if vm.t2 == nil {
		return value.Undefined, nil
	}
	n := max(len(art.Funcs), 1)
	cell, err := vm.mem.Alloc(value.TagInlineCache, uint32(n)*4)
	if err != nil {
		return value.Undefined, err
	}
	vm.pinOwned(cell)
	for i := range n {
		c := vm.t2.warm - 1
		if p, ok := vm.profiledCounter(art, i); ok {
			c = p
		}
		vm.mem.WriteUint32(cell+mem.CellHeaderSize+mem.Ref(i)*4, c)
	}
	return value.NewObject(uint32(cell)), nil
}

// tier2Counter is the address of flat function idx's hotness counter.
func (vm *VM) tier2Counter(idx int) mem.Ref {
	m := vm.modules[vm.fnMid[idx]]
	slot := mem.Ref(m.constsRef) + mem.CellHeaderSize + mem.Ref(m.art.TierCountersConst())*mem.SlotSize
	cell := mem.Ref(uint32(vm.mem.ReadUint64(slot + payloadOff)))
	return cell + mem.CellHeaderSize + mem.Ref(idx-int(m.fnBase))*4
}

// tier2Yield handles a yield exit of flat function idx, whose code fn took yield site yield, when the
// VM runs a second tier. A yield of the function's hotness counter ticks it (tier2Tick) and continues
// where the yield resumes, or on the function's newest body when it has one: at its entry for the
// entry's check, at the instruction's OSR entry for a back edge's. ok is false for any other yield,
// which the driver takes as Go's stop request.
func (vm *VM) tier2Yield(idx int, fn *shared.Fn, yield int) (*shared.Fn, int, bool) {
	vm.tier2Deopts()
	at := vm.tier2Counter(idx)
	if int32(vm.mem.ReadUint32(at)) >= 0 {
		return nil, 0, false
	}
	vm.tier2Tick(idx, at)
	if vm.mem.JITReady() {
		vm.tier2Install()
	}
	r := fn.Code.YieldResume(yield)
	f := vm.nat.Fns[idx]
	t2 := f.Tier2
	if t2 == nil || r >= t2.Entry {
		return fn, r, true
	}
	if r == int(f.Offsets[0]) {
		vm.t2.stats.Entries++
		return f, t2.Entry, true
	}
	if pc := vm.nativePCAt(idx, r); pc >= 0 && pc < len(t2.OSR) && t2.OSR[pc] >= 0 {
		vm.t2.stats.OSR++
		return f, int(t2.OSR[pc]), true
	}
	return fn, r, true
}

// tier2Tick moves flat function idx, whose counter at at ran out, on: a cold function gets warm and
// a recording body, a warm one is queued for its tier-2 compile, and the counter starts again. Where
// warm is hot, a cold function is queued at once.
func (vm *VM) tier2Tick(idx int, at mem.Ref) {
	t := vm.t2
	for len(t.state) <= idx {
		t.state = append(t.state, t2Cold)
	}
	next := t.hot
	switch t.state[idx] {
	case t2Cold:
		if t.hot > t.warm {
			vm.tier2Queue(idx, true)
			next = t.hot - t.warm
			break
		}
		// No calls between warm and hot to record (SetTier2ForTest): straight to the compile.
		vm.tier2Queue(idx, false)
	case t2Recording:
		t.wentHot[idx] = true
	case t2Warm:
		// A long activation that ticked on its baseline code moves onto its recording body (OSR) only
		// now: it records the next window.
		if t.waits[idx] < tier2MaxWaits && (!vm.tier2Recorded(idx) || vm.tier2CalleesUnrecorded(idx)) {
			t.waits[idx]++
			next = t.hot - t.warm
			break
		}
		vm.tier2Queue(idx, false)
	case t2Done:
		// Only activations off the body tick now, to move onto it (OSR): at SetTier2ForTest's hot of a
		// call or two, one its OSR entry turns back would tick at every back edge.
		next = max(t.hot, tier2DoneTicks)
		// SetTier2ForTest's thresholds tick far too often to judge a body by: it keeps its bodies.
		if t.returns[idx]++; !t.sync && t.returns[idx] > tier2MaxReturns && vm.tier2Revert(idx) {
			t.state[idx] = t2Declined
			t.reverted("its activations kept leaving the body")
			next = math.MaxInt32
			if vm.perfMapHost != nil {
				vm.perfMapTier2(idx, "reverted", "its activations kept leaving the body")
			}
		}
	case t2Declined:
		next = math.MaxInt32
	}
	vm.mem.WriteUint32(at, next-1)
}

// tier2MaxWaits is how many more windows a warm function whose recording body recorded nothing, or
// that calls one whose recording body has not yet, gets before its compile.
const tier2MaxWaits = 4

// tier2CalleesUnrecorded reports whether a function warm function idx's calls went to, one or two of
// them, or an accessor its property accesses found has its recording body still to run: compiled
// now, idx could not build it in.
func (vm *VM) tier2CalleesUnrecorded(idx int) bool {
	t := vm.t2
	cell, ok := t.cells[idx]
	if !ok {
		return false
	}
	unrecorded := func(c int) bool {
		return c >= 0 && c < len(t.state) && c != idx &&
			(t.state[c] == t2Recording || t.state[c] == t2Warm && !vm.tier2Recorded(c))
	}
	m := vm.modules[vm.fnMid[idx]]
	fn := &m.art.Funcs[idx-int(m.fnBase)]
	n := 0
	for at := fn.Entry; at+bytecode.InstrSize <= fn.Entry+fn.Length; at += bytecode.InstrSize {
		op, _, b, c := bytecode.DecodeAt(m.art.Code, int(at))
		if !baseline.IsSite(op) {
			continue
		}
		e := cell + mem.CellHeaderSize + mem.Ref(n)*value.ICEntrySize
		switch op {
		case bytecode.OpCall:
			s := baseline.SiteFeedback{Op: op, Callee: vm.mem.ReadUint32(e), Callee2: vm.mem.ReadUint32(e + 8)}
			for _, target := range s.Targets() {
				if unrecorded(target.Fn) {
					return true
				}
			}
		case bytecode.OpConstruct:
			s := baseline.SiteFeedback{Op: op, Callee: vm.mem.ReadUint32(e), Callee2: vm.mem.ReadUint32(e + 8)}
			if target, ok := s.Constructed(); ok && unrecorded(target) {
				return true
			}
		case bytecode.OpGetProp, bytecode.OpSetProp:
			key := c
			if op == bytecode.OpSetProp {
				key = b
			}
			if uint32(key) >= m.numConsts {
				break
			}
			s := baseline.SiteFeedback{Op: op, Key: vm.mem.ReadUint32(mem.Ref(m.constsRef) + mem.CellHeaderSize + mem.Ref(key)*mem.SlotSize + payloadOff)}
			for w := range s.IC {
				s.IC[w] = vm.mem.ReadUint32(e + mem.Ref(w)*4)
			}
			if target := vm.tier2SiteAccessor(&s); target != 0 && unrecorded(int(target)-1) {
				return true
			}
		}
		n += baseline.SiteEntries(op)
	}
	return false
}

// tier2Recorded reports whether warm function idx's recording body recorded anything: a word of its
// feedback cell is not what newICCell left.
func (vm *VM) tier2Recorded(idx int) bool {
	cell, ok := vm.t2.cells[idx]
	if !ok {
		return true
	}
	m := vm.modules[vm.fnMid[idx]]
	fn := &m.art.Funcs[idx-int(m.fnBase)]
	n := 0
	for at := fn.Entry; at+bytecode.InstrSize <= fn.Entry+fn.Length; at += bytecode.InstrSize {
		if op, _, _, _ := bytecode.DecodeAt(m.art.Code, int(at)); baseline.IsSite(op) {
			n += baseline.SiteEntries(op)
		}
	}
	body := cell + mem.CellHeaderSize
	for at := mem.Ref(0); at < mem.Ref(n)*value.ICEntrySize; at += 4 {
		w, way := vm.mem.ReadUint32(body+at), at%value.ICEntrySize
		empty := uint32(0)
		if way >= value.ICWayShapeOff && (way-value.ICWayShapeOff)%value.ICWaySize == 0 {
			empty = value.ICWayEmpty
		}
		if w != empty {
			return true
		}
	}
	return false
}

// tier2Queue starts flat function idx's compile, its recording body's (record) or its tier-2 code's:
// on the background goroutine, or now on the JS thread under SetTier2ForTest. A function the tier will
// not take is declined at once; one with nothing to record runs warm on its baseline code.
func (vm *VM) tier2Queue(idx int, record bool) {
	t := vm.t2
	f := vm.nat.Fns[idx]
	m := vm.modules[vm.fnMid[idx]]
	fi := idx - int(m.fnBase)
	proto := &m.art.Funcs[fi]
	why := ""
	switch {
	case f == nil:
		why = "no baseline code"
	case proto.IsGenerator || proto.IsAsync:
		why = "a generator or async function"
	case int(proto.Length)/bytecode.InstrSize > tier2MaxOps:
		why = "too long"
	}
	if why != "" {
		t.state[idx] = t2Declined
		t.declined(why)
		if vm.perfMapHost != nil {
			vm.perfMapTier2(idx, "declined", why)
		}
		return
	}
	j := &tier2Job{idx: idx, base: f, req: baseline.Tier2Request{Art: m.art, Fi: fi, Self: idx, Indirect: vm.base.linker.Indirect(), Sites: f.Sites,
		CallSites: f.CallSites, Shapes: vm.shapes}}
	if record {
		cell, err := vm.tier2FeedbackCell(proto, m.art)
		if err != nil || cell == 0 {
			t.state[idx] = t2Warm
			return
		}
		t.cells[idx] = cell
		j.cell = cell
		t.state[idx] = t2Recording
		t.stats.Recording++
	} else {
		if cell, ok := t.cells[idx]; ok {
			j.req.Feedback = vm.tier2Feedback(idx, proto, m, cell)
		}
		if cell, err := vm.tier2DeoptCell(idx, proto); err == nil {
			j.req.Deopts, j.req.DeoptFlag = uint32(cell), uint32(t.deoptFlag)+mem.CellHeaderSize
		}
		j.req.Generic = slices.Clone(t.generic[idx])
		j.req.Callees, j.req.DeoptBase = vm.tier2Callees(idx, j.req.Feedback), len(t.exits[idx])
		j.req.Globals, j.req.Builtins = vm.tier2Builtins(idx, j.req.Callees)
		vm.tier2BirthRequest(idx, &j.req)
		if t.stress != 0 {
			if cell, err := vm.tier2StressCell(); err == nil {
				j.req.Stress, j.req.StressEvery = uint32(cell)+mem.CellHeaderSize, t.stress
			}
		}
		t.state[idx] = t2Queued
		t.stats.Queued++
	}
	if f.Tier2 != nil {
		src := f.Tier2.Src.(*tier2Src)
		j.req.Base = &baseline.Linked{Code: src.code.Code, Yields: src.code.Yields, NumRegs: f.NumRegs, FrameSlots: f.Code.FrameSlots(),
			NeedsNewTarget: f.NeedsNewTarget, Offsets: f.Offsets, ColdOffs: f.ColdOffs, ColdPCs: f.ColdPCs, CallResumes: src.code.CallResumes,
			RetStub: src.code.RetStub, IntrStub: src.code.IntrStub, FwdIns: src.code.FwdIns, Counts: src.code.Counts,
			CallEntry: src.code.CallEntry, SiteEntry: src.code.SiteEntry}
		j.req.BaseKernels = src.code.Kernels
		j.entry0 = src.entry0
	}
	if t.sync {
		j.run(t.c)
		vm.tier2InstallJob(j)
		return
	}
	t.mu.Lock()
	t.queue = append(t.queue, j)
	start := !t.running
	t.running = true
	t.mu.Unlock()
	if start {
		go t.work(vm.mem)
	}
}

// tier2MaxRecompiles is how many times a function is compiled again for its deopts (tier2Reoptimize)
// before it goes back to its baseline code for good.
const tier2MaxRecompiles = 8

// tier2DeoptCell is flat function idx's deopt counts (baseline.Tier2Request.Deopts), made pinned
// the first time: one uint32 per instruction of fn. The first one makes the VM's DeoptFlag word too.
func (vm *VM) tier2DeoptCell(idx int, fn *bytecode.FuncProto) (mem.Ref, error) {
	t := vm.t2
	if cell, ok := t.deopts[idx]; ok {
		return cell, nil
	}
	if t.deoptFlag == 0 {
		flag, err := vm.mem.Alloc(value.TagInlineCache, 4)
		if err != nil {
			return 0, err
		}
		vm.mem.Pin(flag)
		t.deoptFlag = flag
	}
	cell, err := vm.mem.Alloc(value.TagInlineCache, max(fn.Length/bytecode.InstrSize, 1)*4)
	if err != nil {
		return 0, err
	}
	vm.mem.Pin(cell)
	t.deopts[idx] = cell
	return cell, nil
}

// tier2StressCell is the deopt stress countdown's cell (tier2State.stress), made pinned the first
// time.
func (vm *VM) tier2StressCell() (mem.Ref, error) {
	t := vm.t2
	if t.stressCell == 0 {
		cell, err := vm.mem.Alloc(value.TagInlineCache, 4)
		if err != nil {
			return 0, err
		}
		vm.mem.Pin(cell)
		vm.mem.WriteUint32(cell+mem.CellHeaderSize, t.stress)
		t.stressCell = cell
	}
	return t.stressCell, nil
}

// tier2DeoptCounts calls f for each instruction of flat function idx whose guards have deoptimized n
// times since its counts were last zeroed, n not 0.
func (vm *VM) tier2DeoptCounts(idx int, f func(pc int, op bytecode.Op, n uint32)) {
	cell := vm.t2.deopts[idx]
	m := vm.modules[vm.fnMid[idx]]
	fn := &m.art.Funcs[idx-int(m.fnBase)]
	body := m.art.Code[fn.Entry : fn.Entry+fn.Length]
	for pc := range len(body) / bytecode.InstrSize {
		if n := vm.mem.ReadUint32(cell + mem.CellHeaderSize + mem.Ref(pc)*4); n != 0 {
			op, _, _, _ := bytecode.DecodeAt(body, pc*bytecode.InstrSize)
			f(pc, op, n)
		}
	}
}

// tier2Deopts handles the deopts tier-2 code asked about, at a yield exit: when the DeoptFlag word is
// set, each function whose guards made from one instruction deoptimized baseline.DeoptLimit times
// since its last compile is compiled again with those instructions generic (docs/92 §4.8), or, past
// tier2MaxRecompiles, goes back to its baseline code for good; its counts start again.
func (vm *VM) tier2Deopts() {
	t := vm.t2
	flag := t.deoptFlag + mem.CellHeaderSize
	if t.deoptFlag == 0 || vm.mem.ReadUint32(flag) == 0 {
		return
	}
	vm.mem.WriteUint32(flag, 0)
	for _, idx := range slices.Sorted(maps.Keys(t.deopts)) {
		vm.tier2Reoptimize(idx)
	}
}

// countBail counts a bail out of a template run on the frames of a body inlined under the call at
// instruction pc of flat function root (InlineFrame) as that call's deopt: at baseline.DeoptLimit of
// them root is compiled again with the call generic.
func (vm *VM) countBail(root, pc int) {
	t := vm.t2
	t.stats.Bails++
	cell, ok := t.deopts[root]
	if !ok {
		return
	}
	at := cell + mem.CellHeaderSize + mem.Ref(pc)*4
	n := vm.mem.ReadUint32(at) + 1
	vm.mem.WriteUint32(at, n)
	if n >= baseline.DeoptLimit {
		vm.mem.WriteUint32(t.deoptFlag+mem.CellHeaderSize, 1)
		vm.tier2Deopts()
	}
}

// tier2Reoptimize is tier2Deopts for flat function idx.
func (vm *VM) tier2Reoptimize(idx int) {
	t := vm.t2
	cell := t.deopts[idx]
	m := vm.modules[vm.fnMid[idx]]
	n := int(m.art.Funcs[idx-int(m.fnBase)].Length) / bytecode.InstrSize
	var hits []int
	vm.tier2DeoptCounts(idx, func(pc int, op bytecode.Op, c uint32) {
		t.deoptOps[op.String()] += uint64(c)
		if c >= baseline.DeoptLimit {
			hits = append(hits, pc)
		}
		vm.mem.WriteUint32(cell+mem.CellHeaderSize+mem.Ref(pc)*4, 0)
	})
	if len(hits) == 0 || t.state[idx] != t2Done {
		return
	}
	if t.recompiles[idx] >= tier2MaxRecompiles {
		if vm.tier2Revert(idx) {
			t.state[idx] = t2Declined
			t.reverted("its guards kept deoptimizing")
			if vm.perfMapHost != nil {
				vm.perfMapTier2(idx, "reverted", "its guards kept deoptimizing")
			}
		}
		return
	}
	g := t.generic[idx]
	if g == nil {
		g = make([]bool, n)
		t.generic[idx] = g
	}
	fn := &m.art.Funcs[idx-int(m.fnBase)]
	body := m.art.Code[fn.Entry : fn.Entry+fn.Length]
	for _, pc := range hits {
		g[pc] = true
		// A property access whose guards keep failing finds its name elsewhere than its feedback said
		// (an entry the inline cache cannot name): the function's other accesses of the name do too.
		if name, ok := propName(body, pc); ok {
			for q := range n {
				if other, ok := propName(body, q); ok && other == name {
					g[q] = true
				}
			}
		}
	}
	t.recompiles[idx]++
	t.returns[idx] = 0
	t.stats.Reoptimized++
	vm.tier2Queue(idx, false)
}

// propName is the name constant of instruction pc of body when it is a GETPROP or a SETPROP.
func propName(body []byte, pc int) (uint16, bool) {
	switch op, _, b, c := bytecode.DecodeAt(body, pc*bytecode.InstrSize); op {
	case bytecode.OpGetProp:
		return c, true
	case bytecode.OpSetProp:
		return b, true
	}
	return 0, false
}

// tier2FeedbackCell makes a warm function's feedback cell: pinned, baseline.SiteEntries entries of
// value.ICEntrySize bytes per site (baseline.IsSite) of fn, 0 when it has none.
func (vm *VM) tier2FeedbackCell(fn *bytecode.FuncProto, art *bytecode.Artifact) (mem.Ref, error) {
	body := art.Code[fn.Entry : fn.Entry+fn.Length]
	n := 0
	for at := 0; at+bytecode.InstrSize <= len(body); at += bytecode.InstrSize {
		if op, _, _, _ := bytecode.DecodeAt(body, at); baseline.IsSite(op) {
			n += baseline.SiteEntries(op)
		}
	}
	if n == 0 {
		return 0, nil
	}
	cell, err := vm.newICCell(uint32(n)*value.ICEntrySize, uint32(n))
	if err != nil {
		return 0, err
	}
	vm.mem.Pin(cell)
	return cell, nil
}

// tier2Feedback copies what the sites of warm function fn recorded in its feedback cell. Its property
// sites' entries are read from a pinned copy of the cell the code may check shapes against
// (SiteFeedback.At), whose ways the collector empties as their shapes die.
func (vm *VM) tier2Feedback(idx int, fn *bytecode.FuncProto, m *module, cell mem.Ref) *baseline.Feedback {
	fb := &baseline.Feedback{}
	body := m.art.Code[fn.Entry : fn.Entry+fn.Length]
	n := 0
	for at := 0; at+bytecode.InstrSize <= len(body); at += bytecode.InstrSize {
		op, _, b, c := bytecode.DecodeAt(body, at)
		if !baseline.IsSite(op) {
			continue
		}
		var key uint16
		switch op {
		case bytecode.OpGetProp:
			key = c
		case bytecode.OpSetProp:
			key = b
		}
		e := cell + mem.CellHeaderSize + mem.Ref(n)*value.ICEntrySize
		n += baseline.SiteEntries(op)
		s := baseline.SiteFeedback{PC: int32(at / bytecode.InstrSize), Op: op}
		switch {
		case op == bytecode.OpCall || op == bytecode.OpConstruct:
			s.Callee, s.Callee2 = vm.mem.ReadUint32(e), vm.mem.ReadUint32(e+8)
		case baseline.KindSite(op):
			s.Kinds = [2]uint32{vm.mem.ReadUint32(e), vm.mem.ReadUint32(e + 4)}
			if baseline.ElemSite(op) {
				s.Recv = vm.mem.ReadUint32(e + baseline.ElemRecv)
			}
		default:
			for w := range s.IC {
				s.IC[w] = vm.mem.ReadUint32(e + mem.Ref(w)*4)
			}
			s.At = uint32(e - cell)
			if op == bytecode.OpGetProp {
				s.Recv = vm.mem.ReadUint32(e + value.ICEntrySize)
			}
			if uint32(key) < m.numConsts {
				s.Key = vm.mem.ReadUint32(mem.Ref(m.constsRef) + mem.CellHeaderSize + mem.Ref(key)*mem.SlotSize + payloadOff)
			}
			for w := range value.ICWays {
				if sh := s.IC[(value.ICWayShapeOff+w*value.ICWaySize)/4]; sh != value.ICWayEmpty {
					vm.tier2Layout(fb, sh)
				}
			}
		}
		fb.Sites = append(fb.Sites, s)
	}
	snap, err := vm.newICCell(uint32(n)*value.ICEntrySize, uint32(n))
	if err == nil {
		vm.mem.Pin(snap)
		vm.t2.snaps[idx] = append(vm.t2.snaps[idx], snap)
		b := vm.mem.Bytes()
		copy(b[snap+mem.CellHeaderSize:], b[cell+mem.CellHeaderSize:cell+mem.CellHeaderSize+mem.Ref(n)*value.ICEntrySize])
	}
	for i := range fb.Sites {
		s := &fb.Sites[i]
		if snap == 0 || s.Op != bytecode.OpGetProp && s.Op != bytecode.OpSetProp {
			s.At = 0
			continue
		}
		s.At += uint32(snap)
		for w := range s.IC {
			s.IC[w] = vm.mem.ReadUint32(mem.Ref(s.At) + mem.Ref(w)*4)
		}
		s.Accessor = vm.tier2SiteAccessor(s)
	}
	return fb
}

// tier2Layout adds live shape s's entries to fb's layouts, read up its chain of parents.
func (vm *VM) tier2Layout(fb *baseline.Feedback, s uint32) {
	if _, ok := fb.Layouts[s]; ok {
		return
	}
	n := vm.readU32(s, value.ShapeNPropsOff)
	if n > value.MaxShapedProps {
		return
	}
	l := baseline.ShapeLayout{Keys: make([]uint32, n), Attrs: make([]uint32, n),
		Direct: int(value.ShapeLayoutCap(vm.readU32(s, value.ShapeLayoutOff)))}
	for e := s; e != 0; e = vm.readU32(e, value.ShapeParentOff) {
		i := vm.readU32(e, value.ShapeNPropsOff)
		if i == 0 || i > n {
			break
		}
		l.Keys[i-1], l.Attrs[i-1] = vm.readU32(e, value.ShapeKeyOff), vm.readU32(e, value.ShapeAttrsOff)
	}
	if fb.Layouts == nil {
		fb.Layouts = map[uint32]baseline.ShapeLayout{}
	}
	fb.Layouts[s] = l
}

// work runs the queued compiles, publishing each for the JS thread (m's JITReady word), and ends when
// the queue is empty.
func (t *tier2State) work(m *mem.Memory) {
	for {
		t.mu.Lock()
		if len(t.queue) == 0 {
			t.running = false
			t.mu.Unlock()
			return
		}
		j := t.queue[0]
		t.queue = t.queue[1:]
		t.mu.Unlock()
		j.runRecovering(t.c)
		t.mu.Lock()
		t.done = append(t.done, j)
		t.mu.Unlock()
		m.SetJITReady()
	}
}

// errTier2Panic is a background compile that panicked; errTier2Moved one whose function got other
// code while it ran.
var (
	errTier2Panic = errors.New("runtime: tier-2 compile panicked")
	errTier2Moved = errors.New("runtime: the function's code changed during its tier-2 compile")
)

// runRecovering is run on the background goroutine, where a compiler's panic would end the process:
// it declines the function instead (Tier2Stats.Panics).
func (j *tier2Job) runRecovering(c baseline.Tier2Compiler) {
	defer func() {
		if p := recover(); p != nil {
			j.code, j.err = nil, fmt.Errorf("%w: %v", errTier2Panic, p)
		}
	}()
	j.run(c)
}

// run compiles j's function: after its installed code (j.req.Base), or else after its baseline code
// linked again, which must be the installed code's; the recording body, or c's code; with the jump to
// the new body over its entry.
func (j *tier2Job) run(c baseline.Tier2Compiler) {
	if j.req.Base == nil {
		var k baseline.Linker
		k.SetIndirect(j.req.Indirect)
		k.SetSites(j.req.Sites)
		k.SetCallSites(j.req.CallSites)
		k.SetShapes(j.req.Shapes)
		k.SetCounting(true)
		l, err := k.Link(j.req.Art, j.req.Fi, j.req.Self)
		if err != nil {
			j.err = err
			return
		}
		if !slices.Equal(l.Offsets, j.base.Offsets) || l.FrameSlots != j.base.Code.FrameSlots() {
			j.err = baseline.ErrTier2Base
			return
		}
		base := *l
		base.Code = slices.Clone(l.Code)
		base.Handoffs = slices.Clone(l.Handoffs)
		base.FwdIns, base.Counts = slices.Clone(l.FwdIns), slices.Clone(l.Counts)
		j.req.Base = &base
		j.req.BaseKernels = slices.Clone(k.Kernels())
		j.entry0 = slices.Clone(base.Code[:min(len(base.Code), 8)])
	}
	base := j.req.Base
	var code *baseline.Tier2Code
	var err error
	if j.cell != 0 {
		var k baseline.Linker
		code, err = k.LinkRecordingBody(&j.req, uint32(j.cell))
	} else {
		code, err = c.Compile(&j.req)
	}
	if err == nil && (code.Entry < len(base.Code) || code.Entry >= len(code.Code) || !bytes.HasPrefix(code.Code, base.Code) ||
		len(code.Yields) < len(base.Yields) || len(code.Kernels) < len(j.req.BaseKernels)) {
		err = baseline.ErrTier2Base
	}
	if err != nil {
		j.err = err
		return
	}
	code.PatchEntry()
	j.code = code
}

// tier2Install installs the compiles the background goroutine has published.
func (vm *VM) tier2Install() {
	t := vm.t2
	vm.mem.ClearJITReady()
	t.mu.Lock()
	done := t.done
	t.done = nil
	t.mu.Unlock()
	for _, j := range done {
		vm.tier2InstallJob(j)
	}
}

// tier2InstallJob makes j's code its function's: placed, in the function's slot and its native table
// entry, so the next call runs the new body. A failed compile, or a function whose code changed since,
// keeps its code: a recording body's runs warm on, tier-2 code's is declined, and a declined function
// that ran a recording body goes back to its baseline code (tier2Revert), recording no more.
func (vm *VM) tier2InstallJob(j *tier2Job) {
	t := vm.t2
	idx := j.idx
	fail := t2Declined
	if j.cell != 0 {
		fail = t2Warm
	}
	if errors.Is(j.err, errTier2Panic) {
		t.stats.Panics++
	}
	err := j.err
	if err == nil && (vm.nat.Fns[idx] != j.base || j.cell == 0 && (len(t.exits[idx]) != j.req.DeoptBase ||
		j.req.Births != 0 && len(t.births[idx]) != j.req.BirthBase)) {
		err = errTier2Moved
	}
	var cf *load.CompiledFn
	if err == nil {
		cf, err = newTier2Fn(j.code, j.base.Code.FrameSlots())
	}
	if err != nil {
		t.state[idx] = fail
		if fail == t2Declined {
			why := err.Error()
			var d *tier2.Declined
			if errors.As(err, &d) {
				why = "tier2: " + d.Why // without the function's name, to count alike
			}
			t.declined(why)
			if vm.nat.Fns[idx] == j.base {
				vm.tier2Revert(idx)
			}
		}
		if vm.perfMapHost != nil {
			what := "declined"
			if j.cell != 0 {
				what = "recording failed"
			}
			vm.perfMapTier2(idx, what, err.Error())
		}
		return
	}
	b := j.base
	body := &shared.Tier2Body{Start: j.code.Entry, Entry: j.code.Entry, OSR: j.code.OSR, Src: &tier2Src{j.code, j.entry0}}
	if b.Tier2 != nil {
		body.Start = b.Tier2.Start
		body.PCOffs, body.PCs = slices.Clone(b.Tier2.PCOffs), slices.Clone(b.Tier2.PCs)
		body.Inlined = slices.Clone(b.Tier2.Inlined)
		body.Frames = slices.Clone(b.Tier2.Frames)
	}
	for _, r := range j.code.Frames {
		body.Frames = append(body.Frames, shared.InlineFrame(r))
	}
	for _, r := range j.code.PCs {
		body.PCOffs, body.PCs = append(body.PCOffs, r.Off), append(body.PCs, r.PC)
	}
	for _, r := range j.code.Ranges {
		body.Inlined = append(body.Inlined, shared.InlinedPC{Off: r.Off, Fn: r.Fn, PC: r.PC, Op: r.Op.String()})
	}
	t.exits[idx] = append(t.exits[idx], j.code.Deopts...)
	t.births[idx] = append(t.births[idx], j.code.Births...)
	t.stats.Inlined += uint64(j.code.Inlined)
	for _, b := range j.code.Births {
		if b.Virtual {
			t.stats.Virtual++
		}
	}
	for _, why := range j.code.Refused {
		t.refused[why]++
	}
	f := &shared.Fn{Code: cf, NumRegs: b.NumRegs, Metas: b.Metas, NeedsNewTarget: b.NeedsNewTarget, Offsets: b.Offsets,
		ColdOffs: b.ColdOffs, ColdPCs: b.ColdPCs, Slots: b.Slots, Tier2: body, Plain: b.Plain, Strict: b.Strict, Legacy: b.Legacy,
		Params: b.Params, Sites: b.Sites, CallSites: b.CallSites}
	vm.nat.Install(idx, f)
	vm.fillNativeTabEntry(idx)
	tier := "t2"
	if j.cell != 0 {
		// The body records for the calls and back edges from warm to hot before the function queues.
		t.state[idx] = t2Warm
		vm.mem.WriteUint32(vm.tier2Counter(idx), max(t.hot-t.warm, 1)-1)
		tier = "rec"
	} else {
		t.state[idx] = t2Done
		t.stats.Installed++
	}
	if vm.perfMapHost != nil {
		vm.perfMapNote(idx, f, cf.EntryAddr(), cf.MappedBytes(), tier)
	}
}

// tier2Revert puts flat function idx, which has tier-2 code, back on its baseline code for good: its
// code placed again with the baseline entry check back at offset 0 and its checks counting nothing
// (baseline.SkipCounts), its bodies kept for the activations in them but entered no more
// (Tier2Body.Entry -1). It reports whether it did.
func (vm *VM) tier2Revert(idx int) bool {
	f := vm.nat.Fns[idx]
	if f == nil || f.Tier2 == nil {
		return false
	}
	src, ok := f.Tier2.Src.(*tier2Src)
	if !ok || len(src.entry0) == 0 {
		return false
	}
	code := *src.code
	code.Code = slices.Clone(src.code.Code)
	copy(code.Code, src.entry0)
	baseline.SkipCounts(code.Code, src.code.Counts)
	cf, err := newTier2Fn(&code, f.Code.FrameSlots())
	if err != nil {
		return false
	}
	body := &shared.Tier2Body{Start: f.Tier2.Start, Entry: -1, PCOffs: f.Tier2.PCOffs, PCs: f.Tier2.PCs, Inlined: f.Tier2.Inlined,
		Frames: f.Tier2.Frames}
	f = &shared.Fn{Code: cf, NumRegs: f.NumRegs, Metas: f.Metas, NeedsNewTarget: f.NeedsNewTarget,
		Offsets: f.Offsets, ColdOffs: f.ColdOffs, ColdPCs: f.ColdPCs, Slots: f.Slots, Tier2: body, Plain: f.Plain, Strict: f.Strict,
		Legacy: f.Legacy, Params: f.Params, Sites: f.Sites, CallSites: f.CallSites}
	vm.nat.Install(idx, f)
	vm.fillNativeTabEntry(idx)
	if vm.perfMapHost != nil {
		vm.perfMapNote(idx, f, cf.EntryAddr(), cf.MappedBytes(), "b")
	}
	return true
}

// tier2Accessor is the flat function id plus one of the getter (with set, the setter) of the
// accessor of name key that direct entry own of object proto holds, 0 when it holds none or the
// function has no flat id.
func (vm *VM) tier2Accessor(proto, key uint32, own int, set bool) uint32 {
	eOff, ok := vm.directEntryOff(proto, uint32(own))
	if !ok || vm.readU32(proto, eOff+value.PropNameOff) != key ||
		vm.readU32(proto, eOff+value.PropFlagsOff)&(value.PropAccessor|value.PropPrivate|value.PropDeleted) != value.PropAccessor {
		return 0
	}
	off := value.AccessorGetterOff
	if set {
		off = value.AccessorSetterOff
	}
	acc := vm.readU32(proto, eOff+value.PropValueOff+payloadOff)
	fn := value.FromPair(vm.mem.ReadSlot(mem.Ref(acc) + mem.CellHeaderSize + mem.Ref(off)))
	if !fn.IsFunction() {
		return 0
	}
	return vm.readU32(fn.Ref(), value.ObjFlagsOff) >> value.ObjFuncIDShift
}

// tier2SiteAccessor is SiteFeedback.Accessor of property site s: its one way's prototype accessor.
func (vm *VM) tier2SiteAccessor(s *baseline.SiteFeedback) uint32 {
	want, set := uint32(value.ICLoadProto), s.Op == bytecode.OpSetProp
	if set {
		want = value.ICStoreSetter
	}
	way := -1
	for w := range value.ICWays {
		if s.IC[(value.ICWayShapeOff+w*value.ICWaySize)/4] == value.ICWayEmpty {
			continue
		}
		if way >= 0 {
			return 0
		}
		way = w
	}
	if way < 0 {
		return 0
	}
	h := s.IC[(value.ICWayHandlerOff+way*value.ICWaySize)/4]
	own := int(h & value.ICHandlerIndex)
	if h>>value.ICKindShift != want || own >= value.DirectProps {
		return 0
	}
	return vm.tier2Accessor(s.IC[(value.ICWayDataOff+way*value.ICWaySize)/4], s.Key, own, set)
}

// tier2RecordSetter fills, in warm function idx's feedback cell, the way of the property write at
// pc, which the code is handing off from frame, when the receiver's prototype has a setter for the
// name: the write kernels fill none of their own.
func (vm *VM) tier2RecordSetter(frame mem.Ref, idx int, pc uint32) {
	t := vm.t2
	if idx >= len(t.state) || t.state[idx] != t2Warm {
		return
	}
	cell, ok := t.cells[idx]
	if !ok {
		return
	}
	m := vm.modules[vm.fnMid[idx]]
	fn := &m.art.Funcs[idx-int(m.fnBase)]
	body := m.art.Code[fn.Entry : fn.Entry+fn.Length]
	op, a, b, _ := bytecode.DecodeAt(body, int(pc)*bytecode.InstrSize)
	if op != bytecode.OpSetProp || uint32(b) >= m.numConsts {
		return
	}
	obj := vm.getReg(frame, a)
	if obj.Kind != value.KindObject || vm.objInternal(obj.Ref()) != 0 {
		return
	}
	shape, proto := vm.heap.Shape(obj.Ref()), vm.readU32(obj.Ref(), value.ObjProtoOff)
	if shape == 0 || proto == 0 {
		return
	}
	key := vm.mem.ReadUint32(mem.Ref(m.constsRef) + mem.CellHeaderSize + mem.Ref(b)*mem.SlotSize + payloadOff)
	if _, _, _, own := vm.ownEntry(obj.Ref(), key); own {
		return
	}
	for own := range value.DirectProps {
		if vm.tier2Accessor(proto, key, own, true) == 0 {
			continue
		}
		n := 0
		for at := 0; at < int(pc)*bytecode.InstrSize; at += bytecode.InstrSize {
			if op, _, _, _ := bytecode.DecodeAt(body, at); baseline.IsSite(op) {
				n += baseline.SiteEntries(op)
			}
		}
		vm.icFill(uint32(cell), n*value.ICEntrySize, shape, value.ICStoreSetter<<value.ICKindShift|uint32(own), proto)
		return
	}
}
