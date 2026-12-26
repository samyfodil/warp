package heap

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// Tracer marks what a value reaches through the shared cell layouts (docs/56 §7.44): one routine per
// tag, whichever runtime allocated the cell. The runtime supplies its roots and, through Hook, the
// cells whose tracing needs its own state (a JS generator's parked frame, the SharedArrayBuffer
// census).
type Tracer struct {
	H   *Heap
	buf []value.Value // the drain loop's explicit work stack (grow-only scratch; empty outside a mark)

	// Hook traces an internal cell of tag value.TagGenerator or value.TagArrayBuffer: both need the
	// runtime's state. Nil means such cells are leaves.
	Hook func(tag uint8, ref uint32)
	// FuncCell receives each function cell the mark reaches, for the runtime to note the realm the
	// function belongs to (a realm is live while any of its functions is). Nil means none is noted.
	FuncCell func(cell uint32)
	// Other receives a value of a kind no shared layout describes, for the runtime that owns the kind
	// to trace. Nil means such values hold no refs.
	Other func(v value.Value)
	// WeakInternal says whether the object at obj, whose internal cell is an object, names it without
	// holding it: a view of that object's entries, which must not keep it alive. The tracer neither
	// marks nor enumerates such a link. Nil means every internal object is held.
	WeakInternal func(obj uint32) bool
	// Sink, when set, receives each value the drain would trace next instead of tracing it: what a
	// root list or a cell reaches directly, for a walk of the heap graph (a heap snapshot). The
	// cells marked meanwhile (boxes, frames, reactions) stay marked until mem's ClearMarks.
	Sink func(v value.Value)
	// Weak lists the WeakMap and WeakSet tables the mark reached. Their keys are held weakly, and a
	// WeakMap value only while its key is live (an ephemeron): MarkEphemerons marks those values,
	// ClearDeadWeak drops the entries whose key died.
	Weak []uint32
	// TableEdges counts the values a kind rule dispatched in the drain, OtherEdges the values handed
	// to Other: how much of a runtime's tracing its rules cover.
	TableEdges, OtherEdges uint64

	rules    [ruleKinds]KindRule // what Drain does with a value of each kind; zero is MarkOne's dispatch
	hasRules bool                // some kind has a rule
	noMark   bool                // Children is enumerating: nothing is marked, and nothing counts as marked
	enumBuf  []value.Value       // the work stack an enumeration keeps for the next (grow-only scratch)
	objBuf   []value.Value       // ObjectChildren's scratch
	shapeBuf []uint32            // MarkShape's work stack (grow-only scratch)

	// stepping is on while an incremental mark's start and steps trace (SetStepping), and marked
	// holds what Mark marked meanwhile, for EndSteps to make old.
	stepping bool
	marked   []mem.Ref
}

// Mark marks the cell at ref, except while Children enumerates. A Hook marks through it.
func (t *Tracer) Mark(ref mem.Ref) {
	if !t.noMark {
		t.H.Mem.Mark(ref)
		if t.stepping {
			t.marked = append(t.marked, ref)
		}
	}
}

// Marked reports a mark on the cell at ref; nothing is marked while Children enumerates.
func (t *Tracer) Marked(ref mem.Ref) bool { return !t.noMark && t.H.Mem.IsMarked(ref) }

// tryMark is Marked and Mark in one: it marks the cell at ref and reports whether it was unmarked.
// While Children enumerates it marks nothing and reports true.
func (t *Tracer) tryMark(ref uint32) bool {
	switch {
	case t.noMark:
		return true
	case t.stepping:
		return t.H.Mem.TryMarkOld(mem.Ref(ref))
	}
	return t.H.Mem.TryMark(mem.Ref(ref))
}

// SetStepping turns on the tracing an incremental mark's start and steps do, between which the
// program runs (docs/83 §3): a cell is marked with mem.TryMarkOld or, through Mark, made old when
// the step ends (EndStep), and MarkReachable only schedules what Step scans.
func (t *Tracer) SetStepping(on bool) { t.stepping = on }

// Stepping reports whether SetStepping is on.
func (t *Tracer) Stepping() bool { return t.stepping }

// EndStep makes old what Mark marked since the step began (mem.MarkOld): the program, which runs
// from here, must take the barrier on a store into it. A free block Mark reached through a stale ref
// loses the mark.
func (t *Tracer) EndStep() { t.makeOld() }

// makeOld makes old what Mark marked since it last ran, and returns the cells' bytes.
func (t *Tracer) makeOld() (bytes uintptr) {
	for _, ref := range t.marked {
		bytes += t.H.Mem.MarkOld(ref)
	}
	t.marked = t.marked[:0]
	return bytes
}

// Finish scans what the steps left, in a final pause. No program runs in it: the cells freed or born
// again since they were scheduled, which Step would skip, are dropped first, and the drain checks
// nothing, nor does one a scan nests (MarkReachable).
func (t *Tracer) Finish() {
	kept := t.buf[:0]
	for _, v := range t.buf {
		if _, ok := t.scheduled(v); ok {
			kept = append(kept, v)
		}
	}
	t.buf = kept
	t.Drain()
}

// DropWork empties the work stack of a mark that is abandoned.
func (t *Tracer) DropWork() { t.buf = t.buf[:0] }

// SetAside gives a walk of the heap graph (Sink) a work stack of its own and returns the func that
// puts the old one back: an incremental mark under way keeps the cells it scheduled for its steps.
func (t *Tracer) SetAside() (restore func()) {
	buf := t.buf
	t.buf = nil
	return func() { t.buf = buf }
}

