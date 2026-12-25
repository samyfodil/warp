package runtime

import (
	"runtime"
	"sync/atomic"
	"time"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/bytecode"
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
// whose loop ends before it polls is charged to its caller. A function body the compiler spliced
// into its caller has a node of its own under the caller's, as V8's inlined functions do (its
// CodeEntry's inline stack); a builtin's inlined loop is the caller's code.
//
// A builtin's time is its caller's, as in V8, whose profiler shows no node for one; a function of the
// embedder's (DefineCallback) has a node of its own, as V8's API callbacks do.
//
// The safe points: a native loop's yield exit, a handoff to the bytecode tier, the bytecode tier's
// sampled safe point, a builtin's poll (pollSlow), and a host function's return. Ticks that pass
// while no JS runs are charged to "(program)", or to "(idle)" while the program says it is idle
// (SetProfileIdle), when JS is next entered or the profile stops; those that pass while the
// collector runs, to "(garbage collector)".

// ProfileNode is a node of a CPU profile's call tree: a function, called from its parent's. The root
// (index 0) is "(root)"; "(program)", "(idle)" and "(garbage collector)" are its children for the
// time no JS ran.
type ProfileNode struct {
	Parent       int // -1 for the root
	FunctionName string
	ScriptName   string
	ScriptID     int // 0 for a node of no script's
	Line, Column int // 1-based, of where V8 starts the function; 0 when unknown
	HitCount     int
	// LineTicks counts the node's samples by the line, 1-based, its innermost frame ran: the node's
	// own, or its caller's for a host function's node (V8's positionTicks).
	LineTicks map[int]int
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
	frames   []traceFrame
}

// profKey names a child of parent: a JS function's flat id, a host function's name, or a spliced
// function compiled nowhere else by its start (bytecode.InlineRun.StartPos) in the module whose first
// flat id is fn.
type profKey struct {
	parent int
	fn     uint32
	host   string
	pos    uint32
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
	p.node(0, profKey{host: "(program)"}, ProfileNode{FunctionName: "(program)"})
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

// tick counts a tick every interval and asks the runner to stop for it. A Go timer can end up to a
// millisecond late, so an interval shorter than one is waited on a thread of its own, as V8's sampler
// thread waits.
func (p *profiler) tick(m *mem.Memory) {
	defer close(p.done)
	if p.interval < time.Millisecond {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		t := hostos.NewThreadTicker(p.interval)
		defer t.Stop()
		for {
			t.Wait()
			select {
			case <-p.stop:
				return
			default:
			}
			p.ticks.Add(1)
			m.PreemptRunner()
		}
	}
	t := time.NewTicker(p.interval)
	defer t.Stop()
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

// record charges n ticks to node at now: n samples, the earlier ones a tick apart before it, its
// innermost frame running line (0 for none).
func (p *profiler) record(node int, n int64, line int) {
	at := time.Since(p.out.Start)
	var last time.Duration
	if k := len(p.out.Times); k > 0 {
		last = p.out.Times[k-1]
	}
	pn := &p.out.Nodes[node]
	pn.HitCount += int(n)
	if line > 0 {
		if pn.LineTicks == nil {
			pn.LineTicks = map[int]int{}
		}
		pn.LineTicks[line] += int(n)
	}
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
		name := "(program)"
		if p.idle {
			name = "(idle)"
		}
		p.record(p.node(0, profKey{host: name}, ProfileNode{FunctionName: name}), n, 0)
	}
}

// profGCStart sets aside the ticks counted before the collector runs, for the stack the next sample
// finds; profGCEnd charges those counted while it ran to "(garbage collector)" and gives the others
// back.
func (vm *VM) profGCStart() int64 { return vm.prof.ticks.Swap(0) }

func (vm *VM) profGCEnd(before int64) {
	p := vm.prof
	if n := p.ticks.Swap(before); n > 0 {
		p.record(p.node(0, profKey{host: "(garbage collector)"}, ProfileNode{FunctionName: "(garbage collector)"}), n, 0)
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
		if f.flags&frameBuiltin != 0 {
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
		k, run, ok := vm.profKeyOf(node, frames[i])
		if !ok {
			continue
		}
		if j, ok := p.children[k]; ok {
			node = j
			continue
		}
		node = p.node(node, k, vm.profNodeOf(frames[i], k, run))
	}
	if host && vm.profHost.IsObjectLike() {
		name := vm.functionName(vm.profHost.Ref())
		node = p.node(node, profKey{fn: ^uint32(0), host: name}, ProfileNode{FunctionName: name})
	}
	if node == 0 {
		node = p.node(0, profKey{host: "(program)"}, ProfileNode{FunctionName: "(program)"}) // no frame a profile shows
	}
	p.record(node, n, vm.profLine(frames, node))
}

// profLine is the line a sample at node ticks: its innermost script frame's, else its node's own, as
// V8's symbolizer falls back to the code entry's line for a pc of no source position. 0 for none.
func (vm *VM) profLine(frames []traceFrame, node int) int {
	if len(frames) > 0 {
		if line, _ := vm.frameLineCol(frames[0]); line > 0 {
			return line
		}
	}
	return vm.prof.out.Nodes[node].Line
}

// profEnterHost makes fn the innermost host function, giving back the one it replaces for
// profLeaveHost: an embedder's (DefineCallback), whose time is its own node's. A builtin's time is its
// caller's: the host function's that calls it in place, else its JS caller's.
func (vm *VM) profEnterHost(fn value.Value) (value.Value, int) {
	ph, pa := vm.profHost, vm.profHostAt
	if !vm.isCallback(fn) {
		if vm.profHostHere() {
			return ph, pa
		}
		fn = value.Undefined
	}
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

// profKeyOf is the key under parent of the node of frame f in a profile: a host function's by its
// name, a JS function's by its flat id, a spliced function compiled nowhere else by its start in its
// module, with its run; ok is false for a frame a profile does not show.
func (vm *VM) profKeyOf(parent int, f traceFrame) (k profKey, run *bytecode.InlineRun, ok bool) {
	if f.fn&hostFrameBit != 0 {
		return profKey{parent: parent, fn: f.fn, host: vm.frameFunctionName(f)}, nil, true
	}
	if int(f.fn) >= len(vm.fnMid) {
		return profKey{}, nil, false
	}
	k = profKey{parent: parent, fn: f.fn}
	if f.flags&frameInlined == 0 {
		return k, nil, vm.frameVisible(f.fn, f.ip)
	}
	r, ok := vm.inlinedRun(f)
	if !ok {
		return profKey{}, nil, false
	}
	m := vm.modules[vm.fnMid[f.fn]]
	if r.Proto > 0 {
		k.fn = m.fnBase + r.Proto - 1
		return k, nil, true
	}
	k.fn, k.pos = m.fnBase, r.StartPos
	return k, r, true
}

// profNodeOf is the node of frame f, which profKeyOf keyed k: a host function's of its unit's
// script if it has one (a builtin's has none), at no line V8 would know.
func (vm *VM) profNodeOf(f traceFrame, k profKey, run *bytecode.InlineRun) ProfileNode {
	switch {
	case f.fn&hostFrameBit != 0:
		n := ProfileNode{FunctionName: k.host}
		if m, _ := vm.frameProto(f); m.scriptName() != "" {
			n.ScriptName, n.ScriptID = m.scriptName(), m.scriptID
		}
		return n
	case run != nil:
		m := vm.modules[vm.fnMid[f.fn]]
		n := ProfileNode{FunctionName: run.Callee, ScriptName: m.scriptName(), ScriptID: m.scriptID}
		n.Line, n.Column = m.lineCol(max(int(run.StartPos)-1, 0))
		return n
	}
	return vm.profFrame(k.fn)
}

// profFrame is the node of JS function fn, as V8's CodeEntry names it: its debug name ("" for an
// anonymous function), its script's name and id, and where V8 starts it.
func (vm *VM) profFrame(fn uint32) ProfileNode {
	m, idx := vm.frameProto(traceFrame{fn: fn, ip: -1})
	n := ProfileNode{FunctionName: vm.codeName(fn), ScriptName: m.scriptName(), ScriptID: m.scriptID}
	n.Line, n.Column = m.startLineCol(&m.art.Funcs[idx])
	return n
}
