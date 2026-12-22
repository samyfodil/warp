package runtime

import (
	"cmp"
	"maps"
	"math"
	"math/rand/v2"
	"slices"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
)

// A sampling heap profile records the stacks that allocate, as V8's SamplingHeapProfiler does. The
// memory's allocation observer steps by intervals drawn from an exponential distribution of the
// profile's mean interval, V8's Poisson sampling, and the allocation that crosses a step is sampled:
// its stack is walked there and then, from the innermost frame up to depth frames. A sample lasts
// as long as its cell. The collector's weak pass drops those whose cells it found dead, and a node
// with no live sample left at or under it goes with them, as in V8.
//
// The stack is V8's JavaScript stack: script functions (a spliced one its own node, as in the CPU
// profile), and the builtins and embedder functions it shows frames of, by name and of no script.
// An allocation with no JS running is "(V8 API)"'s.

// HeapProfile is a sampling heap profile, V8's v8::AllocationProfile: the tree of the stacks of the
// samples still live, and those samples.
type HeapProfile struct {
	// Nodes is the tree, Nodes[0] its root "(root)", each node's children in V8's order: the
	// functions of no script first, by name, then the others by script and start.
	Nodes   []HeapProfileNode
	Samples []HeapSample // by ordinal
}

// HeapProfileNode is a node of a heap profile's tree: a function called from its parent's (Parent,
// -1 for the root), named and placed as a CPU profile's node is, with the samples taken in it.
type HeapProfileNode struct {
	Parent       int
	Children     []int
	ID           int // in the order the profile made the nodes, from 1
	FunctionName string
	ScriptName   string
	ScriptID     int
	Line, Column int // 1-based, of where V8 starts the function; 0 when unknown
	Allocations  []HeapAllocation
}

// HeapAllocation is Count cells of Size bytes, the count of samples of that size scaled to an
// estimate of the cells allocated, as V8's ScaleSample scales it.
type HeapAllocation struct {
	Size, Count uint64
}

// HeapSample is a live sampled cell: its size, the estimate of the cells it stands for (Count, as
// HeapAllocation's), its node, and its ordinal among the samples taken, from 1.
type HeapSample struct {
	Node        int
	Size, Count uint64
	Ordinal     uint64
}

// heapProfiler is a sampling heap profile being recorded.
type heapProfiler struct {
	rate     float64
	depth    int
	rng      *rand.Rand
	nodes    []heapNode
	free     []int32
	children map[profKey]int32
	samples  map[mem.Ref]heapSample
	lastID   int
	ordinal  uint64
	frames   []traceFrame
}

// heapNode is a node of the tree being recorded: its live samples by size (and those of cells still
// to be made with them, in count), and how many children it has.
type heapNode struct {
	key    profKey
	id     int
	kids   int
	count  int
	allocs map[uint32]uint64
	order  uint64
	node   ProfileNode
}

type heapSample struct {
	node    int32
	size    uint32
	ordinal uint64
}

// heapNoScript is the key a node of no script's has: by name alone, as V8 keys one.
const heapNoScript = hostFrameBit

// StartSamplingHeapProfiler starts sampling the allocations about every interval bytes (V8's default
// is 512 KB), each sample's stack depth frames deep at most, and reports whether it started: false
// while one runs, as V8's does.
func (vm *VM) StartSamplingHeapProfiler(interval uint64, depth int) bool {
	if vm.heapProf != nil {
		return false
	}
	h := &heapProfiler{rate: float64(max(interval, 1)), depth: max(depth, 1), rng: rand.New(rand.NewPCG(rand.Uint64(), rand.Uint64())),
		children: map[profKey]int32{}, samples: map[mem.Ref]heapSample{}}
	h.lastID = 1
	h.nodes = []heapNode{{id: 1, node: ProfileNode{Parent: -1, FunctionName: "(root)"}}}
	vm.heapProf = h
	vm.mem.ObserveAllocations(heapObserver{vm}, h.next())
	return true
}

// heapObserver is the memory's allocation observer for the heap profile.
type heapObserver struct{ vm *VM }