// Step scans scheduled cells until it has marked budget bytes or none is left, and reports whether
// none is. A scan's bytes are the scanned cell's and those of the cells it marked whole (an object's
// elements, extension blocks and hash index, strings, a container's storage), which are made old as
// it goes: the units of the collector's measured speed, the heap's bytes. A cell freed since it was
// scheduled lost its mark, and one born at its start since is unmarked or of another tag: Step skips
// both.
func (t *Tracer) Step(budget uintptr) bool {
	var used uintptr
	for n := len(t.buf); n > 0 && used < budget; n = len(t.buf) {
		v := t.buf[n-1]
		t.buf = t.buf[:n-1]
		if size, ok := t.scheduled(v); ok {
			t.scan(v)
			used += size + t.makeOld()
		}
	}
	return len(t.buf) == 0
}

// scheduled reports whether the cell of v, which MarkPush scheduled, is still the cell it marked, and
// the cell's size. A runtime's own kind, which Other traces, is always scanned.
func (t *Tracer) scheduled(v value.Value) (uintptr, bool) {
	var tag uint8
	switch v.Kind {
	case value.KindObject, value.KindFunction:
		tag = value.TagObject
	case value.KindBox:
		tag = value.TagValueBox
	case value.KindEnv:
		tag = value.TagEnv
	case value.KindContext:
		tag = value.TagContext
	default:
		if !t.hasRules || v.Kind >= ruleKinds || t.rules[v.Kind] != KindCell {
			return 0, true
		}
	}
	ref := mem.Ref(v.Payload)
	if !t.H.Mem.IsMarked(ref) {
		return 0, false
	}
	h := t.H.Mem.Cell(ref)
	if h.Tag == mem.TagFree || tag != 0 && h.Tag != tag {
		return 0, false
	}
	return uintptr(h.Size), true
}

// Children calls visit with each value v references directly, the edges a mark would follow out of
// v and the cells v owns (its extension blocks, hash index, internal storage, accessor cells), and
// marks nothing. visit must not trace.
func (t *Tracer) Children(v value.Value, visit func(value.Value)) {
	t.enumerate(visit, func() { t.MarkOne(v) })
}

// ObjectChildren is Children of the object cell at ref, walked directly: its entries' values (an
// accessor's getter and setter), its internal cell's, and its prototype, in Children's order.
func (t *Tracer) ObjectChildren(ref uint32, visit func(value.Value)) {
	h := t.H
	// The buffer is this walk's alone while visit runs: a walk inside a visit makes its own.
	buf := t.objBuf[:0]
	t.objBuf = nil
	count := h.ReadU32(ref, value.ObjCountOff)
	cellRef, entriesOff, nextOff := ref, value.ObjEntriesOff, value.ObjNextOff
	perBlock := value.DirectProps
	if count > uint32(value.MinDirectProps) {
		perBlock = h.DirectCap(ref)
	}
	for seen := uint32(0); cellRef != 0 && seen < count; {
		n := min(perBlock, int(count-seen))
		for j := range n {
			eOff := entriesOff + j*value.PropEntrySize
			switch flags := h.ReadU32(cellRef, eOff+value.PropFlagsOff); {
			case flags&value.PropDeleted != 0:
			case flags&value.PropAccessor != 0:
				acc := h.EntryPayload(cellRef, eOff)
				buf = append(buf, h.AccessorGetter(acc), h.AccessorSetter(acc))
			default:
				buf = append(buf, h.EntryRaw(cellRef, eOff))
			}
		}
		seen += uint32(n)
		cellRef = h.ReadU32(cellRef, nextOff)
		entriesOff, perBlock, nextOff = value.ExtEntriesOff, value.ExtProps, value.ExtNextOff
	}
	internal := h.ObjInternal(ref)
	if internal != 0 && h.Mem.Cell(mem.Ref(internal)).Tag == value.TagObject {
		if t.WeakInternal == nil || !t.WeakInternal(ref) {
			buf = append(buf, value.NewObject(internal))
		}
		internal = 0
	}
	for _, v := range buf {
		visit(v)
	}
	if internal != 0 {
		t.CellChildren(internal, visit)
	}
	if proto := h.ReadU32(ref, value.ObjProtoOff); proto != 0 {
		visit(value.NewObject(proto))
	}
	t.objBuf = buf[:0]
}

// EachElement calls f with each value an elements cell holds, as the tracer finds them, without the
// drain: a reader enumerating many small cells (a collector's count over a generation of tuples).
// It reports whether ref is an elements cell.
func (t *Tracer) EachElement(ref uint32, f func(value.Value)) bool {
	if t.H.Mem.Cell(mem.Ref(ref)).Tag != value.TagElements {
		return false
	}
	if t.H.Stride8(ref) {
		return true
	}
	length := t.H.ReadU32(ref, value.ElemLengthOff)
	if c := t.H.ReadU32(ref, value.ElemCapOff); c < length {
		length = c
	}
	// RawSlot's capacity and stride checks are done above, once for every element.
	for j := range length {
		if s := value.FromPair(t.H.Mem.ReadSlot(ElemAddr(ref, j))); s.IsElemDesc() {
			f(t.H.DescValue(s.Ref()))
		} else {
			f(s)
		}
	}
	return true
}

// CellChildren is Children for a cell MarkCell traces (a tuple's elements, a Python-only layout).
func (t *Tracer) CellChildren(ref uint32, visit func(value.Value)) {
	t.enumerate(visit, func() { t.MarkInternalCell(ref) })
}

