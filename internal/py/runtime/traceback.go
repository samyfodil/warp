package runtime

import (
	"fmt"
	"sort"
	"strings"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/py/stdlib"
	"github.com/samyfodil/warp/internal/value"
)

// Tracebacks, frames and sys.exc_info (docs/56 §7.38). A traceback is built as an exception unwinds:
// each frame it leaves appends one entry to the in-flight PyError, and catching it turns the entries
// into traceback objects chained in front of the exception's own.

type tbEntry struct {
	fi, line int
	globals  mem.Ref
	builtins mem.Ref
	pc       int     // the instruction it unwound at, -1 when not known
	regs     mem.Ref // its register window, which marks it executing while it is on the stack
	// fobj is the activation's frame object when it has one, which the traceback names: nothing
	// runs between the unwinding and the catch that turns the entries into objects.
	fobj Value
	// code, when set, is the code object of a C function's frame (tracebackAdd), fi then unused.
	code Value
	// snap is 1 + the index among the thread's pending snapshots of what the frame held when the
	// error popped it (keepUnwound), 0 for none, and snapID the id that snapshot was given.
	snap   int
	snapID uint64
}

// lineAt is the source line of function fi's instruction pc: the last Lines row at or before it
// with a line, else the function's first line.
func (r *Runtime) lineAt(fi, pc int) int {
	pf := r.pyFunc(fi)
	k := sort.Search(len(pf.Lines), func(k int) bool { return int(pf.Lines[k].IP) > pc }) - 1
	for k >= 0 && (pf.Lines[k].Pos == 0 || pf.Lines[k].Pos == bytecode.NoLine) {
		k--
	}
	if k < 0 {
		return int(pf.FirstLine)
	}
	return int(pf.Lines[k].Pos)
}

// ownLine is instruction pc's line, 0 for one that takes the line run before it (a body's implicit
// return), -1 for one with none at all.
func (r *Runtime) ownLine(fi, pc int) int {
	pf := r.pyFunc(fi)
	k := sort.Search(len(pf.Lines), func(k int) bool { return int(pf.Lines[k].IP) > pc }) - 1
	switch {
	case k < 0:
		return int(pf.FirstLine)
	case pf.Lines[k].Pos == bytecode.NoLine:
		return -1
	}
	return int(pf.Lines[k].Pos)
}

// frameLine is the line stack entry j is at, -1 for none: an instruction without one is at the
// line it came from when tracing followed it there.
func (r *Runtime) frameLine(j int) int {
	f := &r.frames[j]
	if f.traceEntered {
		switch own := r.ownLine(f.fi, f.pc); {
		case own < 0:
			return -1
		case own == 0 && f.lastLine != 0:
			return f.lastLine
		}
	}
	return r.lineAt(f.fi, f.pc)
}

// lineValue is a frame's f_lineno for line n: None for none.
func lineValue(n int) Value {
	if n < 0 {
		return None
	}
	return Int(int64(n))
}

// traceHere records that err unwinds the top frame, function fi, at instruction pc. The first frame
// also fixes the exception's context: the one being handled where it was raised. A bare re-raise
// does not record the frame that re-raises, and a frame is recorded once however many tiers it
// passes through.
func (r *Runtime) traceHere(err error, fi, pc int) {
	pe, ok := err.(*PyError)
	if !ok {
		return
	}
	depth := len(r.frames)
	if pe.reraise {
		pe.reraise, pe.depth = false, depth
		return
	}
	if pe.depth == depth {
		return
	}
	r.fixContext(pe)
	pe.depth = depth
	var regs mem.Ref
	var fobj Value
	if n := len(r.frames); n > 0 && r.frames[n-1].fi == fi {
		regs, fobj = r.frames[n-1].frame, r.frames[n-1].fobj
	}
	if pe.TB == nil {
		pe.TB = pe.tb1[:0]
	}
	pe.TB = append(pe.TB, tbEntry{fi, r.lineAt(fi, pc), r.curGlobals(), r.curBuiltins(), pc, regs, fobj, Value{}, 0, 0})
}

// pendLocals is a snapshot of what a frame an error unwound held when it was popped (keepUnwound):
// pendVals[off:off+n], its globals, builtins and frame object, then its registers up to its last
// named one, temporaries left empty.
type pendLocals struct {
	id     uint64
	off, n int
	dead   bool
}

// pendRegs is where a snapshot's registers start.
const pendRegs = 3

// keepUnwound keeps what the top frame holds as err unwinds it, as CPython's frame object, which the
// traceback owns, takes over the frame's locals when it is popped: its named registers, the closure
// and the inlined comprehensions' targets (temporaries die with it, as the value stack's do), and its
// globals, builtins and frame object, which the entry names uncounted. They are kept until the catch
// makes them the traceback frame's f_locals (materialize) or the instruction that dropped err ends
// (dropPending), counted.
func (r *Runtime) keepUnwound(err error) {
	pe, ok := err.(*PyError)
	if !ok || len(pe.TB) == 0 || len(r.frames) == 0 {
		return
	}
	f := &r.frames[len(r.frames)-1]
	e := &pe.TB[len(pe.TB)-1]
	if e.regs != f.frame || e.fi != f.fi || e.snap != 0 || e.code.Kind != 0 {
		return
	}
	off := len(r.pendVals)
	var b Value
	if f.builtins != 0 {
		b = Value{Kind: model.KDict, Payload: uint64(f.builtins)}
	}
	for _, v := range []Value{globalsValue(f.globals), b, f.fobj} {
		r.incRef(v)
		r.pendVals = append(r.pendVals, v)
	}
	pf := r.pyFunc(f.fi)
	if f.fobj.Kind == 0 && f.locals.Kind == 0 && f.fi != 0 && pf.Module == "" && !r.isUnitBody(f.fi) {
		keep := func(reg int) {
			at := off + pendRegs + reg
			for len(r.pendVals) <= at {
				r.pendVals = append(r.pendVals, Value{})
			}
			if r.pendVals[at].Kind == 0 {
				v := r.get(f.frame, reg)
				r.incRef(v)
				r.pendVals[at] = v
			}
		}
		for reg, name := range pf.Locals {
			if name != "" {
				keep(reg)
			}
		}
		if pf.Frees > 0 {
			keep(int(pf.ClosureReg))
		}
		for _, c := range pf.CompLocals {
			keep(int(c.Reg))
		}
	}
	r.pendNext++
	r.pend = append(r.pend, pendLocals{id: r.pendNext, off: off, n: len(r.pendVals) - off})
	e.snap, e.snapID = len(r.pend), r.pendNext
}

// pendOf is entry e's snapshot, nil when it has none or it was let go of.
func (r *Runtime) pendOf(e tbEntry) []Value {
	if e.snap == 0 || e.snap > len(r.pend) {
		return nil
	}
	p := r.pend[e.snap-1]
	if p.dead || p.id != e.snapID {
		return nil
	}
	return r.pendVals[p.off : p.off+p.n]
}

// dropPend lets go of snapshot i (1 + its index).
func (r *Runtime) dropPend(i int) {
	p := &r.pend[i-1]
	if p.dead {
		return
	}
	p.dead = true
	vs := r.pendVals[p.off : p.off+p.n]
	for j, v := range vs {
		r.decRef(v)
		vs[j] = Value{}
	}
	r.trimPend()
}

// trimPend drops the dead snapshots from the top of the stack.
func (r *Runtime) trimPend() {
	for len(r.pend) > 0 && r.pend[len(r.pend)-1].dead {
		r.pend = r.pend[:len(r.pend)-1]
	}
	end := 0
	if n := len(r.pend); n > 0 {
		end = r.pend[n-1].off + r.pend[n-1].n
	}
	r.pendVals = r.pendVals[:end]
}

// dropPending lets go of the snapshots past mark: those of the errors the instruction that ends
// dropped (hasattr, next's default, a StopIteration ending a loop), as PyErr_Clear frees their
// tracebacks. An error still unwinding ends its instruction by returning, and one caught was made
// objects there.
func (r *Runtime) dropPending(mark int) {
	for len(r.pend) > mark {
		r.dropPend(len(r.pend))
	}
}