func (o heapObserver) Step(ref mem.Ref, size uint32) uintptr { return o.vm.heapStep(ref, size) }
func (o heapObserver) Made(ref mem.Ref, size uint32)         { o.vm.heapProf.made(ref, size) }

// StopSamplingHeapProfiler stops the profile StartSamplingHeapProfiler started and returns it, nil if
// none runs.
func (vm *VM) StopSamplingHeapProfiler() *HeapProfile {
	h := vm.heapProf
	if h == nil {
		return nil
	}
	vm.mem.ObserveAllocations(nil, 0)
	vm.heapProf = nil
	return h.profile()
}

// next is the bytes to the next sample, V8's GetNextSampleInterval: an exponential variate of mean
// rate, at least a word, and at most a span no memory allocates.
func (h *heapProfiler) next() uintptr {
	return uintptr(min(max(h.rng.ExpFloat64()*h.rate, 8), 1<<62))
}

// heapStep is the allocation observer's step: the cell at ref of size bytes is sampled, or, size 0,
// the cell about to be made there.
func (vm *VM) heapStep(ref mem.Ref, size uint32) uintptr {
	h := vm.heapProf
	if s, ok := h.samples[ref]; ok {
		h.drop(ref, s)
	}
	node := vm.heapStackNode(h)
	h.nodes[node].count++
	h.ordinal++
	h.samples[ref] = heapSample{node: node, ordinal: h.ordinal}
	if size != 0 {
		h.made(ref, size)
	}
	return h.next()
}

// made gives the sample of the cell at ref, still to be made when it was taken, the cell's size:
// 0 when none was made, which drops it.
func (h *heapProfiler) made(ref mem.Ref, size uint32) {
	s, ok := h.samples[ref]
	if !ok || s.size != 0 {
		return
	}
	if size == 0 {
		h.drop(ref, s)
		return
	}
	s.size = size
	h.samples[ref] = s
	n := &h.nodes[s.node]
	if n.allocs == nil {
		n.allocs = map[uint32]uint64{}
	}
	n.allocs[size]++
}

// heapStackNode is the node of the running stack, made as it is walked.
func (vm *VM) heapStackNode(h *heapProfiler) int32 {
	frames := h.frames[:0]
	vm.walkStack(func(f traceFrame) bool {
		frames = append(frames, f)
		return len(frames) < h.depth
	})
	h.frames = frames
	node := int32(0)
	for i := len(frames) - 1; i >= 0; i-- {
		k, run, ok := vm.profKeyOf(int(node), frames[i])
		if !ok {
			continue
		}
		if k.fn&hostFrameBit != 0 {
			k.fn = heapNoScript
		}
		if j, ok := h.children[k]; ok {
			node = j
			continue
		}
		node = h.add(k, vm.profNodeOf(frames[i], k, run), vm.heapOrder(frames[i], k, run))
	}
	if node == 0 {
		k := profKey{fn: heapNoScript, host: "(V8 API)"}
		if j, ok := h.children[k]; ok {
			return j
		}
		node = h.add(k, ProfileNode{FunctionName: k.host}, 0)
	}
	return node
}

// heapOrder is where V8 sorts the node of frame f among its siblings (its FunctionId): 0 for a
// function of no script's, else by its script and its start.
func (vm *VM) heapOrder(f traceFrame, k profKey, run *bytecode.InlineRun) uint64 {
	if k.fn == heapNoScript {
		return 0
	}
	if run != nil {
		return uint64(vm.modules[vm.fnMid[f.fn]].scriptID)<<32 | uint64(run.StartPos)
	}
	m, idx := vm.frameProto(traceFrame{fn: k.fn, ip: -1})
	return uint64(m.scriptID)<<32 | uint64(m.art.Funcs[idx].StartPos)
}

