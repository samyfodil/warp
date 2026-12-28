package runtime

import (
	"errors"
	"sort"
	"strconv"
	"strings"

	"github.com/samyfodil/warp/internal/heap"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// The heap graph: what is reachable from the roots now, as V8's heap profiler presents it. A node
// is an object (a function, an array: everything with an object cell), a string, a symbol, a
// bigint or an environment record; the cells an object owns (its extension and hash cells, its
// internal cell, its value boxes) are folded into it. A node's edges are found by the collector's
// own tracer in its Sink mode, so the graph follows the cell layouts exactly as a collection does;
// only an object's entries, elements and prototype are read here, for their names. Nothing is
// freed, so the walk may run where a collection may not (inside a host call).

// Node and edge types, V8's (HeapGraphNode::Type, HeapGraphEdge::Type).
const (
	SnapHidden uint8 = iota
	SnapArray
	SnapString
	SnapObject
	SnapCode
	SnapClosure
	SnapRegExp
	SnapNumber
	SnapNative
	SnapSynthetic
	SnapConsString
	SnapSlicedString
	SnapSymbol
	SnapBigInt
	SnapObjectShape
)

const (
	EdgeContext uint8 = iota
	EdgeElement
	EdgeProperty
	EdgeInternal
	EdgeHidden
	EdgeShortcut
	EdgeWeak
)

// snapNameLimit is V8's --heap-snapshot-string-limit: a string node's name is its first 1024
// characters.
const snapNameLimit = 1024

// GraphNode is one node of the heap graph; Edges index HeapGraph.Edges.
type GraphNode struct {
	Type       uint8
	Name       string
	ID         uint64
	SelfSize   uint64
	FirstEdge  int
	EdgeCount  int
	value      value.Value
	isNumberID bool
	upvals     uint32 // a closure's upvalue cell, the node standing for its context
}

// GraphEdge is one edge: Name for a named edge, Index for an element or hidden one.
type GraphEdge struct {
	Type  uint8
	Name  string
	Index uint32
	To    int
}

// HeapGraph is the heap at one moment. Nodes[0] is the synthetic root, Nodes[1] "(GC roots)".
type HeapGraph struct {
	Nodes []GraphNode
	Edges []GraphEdge
}

// ErrHeapGraphUnavailable is a heap walk refused because a compiled activation on the stack could
// not be scanned precisely, the condition under which a collection waits too.
var ErrHeapGraphUnavailable = errors.New("the heap cannot be walked from here: a compiled frame on the stack has no precise map")

type graphBuilder struct {
	vm           *VM
	g            *HeapGraph
	nodeOf       map[uint32]int
	queue        []int
	numbers      bool
	nextNumberID uint64
	kConstructor uint32
	kName        uint32
	kPrototype   uint32
	children     []value.Value
}

// HeapGraph walks everything reachable from the roots. numbers gives each non-integer number a
// property holds a node of its own (exposeNumericValues).
func (vm *VM) HeapGraph(numbers bool) (*HeapGraph, error) {
	b := &graphBuilder{vm: vm, g: &HeapGraph{}, nodeOf: map[uint32]int{}, numbers: numbers, nextNumberID: 1 << 34}
	var err error
	if b.kConstructor, err = vm.internPropKey("constructor"); err != nil {
		return nil, err
	}
	if b.kName, err = vm.internPropKey("name"); err != nil {
		return nil, err
	}
	if b.kPrototype, err = vm.internPropKey("prototype"); err != nil {
		return nil, err
	}
	// The walk and its root list mark what they visit. The marks are put back as they were: in
	// generational mode they are the old cells, which the next collection needs, and an incremental
	// mark under way keeps its own, and the cells it scheduled for its steps (SetAside).
	vm.flushHost()
	pre := vm.mem.SaveMarks()
	defer vm.mem.RestoreMarks(pre)
	t := &vm.tracer
	defer t.SetAside()()
	defer func() { vm.gcLowered = nil }()
	roots, err := vm.graphRoots()
	if err != nil {
		return nil, err
	}
	vm.mem.ClearMarks()
	t.Sink = func(v value.Value) { b.children = append(b.children, v) }
	defer func() { t.Sink = nil }()

	b.g.Nodes = append(b.g.Nodes,
		GraphNode{Type: SnapSynthetic, Name: "", ID: 1},
		GraphNode{Type: SnapSynthetic, Name: "(GC roots)", ID: 3})
	b.g.Nodes[0].FirstEdge = 0
	b.edge(EdgeElement, "", 1, 1)
	b.g.Nodes[0].EdgeCount = 1
	b.g.Nodes[1].FirstEdge = len(b.g.Edges)
	n := 0
	for _, r := range roots {
		if to, ok := b.node(r); ok {
			n++
			b.edge(EdgeElement, "", uint32(n), to)
		}
	}
	b.g.Nodes[1].EdgeCount = len(b.g.Edges) - b.g.Nodes[1].FirstEdge
	for len(b.queue) > 0 {
		i := b.queue[0]
		b.queue = b.queue[1:]
		b.expand(i)
	}
	return b.g, nil
}

// graphRoots is markRootSet's root list, the tenured cells the barrier caught aside: they are
// reached through the graph.
func (vm *VM) graphRoots() ([]value.Value, error) {
	vm.flushHost()
	vm.gcLowered = nil
	if vm.loweredDepth > 0 {
		ls, ok := vm.nat.ScanParked()
		if !ok {
			return nil, ErrHeapGraphUnavailable
		}
		vm.gcLowered = &ls
	}
	var roots []value.Value
	t := &vm.tracer
	t.Sink = func(v value.Value) { roots = append(roots, v) }
	vm.markRootSet()
	t.Sink = nil
	return roots, nil
}

// upvalsNode is the node of a closure's upvalue cell: its captured variables, V8's Context.
func (b *graphBuilder) upvalsNode(ref uint32) int {
	if i, ok := b.nodeOf[ref]; ok {
		return i
	}
	i := len(b.g.Nodes)
	b.nodeOf[ref] = i
	b.g.Nodes = append(b.g.Nodes, GraphNode{ID: uint64(ref)*2 + 1, upvals: ref})
	b.queue = append(b.queue, i)
	return i
}

func (b *graphBuilder) edge(typ uint8, name string, index uint32, to int) {
	b.g.Edges = append(b.g.Edges, GraphEdge{Type: typ, Name: name, Index: index, To: to})
}

// resolve reads through a value box to the value it holds.
func (b *graphBuilder) resolve(v value.Value) value.Value {
	for v.IsBox() {
		v = b.vm.readBox(v.Ref())
	}
	return v
}

// node is v's node, made and queued on first sight; ok is false for a value with no node.
func (b *graphBuilder) node(v value.Value) (int, bool) {
	v = b.resolve(v)
	if !(v.IsObjectLike() || v.IsString() || v.IsSymbol() || v.IsBigInt() || v.IsEnv() || v.IsContext()) || v.Ref() == 0 {
		return 0, false
	}
	if i, ok := b.nodeOf[v.Ref()]; ok {
		return i, true
	}
	i := len(b.g.Nodes)
	b.nodeOf[v.Ref()] = i
	b.g.Nodes = append(b.g.Nodes, GraphNode{ID: uint64(v.Ref())*2 + 1, value: v})
	b.queue = append(b.queue, i)
	return i, true
}

// valueEdge is an edge to v, or to a number node of its own when numbers asks for one.
func (b *graphBuilder) valueEdge(typ uint8, name string, index uint32, v value.Value) {
	v = b.resolve(v)
	if to, ok := b.node(v); ok {
		b.edge(typ, name, index, to)
		return
	}
	if b.numbers && v.IsNumber() {
		f := v.Number()
		if f == float64(int32(f)) && !(f == 0 && 1/f < 0) {
			return
		}
		i := len(b.g.Nodes)
		b.g.Nodes = append(b.g.Nodes, GraphNode{Type: SnapNumber, Name: strconv.FormatFloat(f, 'g', -1, 64),
			ID: b.nextNumberID, SelfSize: 16, FirstEdge: len(b.g.Edges), isNumberID: true})
		b.nextNumberID += 2
		b.edge(typ, name, index, i)
	}
}

func (b *graphBuilder) cellSize(ref uint32) uint64 {
	if ref == 0 {
		return 0
	}
	return uint64(b.vm.mem.Cell(mem.Ref(ref)).Size)
}

// expand fills in node i: its type, name, size and edges.
func (b *graphBuilder) expand(i int) {
	v := b.g.Nodes[i].value
	first := len(b.g.Edges)
	var typ uint8
	var name string
	var size uint64
	switch {
	case b.g.Nodes[i].upvals != 0:
		typ, name, size = SnapObject, "system / Context", b.upvalsEdges(b.g.Nodes[i].upvals)
	case v.IsString():
		typ, name, size = b.stringNode(v.Ref())
	case v.IsSymbol():
		typ, name, size = SnapSymbol, "symbol", b.cellSize(v.Ref())
		if d := b.vm.readU32(v.Ref(), value.SymDescOff); d != 0 {
			b.valueEdge(EdgeInternal, "name", 0, value.NewString(d))
		}
	case v.IsBigInt():
		typ, name, size = SnapBigInt, "bigint", b.cellSize(v.Ref())
	case v.IsEnv():
		typ, name, size = SnapObject, "system / Context", b.envNode(v.Ref())
	case v.IsContext():
		typ, name, size = SnapObject, "system / Context", b.contextNode(v.Ref())
	default:
		typ, name, size = b.objectNode(v)
	}
	n := &b.g.Nodes[i]
	n.Type, n.Name, n.SelfSize = typ, name, size
	n.FirstEdge, n.EdgeCount = first, len(b.g.Edges)-first
}

func (b *graphBuilder) stringNode(ref uint32) (uint8, string, uint64) {
	if b.vm.heap.IsCons(ref) {
		b.valueEdge(EdgeInternal, "first", 0, value.NewString(b.vm.readU32(ref, value.ConsLeftOff)))
		b.valueEdge(EdgeInternal, "second", 0, value.NewString(b.vm.readU32(ref, value.ConsRightOff)))
		return SnapConsString, "(concatenated string)", b.cellSize(ref)
	}
	s := b.vm.mem.ReadString(mem.Ref(ref))
	return SnapString, truncateUnits(s, snapNameLimit), b.cellSize(ref)
}

// truncateUnits cuts s to its first n UTF-16 code units.
func truncateUnits(s string, n int) string {
	units := 0
	for i, r := range s {
		w := 1
		if r > 0xFFFF {
			w = 2
		}
		if units+w > n {
			return s[:i]
		}
		units += w
	}
	return s
}

// contextNode is a closure context's edges: its parent and each slot (docs/72).
func (b *graphBuilder) contextNode(ref uint32) uint64 {
	h := &b.vm.heap
	if p := h.ContextParent(ref); p != 0 {
		b.valueEdge(EdgeInternal, "previous", 0, value.NewContext(p))
	}
	for j, n := uint16(0), h.ContextLen(ref); j < n; j++ {
		b.valueEdge(EdgeContext, strconv.Itoa(int(j)), 0, h.ReadContextSlot(ref, j))
	}
	return b.cellSize(ref)
}

func (b *graphBuilder) envNode(ref uint32) uint64 {
	vm := b.vm
	size := b.cellSize(ref)
	if parent := vm.readU32(ref, value.EnvParentOff); parent != 0 {
		b.valueEdge(EdgeInternal, "previous", 0, value.NewEnv(parent))
	}
	if obj := vm.readU32(ref, value.EnvObjOff); obj != 0 {
		b.valueEdge(EdgeInternal, "extension", 0, value.NewObject(obj))
	}
	if dict := vm.readU32(ref, value.EnvDictOff); dict != 0 {
		b.valueEdge(EdgeInternal, "dict", 0, value.NewObject(dict))
	}
	n := vm.readU32(ref, value.EnvNSlotsOff)
	for j := uint32(0); j < n; j++ {
		if box := vm.readU32(ref, value.EnvSlotsOff+int(j)*4); box != 0 {
			size += b.cellSize(box)
			b.valueEdge(EdgeContext, strconv.Itoa(int(j)), 0, vm.readBox(box))
		}
	}
	return size
}

func (b *graphBuilder) objectNode(v value.Value) (uint8, string, uint64) {
	vm := b.vm
	ref := v.Ref()
	size := b.cellSize(ref)
	for next := vm.readU32(ref, value.ObjNextOff); next != 0; next = vm.readU32(next, value.ExtNextOff) {
		size += b.cellSize(next)
	}
	size += b.cellSize(vm.heap.HashRef(ref))

	vm.forEachEntry(ref, func(cellRef uint32, eOff int, nameRef uint32) bool {
		flags := vm.readU32(cellRef, eOff+value.PropFlagsOff)
		typ, name := EdgeProperty, b.keyName(nameRef)
		if flags&value.PropPrivate != 0 && vm.isSymbolKey(nameRef) {
			typ = EdgeInternal // a private symbol's element
		} else if flags&value.PropPrivate != 0 {
			raw := vm.mem.ReadString(mem.Ref(nameRef))
			if i := strings.LastIndexByte(raw, 0); len(raw) > 1 && raw[1] == '#' && i > 0 {
				name = "#" + raw[i+1:]
			} else {
				typ, name = EdgeInternal, strings.TrimPrefix(raw, "\x00")
			}
		}
		if flags&value.PropAccessor != 0 {
			acc := vm.heap.EntryPayload(cellRef, eOff)
			size += b.cellSize(acc)
			b.valueEdge(typ, "get "+name, 0, vm.accessorGetter(acc))
			b.valueEdge(typ, "set "+name, 0, vm.accessorSetter(acc))
			return true
		}
		raw := vm.entryRaw(cellRef, eOff)
		if raw.IsBox() {
			size += b.cellSize(raw.Ref())
		}
		b.valueEdge(typ, name, 0, raw)
		return true
	})

	if internal := vm.objInternal(ref); internal != 0 {
		size += b.cellSize(internal)
		b.internalEdges(internal)
	}
	if proto := vm.readU32(ref, value.ObjProtoOff); proto != 0 {
		b.valueEdge(EdgeProperty, "__proto__", 0, value.NewObject(proto))
	}
	typ, name := b.objectName(v)
	return typ, name, size
}

// keyName is a property key's name: the string, or a symbol's "<symbol description>".
func (b *graphBuilder) keyName(nameRef uint32) string {
	vm := b.vm
	if vm.isSymbolKey(nameRef) {
		d := vm.readU32(nameRef, value.SymDescOff)
		if d == 0 {
			return "<symbol>"
		}
		return "<symbol " + b.flat(d) + ">"
	}
	return b.flat(nameRef)
}

// flat is a string cell's content, read without flattening a cons string (the walk allocates
// nothing), cut at the name limit.
func (b *graphBuilder) flat(ref uint32) string {
	var sb strings.Builder
	stack := []uint32{ref}
	for len(stack) > 0 && sb.Len() < snapNameLimit*3 {
		r := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if r == 0 {
			continue
		}
		if b.vm.heap.IsCons(r) {
			stack = append(stack, b.vm.readU32(r, value.ConsRightOff), b.vm.readU32(r, value.ConsLeftOff))
			continue
		}
		sb.WriteString(b.vm.mem.ReadString(mem.Ref(r)))
	}
	return truncateUnits(sb.String(), snapNameLimit)
}

// internalEdges are an object's internal cell's references: an array's elements by index, the
// rest as the tracer finds them.
func (b *graphBuilder) internalEdges(internal uint32) {
	vm := b.vm
	h := vm.heap
	switch vm.mem.Cell(mem.Ref(internal)).Tag {
	case value.TagElements:
		if h.Stride8(internal) {
			return
		}
		length := vm.readU32(internal, value.ElemLengthOff)
		if c := vm.readU32(internal, value.ElemCapOff); c < length {
			length = c
		}
		for j := range length {
			s := h.RawSlot(internal, j)
			if s.IsElemDesc() {
				s = h.DescValue(s.Ref())
			}
			b.valueEdge(EdgeElement, "", j, s)
		}
		return
	case value.TagArrayDict:
		capn := vm.readU32(internal, value.ADCapOff)
		for j := uint32(0); j < capn; j++ {
			if h.AdState(internal, j) == value.ADStateLive {
				b.valueEdge(EdgeElement, "", vm.readU32(internal, heap.AdBucketOff(j)+value.ADKeyOff), h.AdValue(internal, j))
			}
		}
		return
	case value.TagObject:
		b.valueEdge(EdgeInternal, "dict", 0, value.NewObject(internal))
		return
	case value.TagWeakMapTable, value.TagWeakSetTable:
		// A key is a weak edge; a WeakMap value is held through its key, an internal edge here.
		g := vm.geometry(internal)
		for i := range vm.readU32(internal, value.HTUsedOff) {
			k := h.HtKey(internal, g.DataBase, g.Stride, i)
			if k.IsMissing() {
				continue
			}
			b.valueEdge(EdgeWeak, "", i, k)
			if g.Stride == mapStride {
				b.valueEdge(EdgeInternal, "value", 0, h.HtValue(internal, g.DataBase, g.Stride, i))
			}
		}
		return
	case value.TagFuncCell:
		if home := vm.readU32(internal, value.FuncHomeOff); home != 0 {
			b.valueEdge(EdgeInternal, "home_object", 0, value.NewObject(home))
		}
		if up := vm.readU32(internal, value.FuncUpvalsOff); up != 0 {
			if vm.mem.Cell(mem.Ref(up)).Tag == value.TagContext {
				b.valueEdge(EdgeInternal, "context", 0, value.NewContext(up))
			} else {
				b.edge(EdgeInternal, "context", 0, b.upvalsNode(up))
			}
		}
		if env := vm.readU32(internal, value.FuncEnvOff); env != 0 {
			if vm.mem.Cell(mem.Ref(env)).Tag == value.TagEnv {
				b.valueEdge(EdgeInternal, "scope", 0, value.NewEnv(env))
			} else {
				b.valueEdge(EdgeInternal, "globals", 0, value.NewObject(env))
			}
		}
		if pe := vm.readU32(internal, value.FuncPrivEnvOff); pe != 0 {
			b.valueEdge(EdgeInternal, "private_scope", 0, value.NewEnv(pe))
		}
		if bi := vm.readU32(internal, value.FuncBuiltinsOff); bi != 0 && vm.mem.Cell(mem.Ref(bi)).Tag != value.TagShape {
			b.valueEdge(EdgeInternal, "builtins", 0, value.NewObject(bi))
		}
		return
	}
	b.children = b.children[:0]
	vm.tracer.MarkInternalCell(internal)
	vm.tracer.Drain()
	kids := append([]value.Value(nil), b.children...)
	for j, c := range kids {
		c = b.resolve(c)
		if c.IsEnv() {
			b.valueEdge(EdgeInternal, "context", 0, c)
			continue
		}
		b.valueEdge(EdgeInternal, strconv.Itoa(j), 0, c)
	}
}

// upvalsEdges are a closure's captured variables, each through its box.
func (b *graphBuilder) upvalsEdges(up uint32) uint64 {
	size := b.cellSize(up)
	n := (b.vm.mem.Cell(mem.Ref(up)).Size - uint32(mem.CellHeaderSize)) / 4
	for j := uint32(0); j < n; j++ {
		if box := b.vm.readU32(up, int(j)*4); box != 0 {
			size += b.cellSize(box)
			b.valueEdge(EdgeContext, strconv.Itoa(int(j)), 0, b.vm.readBox(box))
		}
	}
	return size
}

// objectName is V8's: a closure by its function's name, a regexp by its source, any other object
// by its constructor's name.
func (b *graphBuilder) objectName(v value.Value) (uint8, string) {
	vm := b.vm
	ref := v.Ref()
	if v.IsFunction() {
		return SnapClosure, b.ownName(ref)
	}
	if internal := vm.objInternal(ref); internal != 0 {
		if vm.mem.Cell(mem.Ref(internal)).Tag == value.TagRegExp {
			return SnapRegExp, b.flat(vm.readU32(internal, value.ReSourceOff))
		}
	}
	start := ref
	if c, ok := b.ownData(ref, b.kConstructor); ok && c.IsFunction() {
		if p, ok := b.ownData(c.Ref(), b.kPrototype); ok && p.IsObjectLike() && p.Ref() == ref {
			start = vm.readU32(ref, value.ObjProtoOff) // a constructor's prototype is named as V8 names one
		}
	}
	for p, depth := start, 0; p != 0 && depth < 64; depth++ {
		if c, ok := b.ownData(p, b.kConstructor); ok && c.IsFunction() {
			if n := b.ownName(c.Ref()); n != "" {
				return SnapObject, n
			}
			break
		}
		p = vm.readU32(p, value.ObjProtoOff)
	}
	return SnapObject, "Object"
}

// ownData is ref's own data property key, found without allocating: a lazy function's deferred
// props are not made (a deferred prototype is no object yet, so not the one asked about), and a
// shape's lookup is not built.
func (b *graphBuilder) ownData(ref, key uint32) (value.Value, bool) {
	cell, off, flags, found := b.vm.heap.OwnEntryFind(ref, key, value.PropPrivate)
	if !found || flags&value.PropAccessor != 0 {
		return value.Undefined, false
	}
	return b.resolve(b.vm.entryValue(cell, off)), true
}

// ownName is an object's own "name" data property when it is a string, read without making a lazy
// function's (FuncFlagLazyMeta), which a snapshot must not allocate.
func (b *graphBuilder) ownName(ref uint32) string {
	if cell := b.vm.lazyFuncCell(ref, value.FuncFlagLazyMeta); cell != 0 {
		_, name := b.vm.lazyMeta(cell)
		return name
	}
	v, ok := b.ownData(ref, b.kName)
	if !ok || !v.IsString() {
		return ""
	}
	return b.flat(v.Ref())
}

// QueryObjects is every reachable object whose prototype chain holds proto, the heap walk's
// filter V8's QueryObjects runs.
func (vm *VM) QueryObjects(proto value.Value) ([]value.Value, error) {
	if !proto.IsObjectLike() {
		return nil, nil
	}
	g, err := vm.HeapGraph(false)
	if err != nil {
		return nil, err
	}
	var out []value.Value
	for _, n := range g.Nodes[2:] {
		v := n.value
		if !v.IsObjectLike() || n.isNumberID {
			continue
		}
		for p, depth := vm.readU32(v.Ref(), value.ObjProtoOff), 0; p != 0 && depth < 1<<16; depth++ {
			if p == proto.Ref() {
				out = append(out, v)
				break
			}
			p = vm.readU32(p, value.ObjProtoOff)
		}
	}
	// V8 walks its heap by address; the graph's order is the order roots reached each object.
	sort.Slice(out, func(i, j int) bool { return out[i].Ref() < out[j].Ref() })
	return out, nil
}