// fixContext sets, before pe's first frame is recorded, its context: the exception being handled
// where it was raised.
func (r *Runtime) fixContext(pe *PyError) {
	if len(pe.TB) == 0 && pe.Context.Kind == 0 {
		pe.Context = None
		if h := r.handledException(); h.Kind == model.KExc && h != pe.Exc {
			pe.Context = h
		}
	}
}

// tracebackAdd is _PyTraceback_Add: err unwinds a frame of C function name of file at line, whose
// code object is PyCode_NewEmpty's, running in fresh globals.
func (r *Runtime) tracebackAdd(err error, name, file string, line int) error {
	pe, ok := err.(*PyError)
	if !ok {
		return err
	}
	g, cerr := r.newDict()
	if cerr != nil {
		return cerr
	}
	code, cerr := r.emptyCode(name, file, line)
	if cerr != nil {
		return cerr
	}
	r.hold(g, code)
	r.fixContext(pe)
	pe.TB = append(pe.TB, tbEntry{fi: -1, line: line, globals: mem.Ref(g.Payload), pc: 0, code: code})
	return err
}

// pkCodeEmpty marks a code object PyCode_NewEmpty made, with its line.
const pkCodeEmpty = "\x00PyCodeEmpty"

// emptyCode is PyCode_NewEmpty: a code object called name of file at line, whose three code units
// raise AssertionError, all at that line.
func (r *Runtime) emptyCode(name, file string, line int) (Value, error) {
	n, err := r.newStr(name)
	if err != nil {
		return Value{}, err
	}
	f, err := r.newStr(file)
	if err != nil {
		return Value{}, err
	}
	empty, err := r.newTuple(nil)
	if err != nil {
		return Value{}, err
	}
	c, err := r.newWith(tbCode, moduleConst{"co_name", n}, moduleConst{"co_qualname", n}, moduleConst{"co_filename", f},
		moduleConst{"co_firstlineno", Int(int64(line))}, moduleConst{"co_argcount", Int(0)}, moduleConst{"co_posonlyargcount", Int(0)},
		moduleConst{"co_kwonlyargcount", Int(0)}, moduleConst{"co_varnames", empty}, moduleConst{"co_nlocals", Int(0)},
		moduleConst{"co_flags", Int(0)}, moduleConst{"co_freevars", empty}, moduleConst{"co_cellvars", empty})
	if err != nil {
		return Value{}, err
	}
	return c, r.privateSet(c, pkCodeEmpty, Int(int64(line)))
}

// emptyCodeLine is the line of a code object emptyCode made, ok false for any other value.
func (r *Runtime) emptyCodeLine(c Value) (int, bool) {
	if c.Kind != model.KObj {
		return 0, false
	}
	cell, off, ok := r.privateEntry(mem.Ref(c.Payload), pkCodeEmpty)
	if !ok {
		return 0, false
	}
	return int(int64(r.heap.EntryRaw(cell, off).Payload)), true
}

// reraise is the error that raises exc again as it was (a bare raise, an exception __exit__ did
// not suppress): the frame doing it is not recorded a second time.
// leaveAtRaise is RERAISE's oparg: a with statement's exit re-raising exc leaves frame top at the
// instruction that raised it, where exc's traceback has the frame, so its f_lineno is that line, as a
// finally's re-raise leaves it where it re-raises.
func (r *Runtime) leaveAtRaise(top int, exc Value) {
	tb := r.excField(mem.Ref(exc.Payload), excTracebackF)
	if !isInstance(tb) {
		return
	}
	if f, err := r.getAttr(tb, "tb_frame"); err != nil || f != r.frames[top].fobj {
		return
	}
	if l, err := r.getAttr(tb, "tb_lasti"); err == nil && l.Kind == model.KInt && int64(l.Payload) >= 0 {
		r.frames[top].pc = int(l.Payload) / 2
	}
}

func (r *Runtime) reraise(exc Value) error {
	e := r.excError(exc)
	// A re-raise leaves the exception's context as it is.
	e.(*PyError).reraise, e.(*PyError).Context = true, None
	return e
}

// fromCause is _PyErr_FormatFromCause: err, raised because of cause, which becomes its __cause__
// and its __context__.
func (r *Runtime) fromCause(err error, cause *PyError) error {
	exc, ok := r.caught(err.(*PyError))
	if !ok {
		return err
	}
	c, ok := r.caught(cause)
	if !ok {
		return err
	}
	ref := mem.Ref(exc.Payload)
	r.setExcField(ref, excCauseF, c)
	r.setExcField(ref, excSuppressF, Bool(true))
	e := r.excError(exc).(*PyError)
	e.Context = c
	return e
}

// materialize moves err's pending entries onto exc's traceback and sets its implicit context, as
// _PyErr_SetObject does: the context chain is cut where it reaches exc, so raising it makes no
// cycle (Floyd's walk stops at one already there).
func (r *Runtime) materialize(pe *PyError, exc Value) error {
	r.implicitContext(pe, exc)
	return r.materializeTB(pe, mem.Ref(exc.Payload))
}

// implicitContext sets exc's __context__ to the exception being handled when err was raised.
func (r *Runtime) implicitContext(pe *PyError, exc Value) {
	ref := mem.Ref(exc.Payload)
	if ctx := pe.Context; ctx.Kind == model.KExc && ctx != exc {
		o, slow, toggle := ctx, ctx, false
		for {
			c := r.excField(mem.Ref(o.Payload), excContextF)
			if c.Kind != model.KExc {
				break
			}
			if c == exc {
				r.setExcField(mem.Ref(o.Payload), excContextF, None)
				break
			}
			if o = c; o == slow {
				break
			}
			if toggle {
				slow = r.excField(mem.Ref(slow.Payload), excContextF)
			}
			toggle = !toggle
		}
		r.setExcField(ref, excContextF, ctx)
	}
}

// materializeTB puts err's pending entries, as traceback objects, in front of exception ref's
// traceback.
func (r *Runtime) materializeTB(pe *PyError, ref mem.Ref) error {
	next := r.excField(ref, excTracebackF)
	for _, e := range pe.TB {
		r.hold(globalsValue(e.globals))
		if e.fobj.Kind != 0 {
			r.hold(e.fobj)
		}
	}
	// The frames first, outermost first: each one's f_back is the next out, the outermost's its
	// caller, found when asked; the frame of a traceback this one continues gets the innermost.
	// A C function's frame is no frame's f_back and has none itself.
	frames := make([]Value, len(pe.TB))
	for i := len(pe.TB) - 1; i >= 0; i-- {
		var back Value
		for j := i + 1; j < len(pe.TB); j++ {
			if pe.TB[j].code.Kind == 0 {
				back = frames[j]
				break
			}
		}
		if c := pe.TB[i].code; c.Kind != 0 {
			f, err := r.cFrame(pe.TB[i])
			if err != nil {
				return err
			}
			frames[i] = r.held(f)
			continue
		}
		if fo := pe.TB[i].fobj; fo.Kind != 0 {
			frames[i] = fo
			continue
		}
		f, err := r.tbFrame(pe.TB[i], back)
		if err != nil {
			return err
		}
		frames[i] = r.held(f)
		// The frame the exception is caught in runs on: this is its frame object from now on, which
		// keeps its locals once it stops, as the traceback's frame in CPython is the frame's own.
		if j := r.activationOf(pe.TB[i].regs, pe.TB[i].fi); i == len(pe.TB)-1 && j >= 0 && pe.TB[i].regs != 0 && r.frames[j].fobj.Kind == 0 {
			r.setRecordValue(&r.frames[j].fobj, f)
		}
		if back.Kind == 0 {
			if err := r.markCaller(f, pe.TB[i].regs); err != nil {
				return err
			}
		}
	}
	if len(frames) > 0 && next.Kind != model.KNone && isInstance(next) {
		if f, err := r.getAttr(next, "tb_frame"); err == nil && isInstance(f) {
			if _, linked := r.tbField(f, frBack); !linked {
				r.setTbField(f, frBack, frames[0])
			}
		}
	}
	for i, e := range pe.TB {
		tb, rec, err := r.newTbObject(tbTraceback)
		if err != nil {
			return err
		}
		r.setElem(rec, tbFrameF, frames[i])
		r.setElem(rec, tbLinenoF, Int(int64(e.line)))
		r.setElem(rec, tbLastiF, lasti(e.pc))
		r.setElem(rec, tbNextF, next)
		next = tb
	}
	r.setExcField(ref, excTracebackF, next)
	for _, e := range pe.TB {
		if r.pendOf(e) != nil {
			r.dropPend(e.snap)
		}
	}
	pe.TB = nil
	return nil
}

