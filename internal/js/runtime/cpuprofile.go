package runtime

import (
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// A CPU profile samples the JS stack as V8's CpuProfiler does, into the call tree its CpuProfile
// holds. V8 suspends the thread and walks its stack from a signal; here a ticker counts ticks and
// asks the goroutine running JS to stop at its next safe point (mem.Memory.PreemptRunner, the
// stackguard0 store native code's loop polls read, docs/55), and the owner, at that safe point,
// walks the stack once and charges it every tick counted since. So time a host function or a
// builtin spends between safe points is charged to it rather than lost, and code between safe
// points is charged where the next one finds it: native code polls at each function entry and at
// loop back edges, a short loop only every so many iterations (its budget, docs/55), so a call
// whose loop ends before it polls is charged to its caller. A body the compiler inlined is its
// caller's code, charged to the caller, as a stack trace shows it.
//
// The safe points: a native loop's yield exit, a handoff to the bytecode tier, the bytecode tier's
// sampled safe point, a builtin's poll (pollSlow), and a host function's return. Ticks that pass
// while no JS runs are charged to "(program)", or to "(idle)" while the program says it is idle
// (SetProfileIdle), when JS is next entered or the profile stops.

// ProfileNode is a node of a CPU profile's call tree: a function, called from its parent's. The root
// (index 0) is "(root)"; "(program)" and "(idle)" are its children for the time no JS ran.
type ProfileNode struct {
	Parent       int // -1 for the root
	FunctionName string
	ScriptName   string
	Line, Column int // 1-based, of the function's first instruction; 0 when unknown
	HitCount     int
}

// CPUProfile is a recorded profile: its call tree, and for each sample the node it hit and when.
type CPUProfile struct {
	Nodes      []ProfileNode
	Samples    []int
	Times      []time.Duration // since Start
	Start, End time.Time
}

// profiler is a CPU profile being recorded.
type profiler struct {
	ticks    atomic.Int64
	stop     chan struct{}
	done     chan struct{}
	interval time.Duration
	idle     bool
	out      CPUProfile
	children map[profKey]int
	program  int
	idleNode int
	frames   []traceFrame
}

// profKey names a child of parent: a JS function's flat id, or a host function's name.
type profKey struct {
	parent int
	fn     uint32
	host   string
}

// profMaxDepth bounds the frames a sample keeps, innermost dropped first.
const profMaxDepth = 512

// StartCPUProfile starts sampling the stack every interval (V8's default is 1ms). The owner
// goroutine only. A profile already running is restarted.
func (vm *VM) StartCPUProfile(interval time.Duration) {
	if vm.prof != nil {
		vm.StopCPUProfile()
	}
	if interval <= 0 {
		interval = time.Millisecond
	}
	p := &profiler{stop: make(chan struct{}), done: make(chan struct{}), interval: interval, children: map[profKey]int{}}
	p.out.Start = time.Now()
	p.out.Nodes = []ProfileNode{{Parent: -1, FunctionName: "(root)"}}
	p.program = p.node(0, profKey{host: "(program)"}, ProfileNode{FunctionName: "(program)"})
	p.idleNode = p.node(0, profKey{host: "(idle)"}, ProfileNode{FunctionName: "(idle)"})
	vm.prof, vm.profiling = p, true
	go p.tick(vm.mem)
}

// StopCPUProfile stops the profile StartCPUProfile started and returns it, nil if none runs.
func (vm *VM) StopCPUProfile() *CPUProfile {
	p := vm.prof
	if p == nil {
		return nil
	}
	close(p.stop)
	<-p.done
	vm.profOutside()
	vm.prof, vm.profiling, vm.profHost = nil, false, value.Value{}
	p.out.End = time.Now()
	return &p.out
}

// SetProfileIdle says whether the program is idle, waiting for work rather than running its own
// code, so that the ticks that pass until JS next runs are charged to "(idle)" rather than
// "(program)" (V8's CpuProfiler::SetIdle).
func (vm *VM) SetProfileIdle(idle bool) {
	if p := vm.prof; p != nil {
		vm.profOutside()
		p.idle = idle
	}
}

func (p *profiler) tick(m *mem.Memory) {
	t := time.NewTicker(p.interval)
	defer t.Stop()
	defer close(p.done)
	for {
		select {
		case <-p.stop:
			return
		case <-t.C:
			p.ticks.Add(1)
			m.PreemptRunner()
		}
	}
}

// node is parent's child k, made as n if it has none yet.
func (p *profiler) node(parent int, k profKey, n ProfileNode) int {
	k.parent = parent
	if i, ok := p.children[k]; ok {
		return i
	}
	n.Parent = parent
	p.out.Nodes = append(p.out.Nodes, n)
	i := len(p.out.Nodes) - 1
	p.children[k] = i
	return i
}

// record charges n ticks to node at now: n samples, the earlier ones a tick apart before it.
func (p *profiler) record(node int, n int64) {
	at := time.Since(p.out.Start)
	var last time.Duration
	if k := len(p.out.Times); k > 0 {
		last = p.out.Times[k-1]
	}
	p.out.Nodes[node].HitCount += int(n)
	for i := n - 1; i >= 0; i-- {
		p.out.Samples = append(p.out.Samples, node)
		p.out.Times = append(p.out.Times, max(at-time.Duration(i)*p.interval, last))
	}
}

// profOutside charges the ticks counted while no JS ran: at an entry into JS from Go, and as the
// profile stops.
func (vm *VM) profOutside() {
	p := vm.prof
	if n := p.ticks.Swap(0); n > 0 {
		node := p.program
		if p.idle {
			node = p.idleNode
		}
		p.record(node, n)
	}
}

// profEnter is profOutside at an entry from Go: one that no JS on the stack made.
func (vm *VM) profEnter() {
	if vm.hostCallDepth == 0 && len(vm.stackSegs) == 0 && vm.loweredDepth == 0 {
		vm.profOutside()
	}
}

// profSample takes the ticks counted since the last sample, if any: one walk of the stack, from
// top, the running native frame at a yield exit, when walkStack would not find it (nil
// otherwise), and with the running host function as the innermost frame when host is set.
func (vm *VM) profSample(top *traceFrame, topRef mem.Ref, host bool) {
	p := vm.prof
	n := p.ticks.Swap(0)
	if n == 0 {
		return
	}
	frames := p.frames[:0]
	emit := func(f traceFrame) bool {
		if f.flags&(frameBuiltin|frameInlined) != 0 {
			return true // a profile names script frames, and the running host function (profHost) as its leaf
		}
		frames = append(frames, f)
		return len(frames) < profMaxDepth
	}
	if top != nil {
		vm.walkStackFrom(topRef, *top, emit)
	} else {
		vm.walkStack(emit)
	}
	p.frames = frames
	node := 0
	for i := len(frames) - 1; i >= 0; i-- {
		f := frames[i]
		if f.fn&hostFrameBit != 0 {
			name := vm.frameInfo(f)
			node = p.node(node, profKey{fn: f.fn, host: name.FunctionName}, ProfileNode{FunctionName: name.FunctionName, ScriptName: name.ScriptName})
			continue
		}
		if int(f.fn) >= len(vm.fnMid) || !vm.frameVisible(f.fn) {
			continue
		}
		if i, ok := p.children[profKey{parent: node, fn: f.fn}]; ok {
			node = i
			continue
		}
		node = p.node(node, profKey{fn: f.fn}, vm.profFrame(f.fn))
	}
	if host && vm.profHost.IsObjectLike() {
		name := vm.functionName(vm.profHost.Ref())
		node = p.node(node, profKey{fn: ^uint32(0), host: name}, ProfileNode{FunctionName: name, ScriptName: "native"})
	}
	p.record(node, n)
}

// profEnterHost makes fn the innermost host function, giving back the one it replaces for
// profLeaveHost.
func (vm *VM) profEnterHost(fn value.Value) (value.Value, int) {
	ph, pa := vm.profHost, vm.profHostAt
	vm.profHost, vm.profHostAt = fn, vm.jsDepth()
	return ph, pa
}

// profLeaveHost charges the ticks counted while the host function ran to it as it returns.
func (vm *VM) profLeaveHost(ph value.Value, pa int) {
	vm.profSample(nil, 0, true)
	vm.profHost, vm.profHostAt = ph, pa
}

// profHostHere is whether the innermost host function runs no JS of its own on top of it: whether
// a builtin's poll is its own.
func (vm *VM) profHostHere() bool {
	return vm.profHost.IsObjectLike() && vm.profHostAt == vm.jsDepth()
}

func (vm *VM) jsDepth() int { return len(vm.stackSegs) + vm.loweredDepth }

// profFrame is the node of JS function fn: its name and script as a stack trace shows them, and
// where its source starts (V8's function start position).
func (vm *VM) profFrame(fn uint32) ProfileNode {
	f := traceFrame{fn: fn, ip: -1}
	sf := vm.frameInfo(f)
	n := ProfileNode{FunctionName: sf.FunctionName, ScriptName: sf.ScriptName}
	if n.FunctionName == "" {
		n.FunctionName = "(anonymous)"
	}
	m, idx := vm.frameProto(f)
	if off, ok := sourceOffset(m.art.Source, m.art.Funcs[idx].SourceText); ok {
		n.Line, n.Column = m.lineCol(off)
	}
	return n
}

// sourceOffset is where sub, a slice of src, starts in it.
func sourceOffset(src, sub string) (int, bool) {
	if sub == "" || src == "" {
		return 0, false
	}
	off := int(uintptr(unsafe.Pointer(unsafe.StringData(sub))) - uintptr(unsafe.Pointer(unsafe.StringData(src))))
	return off, off >= 0 && off+len(sub) <= len(src)
}