// add makes node n the child keyed k.
func (h *heapProfiler) add(k profKey, n ProfileNode, order uint64) int32 {
	h.lastID++
	hn := heapNode{key: k, id: h.lastID, order: order, node: n}
	var i int32
	if l := len(h.free); l > 0 {
		i, h.free = h.free[l-1], h.free[:l-1]
		h.nodes[i] = hn
	} else {
		i = int32(len(h.nodes))
		h.nodes = append(h.nodes, hn)
	}
	h.nodes[k.parent].kids++
	h.children[k] = i
	return i
}

// drop forgets the sample of the cell at ref, and the nodes that leaves with no sample at or under
// them.
func (h *heapProfiler) drop(ref mem.Ref, s heapSample) {
	delete(h.samples, ref)
	n := &h.nodes[s.node]
	n.count--
	if s.size != 0 {
		if n.allocs[s.size]--; n.allocs[s.size] == 0 {
			delete(n.allocs, s.size)
		}
	}
	for i := s.node; i != 0; {
		n := &h.nodes[i]
		if n.count != 0 || n.kids != 0 {
			return
		}
		delete(h.children, n.key)
		parent := int32(n.key.parent)
		h.nodes[parent].kids--
		*n = heapNode{}
		h.free = append(h.free, i)
		i = parent
	}
}

// heapProfWeakPass is the collector's weak step for the heap profile: the samples whose cells it
// found dead go.
func (vm *VM) heapProfWeakPass() {
	h := vm.heapProf
	if h == nil {
		return
	}
	for ref, s := range h.samples {
		if !vm.finRegLive(uint32(ref)) {
			h.drop(ref, s)
		}
	}
}

// heapProfFreed forgets the sample of the cell at ref, which is freed.
func (vm *VM) heapProfFreed(ref mem.Ref) {
	if h := vm.heapProf; h != nil {
		if s, ok := h.samples[ref]; ok {
			h.drop(ref, s)
		}
	}
}

// profile is the profile recorded: V8's GetAllocationProfile.
func (h *heapProfiler) profile() *HeapProfile {
	kids := make([][]int32, len(h.nodes))
	for _, i := range h.children {
		p := h.nodes[i].key.parent
		kids[p] = append(kids[p], i)
	}
	p := &HeapProfile{}
	at := make([]int, len(h.nodes))
	var add func(i int32, parent int)
	add = func(i int32, parent int) {
		n := &h.nodes[i]
		out := HeapProfileNode{Parent: parent, ID: n.id, FunctionName: n.node.FunctionName, ScriptName: n.node.ScriptName,
			ScriptID: n.node.ScriptID, Line: n.node.Line, Column: n.node.Column}
		for _, size := range slices.Sorted(maps.Keys(n.allocs)) {
			out.Allocations = append(out.Allocations, HeapAllocation{Size: uint64(size), Count: h.scale(size, n.allocs[size])})
		}
		at[i] = len(p.Nodes)
		p.Nodes = append(p.Nodes, out)
		if parent >= 0 {
			p.Nodes[parent].Children = append(p.Nodes[parent].Children, at[i])
		}
		c := kids[i]
		slices.SortFunc(c, func(a, b int32) int {
			x, y := &h.nodes[a], &h.nodes[b]
			return cmp.Or(cmp.Compare(x.order, y.order), cmp.Compare(x.node.FunctionName, y.node.FunctionName))
		})
		for _, k := range c {
			add(k, at[i])
		}
	}
	add(0, -1)
	for _, s := range h.samples {
		if s.size == 0 {
			continue
		}
		p.Samples = append(p.Samples, HeapSample{Node: at[s.node], Size: uint64(s.size), Count: h.scale(s.size, 1), Ordinal: s.ordinal})
	}
	slices.SortFunc(p.Samples, func(a, b HeapSample) int { return cmp.Compare(a.Ordinal, b.Ordinal) })
	return p
}

// scale is count samples of size bytes scaled to the cells they stand for, V8's ScaleSample: a cell
// of size bytes is sampled with probability 1-e^(-size/rate).
func (h *heapProfiler) scale(size uint32, count uint64) uint64 {
	return uint64(float64(count)/(1-math.Exp(-float64(size)/h.rate)) + 0.5)
}