// handledException is sys.exception(): the exception of the innermost except clause executing in
// an interpreter frame, from the top of the stack down; None outside one.
func (r *Runtime) handledException() Value {
	for i := len(r.frames) - 1; i >= 0; i-- {
		if v := r.frameHandled(i); v.Kind == model.KExc {
			return v
		}
	}
	return None
}

// frameHandled is the exception of the innermost except clause frame i is executing; None outside
// one.
func (r *Runtime) frameHandled(i int) Value {
	f := &r.frames[i]
	pf := r.pyFunc(f.fi)
	best, span := -1, uint32(1<<32-1)
	for k, h := range pf.Handlers {
		if uint32(f.pc) >= h.Lo && uint32(f.pc) < h.Hi && h.Hi-h.Lo < span {
			best, span = k, h.Hi-h.Lo
		}
	}
	if best >= 0 {
		if v := r.get(f.frame, int(pf.Handlers[best].Reg)); v.Kind == model.KExc {
			return v
		}
	}
	return None
}

// The traceback, frame and code types are runtime-made classes whose instances carry CPython's
// attributes.
const (
	tbTraceback = iota
	tbFrame
	tbCode
)

func (r *Runtime) tbClass(k int) (Value, error) {
	if r.tbClasses[k].Kind != 0 {
		return r.tbClasses[k], nil
	}
	var members []member
	switch k {
	case tbCode:
		members = codeMembers
	case tbFrame:
		members = frameMembers
	}
	c, err := r.goClass("builtins", []string{"traceback", "frame", "code"}[k], typeValue(tyObject), members)
	if err != nil {
		return Value{}, err
	}
	if err := r.addNativeAttrs(c, r.tbDescriptors(k)); err != nil {
		return Value{}, err
	}
	r.forever(c)
	r.tbClasses[k] = c
	return c, nil
}

// newWith makes an instance of tb class k with the attributes given, kept in its record.
func (r *Runtime) newWith(k int, attrs ...moduleConst) (Value, error) {
	obj, rec, err := r.newTbObject(k)
	if err != nil {
		return Value{}, err
	}
	for _, a := range attrs {
		r.setElem(rec, tbIndex[a.name], a.v)
	}
	return obj, nil
}

// newTbObject is a new instance of tb class k and its record, every field absent.
func (r *Runtime) newTbObject(k int) (Value, mem.Ref, error) {
	c, err := r.tbClass(k)
	if err != nil {
		return Value{}, 0, err
	}
	obj, err := r.newObject(c)
	if err != nil {
		return Value{}, 0, err
	}
	r.held(obj)
	rec, err := r.attachRecord(obj, tbFields(k))
	return obj, rec, err
}

// A traceback, frame or code object keeps its attributes in a record, the elements cell an
// instance's slots use, one field an attribute in tbAttrs order, as CPython's are struct fields: no
// dict, no keys. A frame's record goes on past its attributes.
const (
	tbFrameF = iota
	tbLastiF
	tbNextF
	tbLinenoF
)

const (
	fLocals = iota
	fLineno
	fTrace
	fLasti
	fGlobals
	fBuiltins
	fCode
	fTraceLines
	fTraceOpcodes
	frRegs     // the register window of the activation it is
	frFn       // and its function
	frBack     // f_back, when known
	frCaller   // the register window of the activation that called a traceback's outermost frame
	frCallerFn // and its function
	frGen      // a generator's frame's generator, uncounted (setFrameGen)
	frFields
)

// tbIndex is each kept attribute's field in its object's record; the names of the three types
// differ.
var tbIndex = map[string]int{}

func tbFields(k int) int {
	if k == tbFrame {
		return frFields
	}
	return len(tbAttrs[k])
}

// tbRecord is obj's record, 0 when it has none.
func (r *Runtime) tbRecord(obj Value) mem.Ref {
	if r.slotsKey == 0 {
		e, _ := r.slotsCell(obj, false)
		return e
	}
	cell, off, flags, ok := r.heap.OwnEntry(uint32(obj.Payload), r.slotsKey, 0)
	if !ok {
		return 0
	}
	if flags&value.PropPrivate == 0 {
		e, _ := r.slotsCell(obj, false)
		return e
	}
	return mem.Ref(r.heap.EntryRaw(cell, off).Payload)
}

// tbRecordMake is obj's record, made with n fields, all absent, when it has none.
func (r *Runtime) tbRecordMake(obj Value, n int) (mem.Ref, error) {
	if e := r.tbRecord(obj); e != 0 {
		return e, nil
	}
	return r.attachRecord(obj, n)
}

// attachRecord gives obj, which has none, a record of n fields, all absent.
func (r *Runtime) attachRecord(obj Value, n int) (mem.Ref, error) {
	if r.slotsKey == 0 {
		k, err := r.internKey(pkSlots)
		if err != nil {
			return 0, err
		}
		r.slotsKey = k
	}
	// Made empty, its slots holes, then given its length: no counted writes.
	e, err := r.heap.NewElements(uint32(n), 0, value.ElemFmtHoley)
	if err != nil {
		return 0, err
	}
	r.m.WriteU32(mem.Ref(e), value.ElemLengthOff, uint32(n))
	ev := Value{Kind: model.KTuple, Payload: uint64(e)}
	return mem.Ref(e), r.heap.AppendProp(uint32(obj.Payload), r.slotsKey, ev, value.PropPrivate|value.PropWritable)
}

// tbField is field i of obj's record, ok false when it is absent.
func (r *Runtime) tbField(obj Value, i int) (Value, bool) {
	e := r.tbRecord(obj)
	if e == 0 || i >= r.tupleLen(e) {
		return Value{}, false
	}
	v := r.elemAt(e, i)
	return v, !v.IsMissing()
}

// setTbField sets field i of obj's record; zero v makes it absent.
func (r *Runtime) setTbField(obj Value, i int, v Value) {
	e := r.tbRecord(obj)
	if e == 0 {
		var err error
		if e, err = r.tbRecordMake(obj, max(frFields, len(tbAttrs[tbCode]))); err != nil {
			return
		}
	}
	if v.Kind == 0 {
		v = value.Hole
	}
	r.setElem(e, i, v)
}

func (r *Runtime) tbAttr(obj Value, name string) (Value, bool) { return r.tbField(obj, tbIndex[name]) }
func (r *Runtime) setTbAttr(obj Value, name string, v Value)   { r.setTbField(obj, tbIndex[name], v) }

// codeFields are the code attributes code.replace takes, by the kind of value each holds.
var codeFields = map[string]uint64{"co_argcount": model.KInt, "co_posonlyargcount": model.KInt,
	"co_kwonlyargcount": model.KInt, "co_nlocals": model.KInt, "co_flags": model.KInt, "co_firstlineno": model.KInt,
	"co_name": value.KindString, "co_qualname": value.KindString, "co_filename": value.KindString,
	"co_varnames": model.KTuple, "co_freevars": model.KTuple, "co_cellvars": model.KTuple}