func (t *Tracer) enumerate(visit func(value.Value), push func()) {
	sink, buf, nested := t.Sink, t.buf, t.noMark
	work := t.enumBuf[:0]
	if nested {
		work = nil // an enumeration inside another's visit keeps its own stack
	}
	t.noMark, t.Sink, t.buf = true, visit, work
	push()
	t.Drain()
	if !nested {
		t.enumBuf = t.buf[:0]
	}
	t.noMark, t.Sink, t.buf = nested, sink, buf
}

func (t *Tracer) hook(tag uint8, ref uint32) {
	if t.Hook != nil {
		t.Hook(tag, ref)
	}
}

// MarkReachable traces v's transitive object graph and marks every reachable cell: a string cell,
// or an object's whole graph (object cell, extension cells, interned name strings, value boxes and
// each box's value), following cycles safely. It is the single enumeration point for an object's
// outgoing refs. The walk uses an explicit work stack (t.buf) instead of Go recursion, so a deep
// structure cannot blow the goroutine stack. Helper tracers that call MarkReachable re-enter the
// drain loop; the inner call drains everything (order is irrelevant for marking).
func (t *Tracer) MarkReachable(v value.Value) {
	t.MarkPush(v)
	if !t.stepping {
		t.Drain()
	}
}

// MarkPush marks the cell v names and schedules what it holds for the drain (docs/83 §3). A string,
// symbol or big int is marked whole at once; an object, function, environment, context, box or bare
// cell waits on the work stack only when this marked it, so the stack holds only marked cells and
// each is traced once. A kind a runtime traces itself waits unmarked, for Other when the drain pops
// it; one that never holds a ref is dropped unless Other wants every value. An enumeration (Sink)
// marks nothing and schedules every value.
func (t *Tracer) MarkPush(v value.Value) {
	if uint64(leafKinds)>>v.Kind&1 == 0 || t.Other != nil || t.Sink != nil {
		t.push(v)
	}
}

func (t *Tracer) push(v value.Value) {
	if t.Sink != nil {
		t.buf = append(t.buf, v)
		return
	}
	if t.hasRules && v.Kind < ruleKinds {
		if r := t.rules[v.Kind]; r != KindDispatch {
			t.TableEdges++
			switch r {
			case KindLeaf:
				return
			case KindMark:
				t.Mark(mem.Ref(v.Payload))
				return
			case KindCell:
				if ref := mem.Ref(v.Payload); t.stepping && t.H.Mem.TryMarkOld(ref) || !t.stepping && t.H.Mem.TryMark(ref) {
					t.buf = append(t.buf, v)
				}
				return
			case KindObject:
				v = value.NewObject(uint32(v.Payload))
			case KindBoxed:
				v = value.Value{Kind: value.KindBox, Payload: v.Payload}
			}
		}
	}
	switch v.Kind {
	case value.KindObject, value.KindFunction, value.KindBox, value.KindEnv, value.KindContext:
		// Enumerations took the Sink arm above, so nothing here runs with noMark set.
		ref := mem.Ref(v.Payload)
		if t.H.Mem.IsTenured(ref) {
			return
		}
		if t.stepping && t.H.Mem.TryMarkOld(ref) || !t.stepping && t.H.Mem.TryMark(ref) {
			t.buf = append(t.buf, v)
		}
	case value.KindString:
		t.MarkStringCell(v.Ref())
	case value.KindSymbol:
		t.MarkSymbolRef(v.Ref())
	case value.KindBigInt:
		t.Mark(v.Ref())
	default:
		t.buf = append(t.buf, v)
	}
}

// scan traces what the cell of v, which MarkPush marked and scheduled, holds; a value of a runtime's
// own kind goes to Other.
func (t *Tracer) scan(v value.Value) {
	switch ref := v.Ref(); v.Kind {
	case value.KindObject, value.KindFunction:
		t.MarkObjectBody(ref)
	case value.KindBox:
		t.MarkPush(t.H.ReadBox(ref))
	case value.KindEnv:
		t.MarkEnvBody(ref)
	case value.KindContext:
		t.MarkContextBody(ref)
	default:
		if t.hasRules && v.Kind < ruleKinds && t.rules[v.Kind] == KindCell {
			t.MarkInternalCell(ref)
		} else if t.Other != nil {
			t.OtherEdges++
			t.Other(v)
		}
	}
}

// KindRule is what the drain does with a value of a kind no shared layout describes, in place of
// handing it to Other: the call Other would make with it.
type KindRule uint8

const (
	KindDispatch KindRule = iota // MarkOne's dispatch: Other, for a kind it does not know
	KindLeaf                     // holds no ref
	KindMark                     // its payload is a cell with no refs: mark it
	KindObject                   // its payload is an object cell: trace it as value.NewObject
	KindBoxed                    // its payload is a box cell: trace it as a value.KindBox
	KindCell                     // its payload is a bare internal cell: MarkCell it
)

// ruleKinds bounds the kinds a rule can be set for.
const ruleKinds = 256

// sharedKinds is the kinds MarkOne traces itself; their tracing is never a runtime's rule.
const sharedKinds = 1<<value.KindString | 1<<value.KindSymbol | 1<<value.KindBigInt | 1<<value.KindBox |
	1<<value.KindEnv | 1<<value.KindContext | 1<<value.KindObject | 1<<value.KindFunction

// SetKindRule sets the rule for values of kind k. It panics for a kind MarkOne traces itself, or one
// past the rule table.
func (t *Tracer) SetKindRule(k uint64, r KindRule) {
	if k >= ruleKinds || k < 64 && sharedKinds>>k&1 != 0 {
		panic("heap: no kind rule for a shared or unknown kind")
	}
	t.rules[k] = r
	t.hasRules = t.rules != [ruleKinds]KindRule{}
}

// KindRules returns the rule table, and SetKindRules puts one back: a test compares tracing with
// and without rules.
func (t *Tracer) KindRules() [ruleKinds]KindRule { return t.rules }
func (t *Tracer) SetKindRules(rules [ruleKinds]KindRule) {
	t.rules = rules
	t.hasRules = rules != [ruleKinds]KindRule{}
}

// leafKinds is the value kinds whose payload is never a ref.
const leafKinds = 1<<value.KindNumber | 1<<value.KindBool | 1<<value.KindUndefined | 1<<value.KindNull |
	1<<value.KindSmi | 1<<value.KindInt | 1<<value.KindFloat

// MarkOne marks the cell v names and traces what it holds at once, where MarkPush would schedule it.
// A TENURED ref is skipped entirely: the sealed prefix is immortal (Sweep never walks it) and its
// outgoing refs were frozen at tenure time — post-tenure mutations are re-traced via the remembered
// set (markRemembered), so nothing young hides behind a tenured cell.
func (t *Tracer) MarkOne(v value.Value) {
	switch {
	case v.IsString():
		t.MarkStringCell(v.Ref())
	case v.IsSymbol():
		t.MarkSymbolRef(v.Ref())
	case v.IsBigInt():
		t.Mark(v.Ref())
	case v.IsBox(), v.IsEnv(), v.IsContext(), v.IsObjectLike():
		if ref := v.Ref(); ref != 0 && !t.H.Mem.IsTenured(mem.Ref(ref)) && t.tryMark(ref) {
			t.scan(v)
		}
	case t.Other != nil:
		t.OtherEdges++
		t.Other(v)
	}
}

// MarkContextBody pushes a closure context's parent and slot values.
func (t *Tracer) MarkContextBody(ref uint32) {
	if p := t.H.ContextParent(ref); p != 0 {
		t.MarkPush(value.NewContext(p))
	}
	for i, n := uint16(0), t.H.ContextLen(ref); i < n; i++ {
		t.MarkPush(t.H.ReadContextSlot(ref, i))
	}
}

// MarkObjectBody pushes an object cell's outgoing refs: entries (names + values/accessors), the
// extension chain, the hash index, the internal-data cell, and the prototype. Factored from the
// MarkOne object arm so markRemembered can re-trace a mutated TENURED object without the
// tenured/marked early-out.
func (t *Tracer) MarkObjectBody(ref uint32) {
	t.markEntries(ref)
	for next := t.H.ReadU32(ref, value.ObjNextOff); next != 0; next = t.H.ReadU32(next, value.ExtNextOff) {
		t.Mark(next)
	}
	// Keep the property-name hash index alive (a leaf w.r.t. tracing: its name refs are the same
	// interned keys forEachEntry already marked, and its locators are interior to cells above).
	if h := t.H.HashRef(ref); h != 0 {
		t.Mark(h)
	}
	// Follow the internal-data cell: a function's FuncCell holds no refs; an array's
	// elements cell holds live element values that must be traced.
	if internal := t.H.ObjInternal(ref); internal != 0 {
		if t.H.Mem.Cell(mem.Ref(internal)).Tag == value.TagObject {
			// A mapping whose storage is another object's entries (Python's __dict__): that object
			// is traced as an object, which also stops at it when it is already marked.
			if t.WeakInternal == nil || !t.WeakInternal(ref) {
				t.MarkPush(value.NewObject(internal))
			}
		} else {
			t.Mark(internal)
			t.MarkInternalCell(internal)
		}
	}
	if proto := t.H.ReadU32(ref, value.ObjProtoOff); proto != 0 {
		t.MarkPush(value.NewObject(proto)) // the [[Prototype]] chain
	}
	t.MarkShape(t.H.Shape(ref))
}

// MarkExtBlockChain walks a property-extension block STANDALONE: every slot with a non-zero
// name that is not tombstoned is traced like a live entry. Sound because an unused slot's name and
// flags words are always zero (blocks are alloc-zeroed; delete/compaction zero a vacated slot).
// The walk continues into YOUNG successor blocks and stops at a tenured one, which sits in the
// remembered set on its own if mutated.
func (t *Tracer) MarkExtBlockChain(ref uint32) {
	h := t.H
	for ref != 0 {
		n := int(h.Mem.Cell(mem.Ref(ref)).Size-mem.CellHeaderSize-value.ExtEntriesOff) / value.PropEntrySize
		for j := 0; j < n; j++ {
			eOff := value.ExtEntriesOff + j*value.PropEntrySize
			nameRef := h.ReadU32(ref, eOff+value.PropNameOff)
			if nameRef == 0 || h.ReadU32(ref, eOff+value.PropFlagsOff)&value.PropDeleted != 0 {
				continue
			}
			t.MarkEntrySlot(ref, eOff, nameRef)
		}
		next := h.ReadU32(ref, value.ExtNextOff)
		if next == 0 || h.Mem.IsTenured(mem.Ref(next)) {
			return
		}
		t.Mark(mem.Ref(next))
		ref = next
	}
}