// privateSet gives object v the private entry name holding x, replacing the one it has.
func (r *Runtime) privateSet(v Value, name string, x Value) error {
	if cell, off, ok := r.privateEntry(mem.Ref(v.Payload), name); ok {
		r.heap.WriteCellValue(cell, off+value.PropValueOff, x)
		return nil
	}
	k, err := r.internKey(name)
	if err != nil {
		return err
	}
	return r.heap.AppendProp(uint32(v.Payload), k, x, value.PropPrivate)
}

// markExecuting records on frame object f that it is function fi's activation in register window
// regs.
func (r *Runtime) markExecuting(f Value, fi int, regs mem.Ref) error {
	if rec := r.tbRecord(f); rec != 0 {
		r.setElem(rec, frRegs, rawInt(int64(regs)))
		r.setElem(rec, frFn, rawInt(int64(fi)))
	}
	return nil
}

// markCaller records on frame object f the activation that called the one in register window regs.
func (r *Runtime) markCaller(f Value, regs mem.Ref) error {
	for j := len(r.frames) - 1; j > 0; j-- {
		if r.frames[j].frame == regs {
			c := r.frames[j-1]
			r.setTbField(f, frCaller, rawInt(int64(c.frame)))
			r.setTbField(f, frCallerFn, rawInt(int64(c.fi)))
			return nil
		}
	}
	return nil
}

// frameLocals is frame object f's f_locals: a running frame's read from its variables each time, as
// PyFrame_GetLocals does, then kept.
func (r *Runtime) frameLocals(f Value) (Value, error) {
	if j := r.frameActivation(f); j >= 0 {
		locals, err := r.localsOf(j)
		if err != nil {
			return Value{}, err
		}
		r.setTbField(f, fLocals, locals)
		return locals, nil
	}
	if v, ok := r.tbField(f, fLocals); ok {
		return v, nil
	}
	locals, err := r.newDict()
	if err != nil {
		return Value{}, err
	}
	r.setTbField(f, fLocals, locals)
	return locals, nil
}

// setFrameGen records generator g as frame object f's. As in CPython, the frame does not keep its
// generator alive: the record holds g uncounted, and g's death takes it back (genDied).
func (r *Runtime) setFrameGen(f, g Value) {
	r.setTbField(f, frGen, rawInt(int64(g.Kind<<32|g.Payload)))
}

// frameGen is frame object f's generator, ok false once it died or for a frame of none.
func (r *Runtime) frameGen(f Value) (Value, bool) {
	v, ok := r.tbField(f, frGen)
	if !ok {
		return Value{}, false
	}
	return Value{Kind: v.Payload >> 32, Payload: v.Payload & (1<<32 - 1)}, true
}

// genDied lets the frame object of generator g, which dies, forget it.
func (r *Runtime) genDied(g Value) {
	cell := r.genCell(g)
	if cell == 0 {
		return
	}
	regs := mem.Ref(r.m.ReadU32(cell, value.GenFrameOff))
	if regs == 0 {
		return
	}
	f := r.get(regs, genFrameSlot(r, r.genFunc(cell)))
	if f.Kind != model.KObj {
		return
	}
	if cur, ok := r.frameGen(f); ok && cur == g {
		r.setTbField(f, frGen, Value{})
	}
}

// frameExecuting reports whether frame object f's activation is still on the stack.
func (r *Runtime) frameExecuting(f Value) bool { return r.frameActivation(f) >= 0 }

// frameActivation is the stack entry of frame object f's activation, -1 when it is not running.
func (r *Runtime) frameActivation(f Value) int {
	rv, ok := r.tbField(f, frRegs)
	if !ok {
		return -1
	}
	regs := mem.Ref(int64(rv.Payload))
	fi := -1
	if v, ok := r.tbField(f, frFn); ok {
		fi = int(int64(v.Payload))
	}
	for j, a := range r.frames {
		if a.frame == regs && a.fi == fi {
			return j
		}
	}
	return -1
}

// frameMembers are the frame type's methods: clear() (frame_clear), which drops a finished frame's
// locals and refuses an executing one.
var frameMembers []member

var frameBackGetter int

// tbAttrs are the attributes warp keeps on traceback, frame and code objects, which their types'
// member and getset descriptors read; tbSettable the ones a program may assign.
var (
	tbAttrs = [3][]string{
		{"tb_frame", "tb_lasti", "tb_next", "tb_lineno"},
		{"f_locals", "f_lineno", "f_trace", "f_lasti", "f_globals", "f_builtins", "f_code", "f_trace_lines", "f_trace_opcodes"},
		{"co_argcount", "co_posonlyargcount", "co_kwonlyargcount", "co_flags", "co_nlocals", "co_filename", "co_name",
			"co_qualname", "co_firstlineno", "co_varnames", "co_cellvars", "co_freevars"},
	}
	tbSettable = map[string]bool{"tb_next": true, "f_trace": true, "f_trace_lines": true, "f_trace_opcodes": true, "f_lineno": true}
	tbGetters  = map[string]int{}
	tbSetters  = map[string]int{}
)

func lazyInit104() {
	if len(tbAttrs[tbFrame]) != frRegs || tbAttrs[tbFrame][fLocals] != "f_locals" || tbAttrs[tbFrame][fTraceOpcodes] != "f_trace_opcodes" ||
		tbAttrs[tbTraceback][tbFrameF] != "tb_frame" || tbAttrs[tbTraceback][tbLinenoF] != "tb_lineno" {
		panic("py: the record fields are out of step with tbAttrs")
	}
	frameMembers = []member{{"clear", methodFn("clear", frameClear)}}
	frameBackGetter = methodFn("f_back", frameBack)
	for _, names := range tbAttrs {
		for i, name := range names {
			tbIndex[name] = i
			tbGetters[name] = methodFn(name, func(r *Runtime, args []Value) (Value, error) {
				switch name {
				case "f_locals":
					return r.frameLocals(args[0])
				case "f_lineno", "f_lasti":
					// A running frame's position is its activation's (PyFrame_GetLineNumber); a
					// tracer's line events set the one it reports.
					if j := r.frameActivation(args[0]); j >= 0 && r.tracers == 0 {
						if name == "f_lineno" {
							return Int(int64(r.frameLine(j))), nil
						}
						return lasti(r.frames[j].pc), nil
					}
				}
				if v, ok := r.tbAttr(args[0], name); ok {
					return v, nil
				}
				return Value{}, raise("AttributeError", "'%s' object has no attribute '%s'", r.typeName(args[0]), name)
			})
			switch {
			case name == "f_lineno":
				tbSetters[name] = methodFn(name, frameSetLineno)
			case tbSettable[name]:
				tbSetters[name] = methodFn(name, func(r *Runtime, args []Value) (Value, error) {
					v := args[1]
					switch name {
					case "f_trace":
						// del f_trace leaves the frame without one.
						if v.Kind == 0 {
							v = None
						}
					case "f_trace_lines", "f_trace_opcodes":
						if v.Kind != model.KBool {
							return Value{}, raise("TypeError", "attribute value type must be bool")
						}
						if name == "f_trace_opcodes" && v == Bool(true) {
							r.opcodeTraceSet = true
						}
					}
					r.setTbAttr(args[0], name, v)
					return None, nil
				})
				if strings.HasPrefix(name, "f_trace") {
					nullableSetters[tbSetters[name]] = true
				}
			}
		}
	}
}

// tbDescriptors are tb class k's member and getset descriptors, in CPython's order for the type:
// those over the attributes warp keeps, and f_back.
func (r *Runtime) tbDescriptors(k int) []nativeAttr {
	kept := map[string]bool{}
	for _, n := range tbAttrs[k] {
		kept[n] = true
	}
	var out []nativeAttr
	for _, e := range cpythonTypeDicts[[]string{"traceback", "frame", "code"}[k]] {
		if e.kind != teMember && e.kind != teGetSet {
			continue
		}
		switch {
		case e.name == "f_back":
			out = append(out, nativeAttr{name: e.name, get: frameBackGetter, set: -1})
		case kept[e.name]:
			set, ok := tbSetters[e.name]
			if !ok {
				set = -1
			}
			out = append(out, nativeAttr{name: e.name, member: e.kind == teMember, get: tbGetters[e.name], set: set})
		}
	}
	return out
}