// MarkEntrySlot pushes one property entry's outgoing refs: the name cell (+ a symbol's description),
// and the value — an accessor cell's getter/setter pair, or the raw data value (inline, or KindBox
// which markOne then traces through). Shared by markObjectBody and the remembered ext-block walk.
func (t *Tracer) MarkEntrySlot(cellRef uint32, eOff int, nameRef uint32) {
	t.markEntry(cellRef, eOff, nameRef, t.H.ReadU32(cellRef, eOff+value.PropFlagsOff))
}

// markEntries is ForEachEntry(ref, MarkEntrySlot) with the walk inline: the mark's hottest loop, which
// a callback per entry and a second read of each entry's flags slowed.
func (t *Tracer) markEntries(objRef uint32) {
	h := t.H
	count := h.ReadU32(objRef, value.ObjCountOff)
	cellRef, entriesOff, nextOff := objRef, value.ObjEntriesOff, value.ObjNextOff
	perBlock := value.DirectProps
	if count > uint32(value.MinDirectProps) {
		perBlock = h.DirectCap(objRef)
	}
	for seen := uint32(0); cellRef != 0 && seen < count; {
		n := min(perBlock, int(count-seen))
		for j := range n {
			eOff := entriesOff + j*value.PropEntrySize
			if flags := h.ReadU32(cellRef, eOff+value.PropFlagsOff); flags&value.PropDeleted == 0 {
				t.markEntry(cellRef, eOff, h.ReadU32(cellRef, eOff+value.PropNameOff), flags)
			}
		}
		seen += uint32(n)
		cellRef = h.ReadU32(cellRef, nextOff)
		entriesOff, perBlock, nextOff = value.ExtEntriesOff, value.ExtProps, value.ExtNextOff
	}
}

// markEntry is MarkEntrySlot with the entry's flags read. A tenured key needs no mark: the sealed
// prefix is immortal, a symbol's description with it.
func (t *Tracer) markEntry(cellRef uint32, eOff int, nameRef, flags uint32) {
	if !t.H.Mem.IsTenured(mem.Ref(nameRef)) {
		t.Mark(nameRef) // a string or symbol key cell
		if t.H.IsSymbolKey(nameRef) {
			if d := t.H.ReadU32(nameRef, value.SymDescOff); d != 0 {
				t.Mark(d)
			}
		}
	}
	if flags&value.PropAccessor != 0 {
		acc := t.H.EntryPayload(cellRef, eOff)
		t.Mark(acc) // the accessor cell
		t.MarkPush(t.H.AccessorGetter(acc))
		t.MarkPush(t.H.AccessorSetter(acc))
	} else {
		t.MarkPush(t.H.EntryRaw(cellRef, eOff)) // inline value, or KindBox (markOne marks the box + traces contents)
	}
}

// markUpvalBoxes pushes the value boxes of upvalue array up.
func (t *Tracer) markUpvalBoxes(up uint32) {
	n := (t.H.Mem.Cell(mem.Ref(up)).Size - uint32(mem.CellHeaderSize)) / 4
	for i := uint32(0); i < n; i++ {
		t.MarkPush(value.NewBox(t.H.ReadU32(up, int(i)*4)))
	}
}