// frameBack is the f_back getset: the frame it records, else the frame of its activation's caller
// while that activation runs, else None.
func frameBack(r *Runtime, args []Value) (Value, error) {
	f := args[0]
	if v, ok := r.tbField(f, frBack); ok {
		return v, nil
	}
	if v, ok := r.tbField(f, frCaller); ok {
		regs := mem.Ref(int64(v.Payload))
		fi := -1
		if v, ok := r.tbField(f, frCallerFn); ok {
			fi = int(int64(v.Payload))
		}
		for j, a := range r.frames {
			if a.frame == regs && a.fi == fi {
				return r.liveFrame(j)
			}
		}
	}
	return None, nil
}

func frameClear(r *Runtime, args []Value) (Value, error) {
	if len(args) != 1 || !isInstance(args[0]) {
		return Value{}, raise("TypeError", "clear() takes no arguments")
	}
	f := args[0]
	if r.frameExecuting(f) {
		return Value{}, raise("RuntimeError", "cannot clear an executing frame")
	}
	// A suspended generator's frame: _PyGen_Finalize closes the generator.
	if g, ok := r.frameGen(f); ok {
		if g.Kind == model.KCoro && r.genState(r.genCell(g)) == genCreated {
			r.warnUnawaited(g)
		}
		if err := r.genClose(g); err != nil {
			return Value{}, err
		}
	}
	if l, ok := r.tbAttr(f, "f_locals"); ok && l.Kind == model.KDict {
		empty, err := r.newDict()
		if err != nil {
			return Value{}, err
		}
		r.adopt(l, empty)
	}
	return None, nil
}

// codeMembers are the code type's methods: replace(**fields) (code_replace_impl), a new code object
// of the same function with the fields given.
var codeMembers []member

func lazyInit105() {
	codeMembers = []member{{"replace", methodKw("replace", codeReplace)},
		{"co_positions", methodFn("co_positions", codePositions)}, {"co_lines", methodFn("co_lines", codeLines)}}
}

func codeReplace(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
	if len(args) == 0 {
		return Value{}, raise("TypeError", "unbound method code.replace() needs an argument")
	}
	self := args[0]
	fi, ok := r.codeFunc(self)
	if !ok {
		return Value{}, raise("TypeError", "descriptor 'replace' for 'code' objects doesn't apply to a '%s' object", r.typeName(self))
	}
	if len(args) > 1 {
		return Value{}, raise("TypeError", "replace() takes no positional arguments")
	}
	for i, k := range kwn {
		want, ok := codeFields[k]
		if !ok {
			return Value{}, raise("TypeError", "'%s' is an invalid keyword argument for replace()", k)
		}
		u := r.unwrap(kwv[i])
		switch {
		case want == model.KInt:
			n, err := r.clinicInt(kwv[i])
			if err != nil {
				return Value{}, err
			}
			kwv[i] = Int(int64(n))
		case want == value.KindString && u.Kind != value.KindString:
			return Value{}, raise("TypeError", "replace() argument '%s' must be str, not %s", k, r.typeName(kwv[i]))
		case want == model.KTuple && u.Kind != model.KTuple:
			return Value{}, raise("TypeError", "replace() argument '%s' must be tuple, not %s", k, r.typeName(kwv[i]))
		}
	}
	var attrs []moduleConst
	for name := range codeFields {
		if v, ok := r.tbAttr(self, name); ok {
			attrs = append(attrs, moduleConst{name, v})
		}
	}
	for i, k := range kwn {
		attrs = append(attrs, moduleConst{k, kwv[i]})
	}
	c, err := r.newWith(tbCode, attrs...)
	if err != nil {
		return Value{}, err
	}
	k, err := r.internKey(pkCodeFn)
	if err != nil {
		return Value{}, err
	}
	return c, r.heap.AppendProp(uint32(c.Payload), k, rawInt(int64(fi)), value.PropPrivate|value.PropWritable)
}

// codeFlags is code object c's co_flags.
func (r *Runtime) codeFlags(c Value) int64 {
	if f, ok := r.tbAttr(c, "co_flags"); ok && f.Kind == model.KInt {
		return int64(f.Payload)
	}
	return 0
}

// fileOf is the file function fi's code comes from: the program's, or its module's.
func (r *Runtime) fileOf(fi int) string {
	if fi >= len(r.art.Funcs) {
		if u := r.unitOf(fi); u.art != nil {
			return u.art.SourceName
		}
		return "<dropped code>"
	}
	if fi < len(r.art.PyFuncs) && r.art.PyFuncs[fi].ModuleOf != 0 {
		return r.pyFunc(r.pyModuleFunc[r.art.PyFuncs[fi].ModuleOf-1]).File
	}
	return r.mainFile()
}

// coName is a function's co_name: its last name component, <module> for module code.
func (r *Runtime) coName(fi int) string {
	name := r.fn(fi).Name
	if strings.HasPrefix(name, "<module") {
		return "<module>"
	}
	if i := strings.LastIndexByte(name, '.'); i >= 0 {
		return name[i+1:]
	}
	return name
}

// codeObject is function fi's code object, made once: every function of that code, and its frames,
// share it, as in CPython. It names fi in a private entry.
func (r *Runtime) codeObject(fi int) (Value, error) {
	if c, ok := r.codeObjs[fi]; ok {
		return c, nil
	}
	if fi >= len(r.art.Funcs) {
		defer func() { r.unitOf(fi).pending = false }()
	}
	c, err := r.makeCode(fi)
	if err != nil {
		return Value{}, err
	}
	k, err := r.internKey(pkCodeFn)
	if err != nil {
		return Value{}, err
	}
	if err := r.heap.AppendProp(uint32(c.Payload), k, rawInt(int64(fi)), value.PropPrivate|value.PropWritable); err != nil {
		return Value{}, err
	}
	if r.codeObjs == nil {
		r.codeObjs = map[int]Value{}
	}
	r.recount(r.codeObjs[fi], c)
	r.codeObjs[fi] = c
	return c, nil
}

// codeFunc is the function index code object c runs, ok false for any other value.
func (r *Runtime) codeFunc(c Value) (int, bool) {
	if c.Kind != model.KObj {
		return 0, false
	}
	cell, off, ok := r.privateEntry(mem.Ref(c.Payload), pkCodeFn)
	if !ok {
		return 0, false
	}
	return int(int64(r.heap.EntryRaw(cell, off).Payload)), true
}

func (r *Runtime) makeCode(fi int) (Value, error) {
	name, err := r.newStr(r.coName(fi))
	if err != nil {
		return Value{}, err
	}
	qual, err := r.newStr(strings.TrimPrefix(r.fn(fi).Name, "<module "))
	if err != nil {
		return Value{}, err
	}
	if strings.HasPrefix(r.fn(fi).Name, "<module") {
		qual = name
	}
	file, err := r.newStr(r.fileOf(fi))
	if err != nil {
		return Value{}, err
	}
	sig, err := r.codeSignature(fi)
	if err != nil {
		return Value{}, err
	}
	c, err := r.newWith(tbCode, append([]moduleConst{{"co_name", name}, {"co_qualname", qual},
		{"co_filename", file}, {"co_firstlineno", Int(int64(r.lineAt(fi, -1)))}}, sig...)...)
	if err != nil {
		return Value{}, err
	}
	return c, nil
}

// lasti is f_lasti and tb_lasti of instruction pc: CPython's byte offset of a code unit, two bytes
// a unit, and every instruction one unit (co_positions yields one location each); -1 unknown.
func lasti(pc int) Value {
	if pc < 0 {
		return Int(-1)
	}
	return Int(int64(2 * pc))
}