// MarkInternalCell pushes an internal-data cell's outgoing refs, dispatching on its tag; a tag with
// no ref payload (string data, function cell handled below, …) is a leaf. Factored from the markOne
// object arm; markRemembered also feeds it mutated tenured internal cells (elements, dict, tables)
// directly.
func (t *Tracer) MarkInternalCell(internal uint32) {
	switch t.H.Mem.Cell(mem.Ref(internal)).Tag {
	case value.TagShape: // a tenured shape that gained a transition
		if !t.noMark {
			t.pushShapeRefs(internal)
			t.drainShapes()
		}
	case value.TagShapeTrans:
		if !t.noMark {
			t.pushTransChildren(internal)
			t.drainShapes()
		}
	case value.TagElements:
		// GC CONTRACT for value.ElemFmtDouble: a packed cell's slots are raw f64 payloads with no kind
		// word, so it holds NO refs and must NOT be scanned (f64 bits would be marked as heap
		// addresses). The converse is equally load-bearing: a 16-byte cell MUST be scanned. The
		// test is by STRIDE, not domain: an ElemFmtInt32 cell holds no refs either.
		if t.H.Stride8(internal) {
			return
		}
		// Clamp to cap. length can legitimately exceed cap (a length extension does not grow dense
		// storage), and RawSlot's arena bounds check would let an unclamped walk read whatever
		// follows the cell and mark it as a ref.
		length := t.H.ReadU32(internal, value.ElemLengthOff)
		if c := t.H.ReadU32(internal, value.ElemCapOff); c < length {
			length = c
		}
		for j := range length {
			if s := t.H.RawSlot(internal, j); s.IsElemDesc() { // a promoted slot: mark the desc cell + its value
				t.Mark(s.Ref())
				t.MarkPush(t.H.DescValue(s.Ref()))
			} else {
				t.MarkPush(s)
			}
		}
	case value.TagArrayDict: // a sparse array's dictionary elements: mark each live bucket's value
		capn := t.H.ReadU32(internal, value.ADCapOff)
		for j := uint32(0); j < capn; j++ {
			if t.H.AdState(internal, j) == value.ADStateLive {
				t.MarkPush(t.H.AdValue(internal, j))
			}
		}
	case value.TagProxy:
		t.MarkPush(value.NewObject(t.H.ReadU32(internal, value.ProxyTargetOff)))
		if h := t.H.ReadU32(internal, value.ProxyHandlerOff); h != 0 {
			t.MarkPush(value.NewObject(h))
		}
	case value.TagFinRegistry:
		// The callback and every record's held value. A record's target and unregister token are WEAK
		// and are not followed; FRNextOff (the VM's weak list) is not either. finRegWeakPass settles
		// them once marking is done.
		t.MarkPush(t.H.ReadCellValue(internal, value.FRCallbackOff))
		for i, n := uint32(0), t.H.ReadU32(internal, value.FRCountOff); i < n; i++ {
			t.MarkPush(t.H.ReadCellValue(internal, FinRegRec(i)+value.FRHeldOff))
		}
	case value.TagDisposeStack:
		if res := t.H.ReadU32(internal, value.DSResourcesOff); res != 0 {
			t.MarkPush(value.NewObject(res)) // the resource-entry array roots each entry's target/this/arg
		}
	case value.TagPrimitive:
		t.MarkPush(t.H.ReadBox(internal)) // the wrapped value (may be a string ref)
	case value.TagBound:
		t.MarkPush(value.NewFunction(t.H.ReadU32(internal, value.BoundTargetOff))) // bound target
		thisBox := t.H.ReadU32(internal, value.BoundThisOff)
		t.Mark(thisBox)
		t.MarkPush(t.H.ReadBox(thisBox))                      // bound this
		t.MarkCell(t.H.ReadU32(internal, value.BoundArgsOff)) // bound args: a bare elements cell
	case value.TagWrappedFunc:
		t.MarkWrappedFunc(internal) // target function + both realms' globals
	case value.TagContext: // a tenured context the barrier caught (markRemembered)
		t.MarkContextBody(internal)
	case value.TagUpvals:
		// Rooted bare while a closure is being born: lowered code parks at the function's allocation
		// with the array filled and its by-value boxes held nowhere else.
		t.markUpvalBoxes(internal)
	case value.TagFuncCell:
		if t.FuncCell != nil && !t.noMark {
			t.FuncCell(internal)
		}
		// A closure's captured environment: the home object and each upvalue box, a cell the closures
		// and the defining frame share.
		if home := t.H.ReadU32(internal, value.FuncHomeOff); home != 0 {
			t.MarkPush(value.NewObject(home))
		}
		if up := t.H.ReadU32(internal, value.FuncUpvalsOff); up != 0 {
			if t.H.Mem.Cell(mem.Ref(up)).Tag == value.TagContext {
				t.MarkPush(value.NewContext(up))
			} else {
				t.Mark(up)
				t.markUpvalBoxes(up)
			}
		}
		// The defining environment: a JS LexEnv (direct eval), or a Python function's globals dict,
		// an object cell (docs/56 §7.56).
		if env := t.H.ReadU32(internal, value.FuncEnvOff); env != 0 && t.H.Mem.Cell(mem.Ref(env)).Tag != value.TagEnv {
			t.MarkPush(value.NewObject(env))
		} else {
			t.MarkEnv(env)
		}
		if pe := t.H.ReadU32(internal, value.FuncPrivEnvOff); pe != 0 {
			t.MarkEnv(pe)
		}
		if b := t.H.ReadU32(internal, value.FuncBuiltinsOff); b != 0 {
			if t.H.Mem.Cell(mem.Ref(b)).Tag == value.TagShape {
				t.MarkShape(b)
			} else {
				t.MarkPush(value.NewObject(b))
			}
		}
	case value.TagArrayBuffer:
		// A leaf for tracing: a non-shared buffer's bytes are inline, and a SHARED one's live
		// off-arena behind a u32 HANDLE, which is not a Ref. This arm exists for the CENSUS: recording
		// the handle here is how collect() learns the store is still reachable from this VM.
		//
		// Sound ONLY because all three tracer paths pair mem.Mark with this dispatch: markObjectBody
		// above, markRemembered's default arm (gc.go), and markCellRef's default arm (gc_lowered.go).
		// A path that marked an internal cell WITHOUT dispatching here would drop a live
		// SharedArrayBuffer from the census, release its store, and hand another agent freed bytes.
		// TestSABCensusInvariant asserts it.
		t.hook(value.TagArrayBuffer, internal)
	case value.TagTypedArray:
		// The backing ArrayBuffer object (its bytes are a leaf cell — see the TagArrayBuffer arm).
		t.MarkPush(value.NewObject(t.H.ReadU32(internal, value.TABufferOff)))
	case value.TagDataView:
		t.MarkPush(value.NewObject(t.H.ReadU32(internal, value.DVBufferOff)))
	case value.TagTemporalZonedDateTime:
		t.Mark(t.H.ReadU32(internal, value.ZDTTzOff)) // the time-zone id string cell (a leaf)
	case value.TagArguments:
		// A mapped arguments object's [[ParameterMap]]: each shared parameter box (+ its value).
		// (The same box is also reached via the aliased index property's entry, but mark is idempotent.)
		mapCount := t.H.ReadU32(internal, value.ArgsMapCountOff)
		for j := uint32(0); j < mapCount; j++ {
			if box := t.H.ReadU32(internal, value.ArgsSlotsOff+int(j)*4); box != 0 {
				t.Mark(mem.Ref(box))
				t.MarkPush(t.H.ReadBox(box))
			}
		}
	case value.TagRegExp:
		t.Mark(t.H.ReadU32(internal, value.ReSourceOff)) // the source string cell (flags are inline)
	case value.TagGenerator:
		t.hook(value.TagGenerator, internal)
	case value.TagPromise:
		// The settled result and every pending reaction (each of which roots its own graph).
		t.MarkPush(t.H.ReadCellValue(internal, value.PromResultOff))
		for r := t.H.ReadU32(internal, value.PromReactHeadOff); r != 0; r = t.H.ReadU32(r, value.ReactNextOff) {
			t.MarkReaction(r)
		}
	case value.TagProbeTable:
		for i := range t.H.ReadU32(internal, value.PTMaskOff) + 1 {
			if k := t.H.ProbeKey(internal, i); !k.IsMissing() {
				t.MarkPush(k)
			}
		}
	case value.TagWeakMapTable, value.TagWeakSetTable:
		if t.Sink == nil {
			t.Weak = append(t.Weak, internal)
			return
		}
		fallthrough
	case value.TagMapTable, value.TagSetTable:
		// Every live (non-tombstone) entry's key, and its value when the stride has one.
		dataBase := HtDataBase(t.H.ReadU32(internal, value.HTBucketCntOff))
		stride := t.H.ReadU32(internal, value.HTStrideOff)
		used := t.H.ReadU32(internal, value.HTUsedOff)
		for i := uint32(0); i < used; i++ {
			k := t.H.HtKey(internal, dataBase, stride, i)
			if k.IsMissing() {
				continue
			}
			t.MarkPush(k)
			if stride >= value.HTMapStride {
				t.MarkPush(t.H.HtValue(internal, dataBase, stride, i))
			}
		}
	}
}

// held reports whether the mark reached k, a weak table's key: an object or a symbol.
func (t *Tracer) held(k value.Value) bool {
	ref := mem.Ref(k.Ref())
	return t.H.Mem.IsTenured(ref) || t.Marked(ref)
}

// MarkEphemerons runs after the roots are drained: it marks the value of every WeakMap entry whose
// key was reached, and the shape tree of every root whose prototype was (markShapeRoots), and drains,
// until a round finds no key it had not found before. A value reached
// this way can reach another table, or another table's key, so the list grows while it runs.
func (t *Tracer) MarkEphemerons() {
	for found := -1; ; {
		n := t.markShapeRoots()
		for _, tb := range t.Weak {
			if t.H.Mem.Cell(mem.Ref(tb)).Tag != value.TagWeakMapTable {
				continue
			}
			g := t.H.HtGeometry(tb)
			for i := range t.H.ReadU32(tb, value.HTUsedOff) {
				if k := t.H.HtKey(tb, g.DataBase, g.Stride, i); !k.IsMissing() && t.held(k) {
					n++
					t.MarkPush(t.H.HtValue(tb, g.DataBase, g.Stride, i))
				}
			}
		}
		t.Drain()
		if n == found {
			return
		}
		found = n
	}
}

// ClearDeadWeak runs after MarkEphemerons, before the sweep frees the dead keys: it tombstones every
// entry of the reached weak tables whose key the mark did not reach, as delete would, and empties
// the list, then clears the dead shapes' refs (ClearDeadShapes). It allocates nothing.
func (t *Tracer) ClearDeadWeak() {
	for _, tb := range t.Weak {
		g := t.H.HtGeometry(tb)
		for i := range t.H.ReadU32(tb, value.HTUsedOff) {
			k := t.H.HtKey(tb, g.DataBase, g.Stride, i)
			if k.IsMissing() || t.held(k) {
				continue
			}
			t.H.HtSetKey(tb, g.DataBase, g.Stride, i, value.Missing(0))
			if g.Stride >= value.HTMapStride {
				t.H.HtSetValue(tb, g.DataBase, g.Stride, i, value.Undefined)
			}
			t.H.WriteU32(tb, value.HTSizeOff, t.H.ReadU32(tb, value.HTSizeOff)-1)
		}
	}
	t.Weak = t.Weak[:0]
	t.ClearDeadShapes()
}

// MarkReaction marks a microtask/reaction node and its referenced cells (source/derived promises, an
// awaiting async frame, the .then handlers). The job queue head (vm.jobHead) is also a GC root —
// pending jobs reachable only from the queue — and so are the in-flight liveReacts (gc.go).
//
// The source/derived promises must be marked DEEPLY (object + internal cell + ITS reaction list),
// not with a bare cell Mark: mem.Mark alone sets the bit without dispatching the tracer, so a
// promise reachable ONLY through a reaction would keep its cell but lose everything hanging off it
// (a fire-and-forget p.then(async () => {...}).then(done) chain loses its tail).
func (t *Tracer) MarkReaction(react uint32) {
	t.Mark(react)
	if s := t.H.ReadU32(react, value.ReactSourceOff); s != 0 {
		t.MarkPromiseCell(s)
	}
	t.MarkReachable(t.H.ReadCellValue(react, value.ReactCtxOff))
	d := t.H.ReadU32(react, value.ReactDerivedOff)
	if c := t.H.ReadU32(react, value.ReactCapOff); c != 0 { // result [[Capability]] holder {resolve, reject}
		t.MarkReachable(value.NewObject(c))
	}
	switch t.H.ReadU32(react, value.ReactKindOff) {
	case value.ReactAsync:
		if d != 0 {
			t.MarkPromiseCell(d) // the async function's result promise
		}
		if g := t.H.ReadU32(react, value.ReactGenOff); g != 0 {
			t.Mark(g)
			t.hook(value.TagGenerator, g)
		}
		t.MarkReachable(t.H.ReadCellValue(react, value.ReactFulfillOff)) // the await's throwaway promise, if any
	case value.ReactAsyncGen, value.ReactAsyncGenReturn:
		t.MarkObjRef(d) // derived is the async generator OBJECT here, not a promise cell
	case value.ReactBound, value.ReactBoundOne, value.ReactAggElement:
		if d != 0 {
			t.MarkPromiseCell(d)
		}
		t.MarkObjRef(t.H.ReadU32(react, value.ReactGenOff))
		t.MarkReachable(t.H.ReadCellValue(react, value.ReactFulfillOff))
		t.MarkReachable(t.H.ReadCellValue(react, value.ReactRejectOff))
	default: // ReactNormal
		if d != 0 {
			t.MarkPromiseCell(d) // the .then-derived promise this reaction settles
		}
		t.MarkReachable(t.H.ReadCellValue(react, value.ReactFulfillOff))
		t.MarkReachable(t.H.ReadCellValue(react, value.ReactRejectOff))
	}
}