func (r *Runtime) frameObject(fi, line, pc int, g, builtins mem.Ref, locals, back Value) (Value, error) {
	code, err := r.codeObject(fi)
	if err != nil {
		return Value{}, err
	}
	b, err := r.builtinsValue(builtins)
	if err != nil {
		return Value{}, err
	}
	f, rec, err := r.newTbObject(tbFrame)
	if err != nil {
		return Value{}, err
	}
	r.setFrameFields(rec, line, pc, locals)
	r.setElem(rec, fCode, code)
	r.setElem(rec, fGlobals, globalsValue(g))
	r.setElem(rec, fBuiltins, b)
	r.setElem(rec, fTrace, None)
	r.setElem(rec, fTraceLines, Bool(true))
	r.setElem(rec, fTraceOpcodes, Bool(false))
	if back.Kind != 0 {
		r.setElem(rec, frBack, back)
	}
	return f, nil
}

// setFrameFields brings a frame's record up to where its activation is: its line, offset and
// locals.
func (r *Runtime) setFrameFields(rec mem.Ref, line, pc int, locals Value) {
	r.setElem(rec, fLineno, lineValue(line))
	r.setElem(rec, fLasti, lasti(pc))
	if locals.Kind == 0 {
		locals = value.Hole
	}
	r.setElem(rec, fLocals, locals)
}

// cFrame is the frame object of a C function's traceback entry e (PyFrame_New over its code, in
// the interpreter's builtins).
func (r *Runtime) cFrame(e tbEntry) (Value, error) {
	locals, err := r.newDict()
	if err != nil {
		return Value{}, err
	}
	b, err := r.builtinsValue(0)
	if err != nil {
		return Value{}, err
	}
	return r.newWith(tbFrame, moduleConst{"f_code", e.code}, moduleConst{"f_lineno", lineValue(e.line)},
		moduleConst{"f_globals", globalsValue(e.globals)}, moduleConst{"f_locals", locals},
		moduleConst{"f_lasti", lasti(e.pc)}, moduleConst{"f_builtins", b}, moduleConst{"f_trace", None},
		moduleConst{"f_trace_lines", Bool(true)}, moduleConst{"f_trace_opcodes", Bool(false)})
}

// tbFrame is the frame object of traceback entry e, back its f_back (zero to find its caller when
// asked).
func (r *Runtime) tbFrame(e tbEntry, back Value) (Value, error) {
	// The frame catching the exception runs on: its f_locals is read from its variables when asked.
	if e.regs != 0 && r.activationOf(e.regs, e.fi) >= 0 {
		frame, err := r.frameObject(e.fi, e.line, e.pc, e.globals, e.builtins, Value{}, back)
		if err != nil {
			return Value{}, err
		}
		return frame, r.markExecuting(frame, e.fi, e.regs)
	}
	locals, err := r.newDict()
	if err != nil {
		return Value{}, err
	}
	if vals := r.pendOf(e); len(vals) > pendRegs {
		regs := vals[pendRegs:]
		get := func(reg int) Value {
			if reg < len(regs) {
				return regs[reg]
			}
			return Value{}
		}
		if err := r.localsFrom(locals, e.fi, get, e.pc); err != nil {
			return Value{}, err
		}
	}
	frame, err := r.frameObject(e.fi, e.line, e.pc, e.globals, e.builtins, locals, back)
	if err != nil {
		return Value{}, err
	}
	if e.regs != 0 {
		if err := r.markExecuting(frame, e.fi, e.regs); err != nil {
			return Value{}, err
		}
	}
	return frame, nil
}

// popHandlers is POP_EXCEPT for stack entry top returning ret from inside except clauses: the
// exception each one handles goes first, as CPython's return pops it.
func (r *Runtime) popHandlers(top int, ret Value) {
	af := r.frames[top]
	popped := false
	for _, h := range r.pyFunc(af.fi).Handlers {
		if uint32(af.pc) < h.Lo || uint32(af.pc) >= h.Hi {
			continue
		}
		if v := r.get(af.frame, int(h.Reg)); v.Kind != 0 && v != ret {
			r.set(af.frame, int(h.Reg), Value{})
			popped = true
		}
	}
	if popped {
		r.deathPoint()
	}
}

// settleFrame brings the frame object of stack entry i, which stops running, up to date: the line
// and offset it stopped at and its locals, which it keeps.
func (r *Runtime) settleFrame(i int, returned bool) {
	f := r.frames[i]
	// Returning, a frame object the activation alone holds dies with it, unseen: CPython's frame clear
	// takes ownership of the frame's data only for one something else holds. Unwinding, the
	// exception's traceback entries name it uncounted, until it is caught.
	if n, ok := r.refCount(f.fobj); returned && ok && n <= 1 && *r.m.CellPrefixWord(mem.Ref(f.fobj.Payload))&rcWeak == 0 {
		return
	}
	locals, err := r.localsOf(i)
	if err != nil {
		return
	}
	if rec := r.tbRecord(f.fobj); rec != 0 {
		r.setFrameFields(rec, r.frameLine(i), f.pc, locals)
	}
}

// liveFrame is sys._getframe's frame for stack entry i, its callers chained through f_back.
func (r *Runtime) liveFrame(i int) (Value, error) {
	back := None
	for j := 0; j <= i; j++ {
		locals, err := r.localsOf(j)
		if err != nil {
			return Value{}, err
		}
		f := r.frames[j]
		if f.fobj.Kind != 0 {
			// The activation's frame object, its line, offset and locals brought up to date.
			if rec := r.tbRecord(f.fobj); rec != 0 {
				r.setFrameFields(rec, r.frameLine(j), f.pc, locals)
			}
			back = f.fobj
			continue
		}
		// A generator's frame outlives the activation, and its f_back is whichever resumed it.
		gen := false
		for _, l := range r.genLive {
			gen = gen || l.frame == f.frame
		}
		fixed := back
		if gen {
			fixed = Value{}
		}
		fo, err := r.frameObject(f.fi, r.frameLine(j), f.pc, f.globals, f.builtins, locals, fixed)
		if err != nil {
			return Value{}, err
		}
		if err := r.markExecuting(fo, f.fi, f.frame); err != nil {
			return Value{}, err
		}
		if gen {
			if err := r.markCaller(fo, f.frame); err != nil {
				return Value{}, err
			}
		}
		r.setRecordValue(&r.frames[j].fobj, fo)
		back = fo
	}
	return back, nil
}

// sourceOf is the text of a file a frame names: the program's, a compiled-in module's, or a frozen
// stdlib module's; "" when warp has none.
func (r *Runtime) sourceOf(file string) string {
	// A name in angle brackets is no file to read: a program given as a string (-c) or on stdin, code
	// compiled from a string, or a module CPython freezes ('<frozen runpy>').
	if strings.HasPrefix(file, "<") {
		return ""
	}
	if file == r.mainFile() {
		return r.art.Source
	}
	for _, u := range r.units[1:] {
		if u.art != nil && u.art.SourceName == file {
			return u.art.Source
		}
	}
	for _, fi := range r.pyModuleFunc {
		pf := r.pyFunc(fi)
		if pf.File != file {
			continue
		}
		if pf.Source != "" {
			return pf.Source
		}
		if s, ok := stdlib.FrozenSource(pf.Module); ok {
			return s
		}
	}
	return ""
}

// rawLine is line n of src without its newline; ok false past the end.
func rawLine(src string, n int) (string, bool) {
	for i := 1; src != ""; i++ {
		l, rest, _ := strings.Cut(src, "\n")
		if i == n {
			return strings.TrimSuffix(l, "\r"), true
		}
		src = rest
	}
	return "", false
}

// sysExcepthook is the builtin id of sys.excepthook's default.
var sysExcepthook int

// reportUncaught reports the exception that ended the main module on Options.Err, as CPython does
// before it shuts down: SystemExit's message, else through sys.excepthook (the program's own if it
// replaced it).
func (r *Runtime) reportUncaught(pe *PyError) {
	if r.opts.Err == nil {
		return
	}
	// The hook and the report run code, where pe, which nothing counts, stays alive.
	held := r.fly(pe)
	defer r.landed(held)
	if pe.Type == "SystemExit" {
		if _, msg, _ := r.ExitCode(pe); msg != "" {
			fmt.Fprintln(r.opts.Err, msg)
		}
		return
	}
	var hook Value
	if m, ok := r.modules["sys"]; ok {
		hook, _ = r.dictGetStr(r.moduleDict(m), "excepthook")
	}
	if hook.Kind == 0 || hook == (Value{Kind: model.KBuiltin, Payload: uint64(sysExcepthook)}) {
		r.writeStderr(r.FormatException(pe))
		return
	}
	exc, ok := r.caught(pe)
	if !ok {
		fmt.Fprint(r.opts.Err, r.FormatException(pe))
		return
	}
	if _, err := r.call(hook, []Value{r.classOf(exc), exc, r.excField(mem.Ref(exc.Payload), excTracebackF)}); err != nil {
		fmt.Fprint(r.opts.Err, "Error in sys.excepthook:\n"+r.FormatException(err)+"\nOriginal exception was:\n"+r.FormatException(pe))
	}
}

// FormatException is the report CPython prints for an uncaught exception: its causes and contexts
// first, then each traceback, most recent call last.
func (r *Runtime) FormatException(err error) string {
	pe, ok := err.(*PyError)
	if !ok {
		return err.Error() + "\n"
	}
	// The report runs code (str() of each exception in the chain, notes), where the exception,
	// which nothing counts, stays alive.
	held := r.fly(pe)
	defer r.landed(held)
	var sb strings.Builder
	if pe.Exc.Kind != model.KExc && pe.Args != nil {
		// The line is the str() of its arguments; when that fails the Go message stands.
		r.excOf(pe)
	}
	if pe.Exc.Kind == model.KExc {
		pending := make([]tbEntry, len(pe.TB))
		copy(pending, pe.TB)
		if pe.Context.Kind == model.KExc && r.excField(mem.Ref(pe.Exc.Payload), excContextF).Kind == model.KNone {
			r.setExcField(mem.Ref(pe.Exc.Payload), excContextF, pe.Context)
		}
		r.formatExc(&sb, pe.Exc, pending, map[Value]bool{})
		return sb.String()
	}
	if pe.Context.Kind == model.KExc {
		r.formatExc(&sb, pe.Context, nil, map[Value]bool{})
		sb.WriteString("\nDuring handling of the above exception, another exception occurred:\n\n")
	}
	r.formatFrames(&sb, pe.TB, None)
	sb.WriteString(pe.Error() + "\n")
	return sb.String()
}

func (r *Runtime) formatExc(sb *strings.Builder, exc Value, pending []tbEntry, seen map[Value]bool) {
	seen[exc] = true
	ref := mem.Ref(exc.Payload)
	cause, context := r.excField(ref, excCauseF), r.excField(ref, excContextF)
	switch {
	case cause.Kind == model.KExc && !seen[cause]:
		r.formatExc(sb, cause, nil, seen)
		sb.WriteString("\nThe above exception was the direct cause of the following exception:\n\n")
	case context.Kind == model.KExc && !seen[context] && !r.suppressContext(exc):
		r.formatExc(sb, context, nil, seen)
		sb.WriteString("\nDuring handling of the above exception, another exception occurred:\n\n")
	}
	r.formatFrames(sb, pending, r.excField(ref, excTracebackF))
	sb.WriteString(r.excLine(exc))
	if notes, err := r.getAttr(exc, "__notes__"); err == nil {
		if xs, err := r.items(notes); err == nil {
			for _, n := range xs {
				sb.WriteString(r.str(n) + "\n")
			}
		}
	}
}

func (r *Runtime) suppressContext(exc Value) bool {
	v, err := r.getAttr(exc, "__suppress_context__")
	return err == nil && v.Kind == model.KBool && v.Payload != 0
}

// formatFrames writes the pending entries (innermost first) and then the chain tb, outermost first.
func (r *Runtime) formatFrames(sb *strings.Builder, pending []tbEntry, tb Value) {
	type row struct {
		file, name string
		line       int
		fi, pc     int // the code and instruction it failed at, fi -1 when not known
	}
	var rows []row
	for i := len(pending) - 1; i >= 0; i-- {
		e := pending[i]
		if e.code.Kind != 0 {
			file, err1 := r.getAttr(e.code, "co_filename")
			name, err2 := r.getAttr(e.code, "co_name")
			if err1 == nil && err2 == nil {
				rows = append(rows, row{r.str(file), r.str(name), e.line, -1, -1})
			}
			continue
		}
		rows = append(rows, row{r.fileOf(e.fi), r.coName(e.fi), e.line, e.fi, e.pc})
	}
	// attr reads a dotted attribute path; a traceback a program rebuilt badly ends the walk.
	attr := func(v Value, path ...string) (Value, bool) {
		for _, name := range path {
			var err error
			if v, err = r.getAttr(v, name); err != nil {
				return Value{}, false
			}
		}
		return v, true
	}
	for tb.Kind != model.KNone && isInstance(tb) {
		line, ok1 := attr(tb, "tb_lineno")
		file, ok2 := attr(tb, "tb_frame", "f_code", "co_filename")
		name, ok3 := attr(tb, "tb_frame", "f_code", "co_name")
		next, ok4 := attr(tb, "tb_next")
		if !ok1 || !ok2 || !ok3 || !ok4 {
			break
		}
		w := row{r.str(file), r.str(name), int(int64(line.Payload)), -1, -1}
		if code, ok := attr(tb, "tb_frame", "f_code"); ok {
			if fi, ok := r.codeFunc(code); ok {
				if lasti, ok := attr(tb, "tb_lasti"); ok && lasti.Kind == model.KInt && int64(lasti.Payload) >= 0 {
					w.fi, w.pc = fi, int(int64(lasti.Payload))/2
				}
			}
		}
		rows = append(rows, w)
		tb = next
	}
	if len(rows) == 0 {
		return
	}
	sb.WriteString("Traceback (most recent call last):\n")
	for _, w := range rows {
		fmt.Fprintf(sb, "  File \"%s\", line %d, in %s\n", w.file, w.line, w.name)
		// display_source_line: the line without its indentation, then tb_displayline's carets.
		if full, ok := rawLine(r.sourceOf(w.file), w.line); ok {
			sb.WriteString("    " + strings.TrimLeft(full, " \t\f") + "\n")
			if w.fi >= 0 {
				sb.WriteString(r.caretLine(w.fi, w.pc, full))
			}
		}
	}
}

// excLine is an exception's last report line: its type, qualified outside builtins and __main__,
// and its message.
func (r *Runtime) excLine(exc Value) string {
	name := r.typeName(exc)
	if c := r.classOf(exc); c.Kind == model.KClass {
		name = r.m.ReadString(mem.Ref(r.clsField(mem.Ref(c.Payload), clsQual).Payload))
		if m, ok := r.dictGetStr(r.clsDict(mem.Ref(c.Payload)), "__module__"); ok && m.Kind == value.KindString {
			if mod := r.m.ReadString(mem.Ref(m.Payload)); mod != "__main__" && mod != "builtins" {
				name = mod + "." + name
			}
		}
	}
	// print_exception_message: a SyntaxError's msg after its file and line, nothing for None.
	head, value := "", exc
	if h, msg, ok := r.synReport(exc); ok {
		head, value = h, msg
		if value.Kind == model.KNone {
			return head + name + "\n"
		}
	}
	msg, err := r.toStr(value)
	if err != nil {
		return head + name + ": <exception str() failed>\n"
	}
	if msg == "" {
		return head + name + "\n"
	}
	return head + name + ": " + msg + "\n"
}

func (r *Runtime) str(v Value) string {
	s, err := r.toStr(v)
	if err != nil {
		return r.repr(v)
	}
	return s
}