// MarkPromiseCell marks a TagPromise internal cell deeply, THROUGH its owner object — the one route
// that reaches both the object (PromObjOff would otherwise dangle) and, via the TagPromise arm of
// MarkInternalCell, the settled result and every pending reaction chained on it.
func (t *Tracer) MarkPromiseCell(promCell uint32) {
	t.MarkReachable(t.H.PromiseObj(promCell))
}

// MarkEnv marks an Environment Record cell and traces its outgoing refs: the parent chain, the
// backing object (Object/Global kinds), the lazy eval-introduced-name dict, and every static slot
// box (+ each box's value). The marked guard breaks any parent cycle (chains are acyclic in practice).
func (t *Tracer) MarkEnv(ref uint32) {
	if ref != 0 {
		t.MarkReachable(value.NewEnv(ref)) // enter the drain loop; markEnvOne does the tracing
	}
}

// MarkEnvBody pushes an env cell's outgoing refs — factored from markEnvOne so markRemembered can
// re-trace a mutated TENURED env without the guards.
func (t *Tracer) MarkEnvBody(ref uint32) {
	if parent := t.H.ReadU32(ref, value.EnvParentOff); parent != 0 {
		t.MarkPush(value.NewEnv(parent))
	}
	if obj := t.H.ReadU32(ref, value.EnvObjOff); obj != 0 {
		t.MarkPush(value.NewObject(obj))
	}
	if dict := t.H.ReadU32(ref, value.EnvDictOff); dict != 0 {
		t.MarkPush(value.NewObject(dict)) // eval-introduced-name map (an object cell); empty until used
	}
	n := t.H.ReadU32(ref, value.EnvNSlotsOff)
	for i := uint32(0); i < n; i++ {
		if box := t.H.ReadU32(ref, value.EnvSlotsOff+int(i)*4); box != 0 {
			t.Mark(mem.Ref(box))
			t.MarkPush(t.H.ReadBox(box))
		}
	}
}

// MarkEnvOne is markEnv's tracing body, driven by the markReachable drain loop: it marks the env
// cell and PUSHES its outgoing refs (parent chain, backing object, dict, slot box values). A
// tenured env is skipped (sealed graph; mutations re-trace via the remembered set).
func (t *Tracer) MarkEnvOne(ref uint32) {
	if ref == 0 || t.H.Mem.IsTenured(mem.Ref(ref)) || t.Marked(mem.Ref(ref)) {
		return
	}
	t.Mark(mem.Ref(ref))
	t.MarkEnvBody(ref)
}

// MarkWrappedFunc traces a WrappedFunction cell's refs (called from the GC marker).
func (t *Tracer) MarkWrappedFunc(cell uint32) {
	t.MarkReachable(value.NewFunction(t.H.ReadU32(cell, value.WFTargetOff)))
	if g := t.H.ReadU32(cell, value.WFHomeOff); g != 0 {
		t.MarkReachable(value.NewObject(g))
	}
	if g := t.H.ReadU32(cell, value.WFTargetRealmOff); g != 0 {
		t.MarkReachable(value.NewObject(g))
	}
}

// MarkStringCell marks a string value's cell for GC. A flat string is a leaf; a cons node has two
// outgoing child refs (which may themselves be cons), so its subtree is marked iteratively — a deep rope
// must not overflow the Go stack during a collection.
func (t *Tracer) MarkStringCell(ref uint32) {
	stack := []uint32{ref}
	for len(stack) > 0 {
		n := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if n == 0 || t.H.Mem.IsTenured(mem.Ref(n)) || t.Marked(mem.Ref(n)) {
			continue // tenured strings are immortal leaves/ropes (string cells are immutable)
		}
		t.Mark(n)
		if t.H.IsCons(n) {
			stack = append(stack, t.H.ReadU32(n, value.ConsLeftOff), t.H.ReadU32(n, value.ConsRightOff))
		}
	}
}

// MarkSymbolRef marks a well-known symbol cell + its description string.
func (t *Tracer) MarkSymbolRef(ref uint32) {
	if ref == 0 {
		return
	}
	t.Mark(mem.Ref(ref))
	if d := t.H.ReadU32(ref, value.SymDescOff); d != 0 {
		t.Mark(mem.Ref(d))
	}
}

// MarkObjRef marks an object/function cell ref (and its transitive graph) when non-zero.
func (t *Tracer) MarkObjRef(ref uint32) {
	if ref != 0 {
		t.MarkReachable(value.NewObject(ref))
	}
}