func lazyInit106() {
	excInfo := func(r *Runtime) (Value, error) {
		h := r.handledException()
		if h.Kind != model.KExc {
			return r.newTuple([]Value{None, None, None})
		}
		return r.newTuple([]Value{r.classOf(h), h, r.excField(mem.Ref(h.Payload), excTracebackF)})
	}
	sysExcepthook = modFn("sys", "excepthook", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("excepthook", args, 3, 3); err != nil {
			return Value{}, err
		}
		// PyErr_Display: the report goes to sys.stderr, nowhere when it is None.
		if stderr, err := r.sysStream("stderr"); err == nil && stderr.Kind == model.KNone {
			return None, nil
		}
		exc := args[1]
		if exc.Kind != model.KExc {
			r.writeStderr(fmt.Sprintf("TypeError: print_exception(): Exception expected for value, %s found\n", r.typeName(exc)))
			return None, nil
		}
		if args[2].Kind != model.KNone && r.excField(mem.Ref(exc.Payload), excTracebackF).Kind == model.KNone {
			r.setExcField(mem.Ref(exc.Payload), excTracebackF, args[2])
		}
		var sb strings.Builder
		r.formatExc(&sb, exc, nil, map[Value]bool{})
		r.writeStderr(sb.String())
		return None, nil
	})
	spec("sys").funcs = append(spec("sys").funcs, moduleFunc{"__excepthook__", sysExcepthook})
	// displayhook is Python/sysmodule.c's: the value's repr and a newline on sys.stdout, kept as
	// builtins._ (None is not shown); an unencodable repr is written backslash-escaped.
	dh := modFn("sys", "displayhook", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("displayhook", args, 1, 1); err != nil {
			return Value{}, err
		}
		v := args[0]
		if v.Kind == model.KNone {
			return None, nil
		}
		if _, err := r.importModule("builtins"); err != nil {
			return Value{}, err
		}
		if err := r.dictSetStr(r.builtinsDict, "_", None); err != nil {
			return Value{}, err
		}
		sys, err := r.importModule("sys")
		if err != nil {
			return Value{}, err
		}
		out, ok := r.dictGetStr(r.moduleDict(sys), "stdout")
		if !ok || out.Kind == model.KNone {
			return Value{}, raise("RuntimeError", "lost sys.stdout")
		}
		text, err := r.toRepr(v)
		if err != nil {
			return Value{}, err
		}
		if err := r.printTo(out, 1, func(int) (string, error) { return text, nil }, "", "\n"); err != nil {
			if !r.errIs(err, "UnicodeEncodeError") {
				return Value{}, err
			}
			enc := "utf-8"
			if e, err := r.getAttr(out, "encoding"); err == nil && e.Kind == value.KindString {
				enc = r.m.ReadString(mem.Ref(e.Payload))
			}
			b, err := r.encodeTo(text, enc, "backslashreplace")
			if err != nil {
				return Value{}, err
			}
			if buf, err := r.getAttr(out, "buffer"); err == nil {
				if _, err := r.callMethod(buf, "write", b); err != nil {
					return Value{}, err
				}
			} else {
				s, err := r.decodeFrom(r.bytesOf(b), enc, "strict")
				if err != nil {
					return Value{}, err
				}
				if _, err := r.callMethod(out, "write", s); err != nil {
					return Value{}, err
				}
			}
			if err := r.printTo(out, 0, nil, "", "\n"); err != nil {
				return Value{}, err
			}
		}
		return None, r.dictSetStr(r.builtinsDict, "_", v)
	})
	spec("sys").funcs = append(spec("sys").funcs, moduleFunc{"__displayhook__", dh})
	modFn("sys", "exc_info", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("exc_info", args, 0, 0); err != nil {
			return Value{}, err
		}
		return excInfo(r)
	})
	modFn("sys", "exception", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("exception", args, 0, 0); err != nil {
			return Value{}, err
		}
		return r.handledException(), nil
	})
	modFn("sys", "_getframe", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("_getframe", args, 0, 1); err != nil {
			return Value{}, err
		}
		depth := 0
		if len(args) == 1 {
			var err error
			if depth, err = r.clinicInt(args[0]); err != nil {
				return Value{}, err
			}
		}
		i := len(r.frames) - 1 - depth
		if depth < 0 || i < 0 {
			return Value{}, raise("ValueError", "call stack is not deep enough")
		}
		return r.liveFrame(i)
	})
	defType(tyBaseException, "with_traceback", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("with_traceback", args[1:], 1, 1); err != nil {
			return Value{}, err
		}
		if tb := args[1]; tb.Kind != model.KNone {
			if c, err := r.tbClass(tbTraceback); err != nil || r.classOf(tb) != c {
				if err != nil {
					return Value{}, err
				}
				return Value{}, raise("TypeError", "__traceback__ must be a traceback or None")
			}
		}
		r.setExcField(mem.Ref(args[0].Payload), excTracebackF, args[1])
		return args[0], nil
	})
}

// CPython's code flags.
const (
	coOptimized         = 0x1
	coNewLocals         = 0x2
	coVarArgs           = 0x4
	coVarKeywords       = 0x8
	coNested            = 0x10
	coGenerator         = 0x20
	coCoroutine         = 0x80
	coIterableCoroutine = 0x100
	coAsyncGenerator    = 0x200
)

// codeSignature is a code object's signature fields: argument counts, varnames (the parameters,
// then the other locals), flags and free variables.
func (r *Runtime) codeSignature(fi int) ([]moduleConst, error) {
	pf := r.pyFunc(fi)
	var names []Value
	seen := map[string]bool{}
	add := func(n string) error {
		if n == "" || seen[n] || strings.HasPrefix(n, ".") {
			return nil
		}
		seen[n] = true
		s, err := r.newStr(n)
		names = append(names, s)
		return err
	}
	for _, n := range pf.Params {
		if err := add(n); err != nil {
			return nil, err
		}
	}
	for _, n := range pf.Locals {
		if err := add(n); err != nil {
			return nil, err
		}
	}
	varnames, err := r.newTuple(names)
	if err != nil {
		return nil, err
	}
	var frees []Value
	for _, n := range pf.FreeNames {
		s, err := r.newStr(n)
		if err != nil {
			return nil, err
		}
		frees = append(frees, s)
	}
	freevars, err := r.newTuple(frees)
	if err != nil {
		return nil, err
	}
	cellvars, err := r.newTuple(nil)
	if err != nil {
		return nil, err
	}
	flags := int64(0)
	if pf.Module == "" && fi != 0 && pf.Locals != nil {
		flags = coOptimized | coNewLocals
	}
	if pf.VarArgs {
		flags |= coVarArgs
	}
	if pf.VarKw {
		flags |= coVarKeywords
	}
	if pf.Frees > 0 {
		flags |= coNested
	}
	switch {
	case pf.Coroutine && pf.Generator:
		flags |= coAsyncGenerator
	case pf.Coroutine:
		flags |= coCoroutine
	case pf.Generator:
		flags |= coGenerator
	}
	return []moduleConst{
		{"co_argcount", Int(int64(r.fn(fi).NumParams))},
		{"co_posonlyargcount", Int(int64(pf.PosOnly))},
		{"co_kwonlyargcount", Int(int64(pf.KwOnly))},
		{"co_varnames", varnames},
		{"co_nlocals", Int(int64(len(names)))},
		{"co_flags", Int(flags)},
		{"co_freevars", freevars},
		{"co_cellvars", cellvars},
	}, nil
}

// writeStderr writes text to sys.stderr, as PyErr_Display does, and flushes it; to the run's
// standard error when sys.stderr is not set up yet.
func (r *Runtime) writeStderr(text string) {
	stderr, err := r.sysStream("stderr")
	if err != nil || stderr.Kind == model.KNone {
		if r.opts.Err != nil {
			fmt.Fprint(r.opts.Err, text)
		}
		return
	}
	s, err := r.newStr(text)
	if err == nil {
		_, err = r.callMethod(stderr, "write", s)
	}
	if err == nil {
		_, err = r.callMethod(stderr, "flush")
	}
	if err != nil && r.opts.Err != nil {
		fmt.Fprint(r.opts.Err, text)
	}
}

func init() { lazyInits = append(lazyInits, lazyInit104, lazyInit105, lazyInit106) }
