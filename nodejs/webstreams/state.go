package webstreams

import "github.com/samyfodil/warp/js"

// The numbers and flags of the interfaces' instances are in their internal fields and private slots,
// as their values are: a stream costs no Go allocation, and a stream no one references is collected
// with what it holds. Each kind of object has its flags (its state and booleans packed in a number) in
// the fFlags field, and a private brand slot, whose presence is the object's brand.
var (
	sRSFlags       = js.NewPrivate("webstreams.readableStream")
	sReaderFlags   = js.NewPrivate("webstreams.reader")
	sDCFlags       = js.NewPrivate("webstreams.defaultController")
	sWSFlags       = js.NewPrivate("webstreams.writableStream")
	sWCFlags       = js.NewPrivate("webstreams.writableController")
	sTSFlags       = js.NewPrivate("webstreams.transformStream")
	sWriterBrand   = js.NewPrivate("webstreams.writer")
	sTCBrand       = js.NewPrivate("webstreams.transformController")
	sBYOBBrand     = js.NewPrivate("webstreams.byobRequestBrand")
	sHWM           = js.NewPrivate("webstreams.highWaterMark")
	sReleasedError = js.NewPrivate("webstreams.releasedError")
	sBCFlags       = js.NewPrivate("webstreams.byteController")
	sStrategyBrand = js.NewPrivate("webstreams.strategy")
	sAuto          = js.NewPrivate("webstreams.autoAllocate")
	sBTotal        = js.NewPrivate("webstreams.byteTotal")
)

const (
	stateMask = 3 // the low bits of a stream's flags

	rsDisturbed = 4
	rsBytes     = 8 // its controller is a ReadableByteStreamController

	writerBrandBit             = 1
	writerReadyUsed            = 2
	writerClosedUsed           = 4
	writerReadyReleased        = 8
	writerClosedReleased       = 16
	readerFlagBYOB             = 1
	readerFlagClosedUsed       = 2
	readerFlagReleasedReadable = 4
	readerFlagReleasedOther    = 8

	dcStarted        = 1
	dcCloseRequested = 2
	dcPullAgain      = 4
	dcPulling        = 8

	wsBackpressure            = 4
	wsAbortPending            = 8
	wsAbortWasAlreadyErroring = 16
	wsClosedRejected          = 32 // RejectCloseAndClosedPromiseIfNeeded ran
	wsClosedAsked             = 64 // ClosedPromise made its promise, which the Go close settles

	wcStarted = 1

	tsBackpressure    = 1
	tsBackpressureSet = 2
)

// view is an object's internal fields, found once for the steps that read and write several of
// them, and its flags, in the fFlags field.
type view struct {
	m *realm
	o js.Value
	f js.Fields
}

func (m *realm) view(o js.Value) view { return view{m, o, o.Fields()} }

func (v view) flags() int { return int(v.num(fFlags)) }

func (v view) setFlags(f int) { v.f.SetNumber(fFlags, float64(f)) }

// num is the number in field i, 0 for a field not set.
func (v view) num(i int) float64 {
	if x, ok := v.f.Number(i); ok && x == x {
		return x
	}
	return 0
}

func (v view) get(i int) js.Value          { return v.f.Get(i) }
func (v view) set(i int, x js.Value) error { return v.f.Set(i, x) }
func (v view) setNum(i int, x float64)     { v.f.SetNumber(i, x) }

// setFlags stores the flags of an object that has its fields: that allocates nothing and fails only
// on a Runtime already faulted, which its next call reports.
func (m *realm) setFlags(o js.Value, f int) { o.SetInternalField(fFlags, m.r.Number(float64(f))) }

// brand makes o an object of the kind whose brand is k, its flags f: it gets its n fields (each kind
// the ones up to the last it uses), then the brand, whose presence is what a brand check tests.
func (m *realm) brand(o js.Value, k js.Private, f, n int) error {
	if err := o.SetInternalFieldCount(n); err != nil {
		return err
	}
	if err := o.SetPrivate(k, m.r.Number(0)); err != nil {
		return err
	}
	return m.setFNum(o, fFlags, float64(f))
}

func (v view) bit(b int) bool { return v.flags()&b != 0 }

func (v view) setBit(b int, on bool) {
	f := v.flags()
	if on {
		f |= b
	} else {
		f &^= b
	}
	v.setFlags(f)
}

func (v view) state() int { return v.flags() & stateMask }

func (v view) setState(s int) { v.setFlags(v.flags()&^stateMask | s) }

// rsView is a ReadableStream's slots.
type rsView struct{ view }

func (m *realm) rs(o js.Value) rsView { return rsView{m.view(o)} }

func (s rsView) disturbed() bool                  { return s.bit(rsDisturbed) }
func (s rsView) setDisturbed()                    { s.setBit(rsDisturbed, true) }
func (s rsView) bytes() bool                      { return s.bit(rsBytes) }
func (m *realm) isReadableStream(v js.Value) bool { return v.HasPrivate(sRSFlags) }

func (m *realm) isBYOBReader(reader js.Value) bool {
	return int(m.fnum(reader, fFlags))&readerFlagBYOB != 0
}

// pullFlags is the flags a readable stream's controller keeps while it pulls.
type pullFlags struct{ view }

func (c pullFlags) started() bool        { return c.bit(dcStarted) }
func (c pullFlags) setStarted()          { c.setBit(dcStarted, true) }
func (c pullFlags) closeRequested() bool { return c.bit(dcCloseRequested) }
func (c pullFlags) setCloseRequested()   { c.setBit(dcCloseRequested, true) }
func (c pullFlags) pullAgain() bool      { return c.bit(dcPullAgain) }
func (c pullFlags) setPullAgain(on bool) { c.setBit(dcPullAgain, on) }
func (c pullFlags) pulling() bool        { return c.bit(dcPulling) }
func (c pullFlags) setPulling(on bool)   { c.setBit(dcPulling, on) }

// dcView is a ReadableStreamDefaultController's slots.
type dcView struct{ pullFlags }

func (m *realm) dc(o js.Value) dcView { return dcView{pullFlags{m.view(o)}} }

func (c dcView) hwm() float64 { return c.num(fHWM) }

// bcView is a ReadableByteStreamController's slots.
type bcView struct{ pullFlags }

func (m *realm) bc(o js.Value) bcView { return bcView{pullFlags{m.view(o)}} }

func (c bcView) hwm() float64      { return c.num(fHWM) }
func (c bcView) autoAllocate() int { return int(c.m.num(c.o, sAuto)) }
func (c bcView) total() int        { return int(c.m.num(c.o, sBTotal)) }
func (c bcView) setTotal(n int) error {
	return c.m.setNum(c.o, sBTotal, float64(n))
}

// wsView is a WritableStream's slots.
type wsView struct{ view }

func (m *realm) ws(o js.Value) wsView { return wsView{m.view(o)} }

func (w wsView) backpressure() bool                 { return w.bit(wsBackpressure) }
func (w wsView) setBackpressure(on bool)            { w.setBit(wsBackpressure, on) }
func (w wsView) abortPending() bool                 { return w.bit(wsAbortPending) }
func (w wsView) setAbortPending(on bool)            { w.setBit(wsAbortPending, on) }
func (w wsView) abortWasAlreadyErroring() bool      { return w.bit(wsAbortWasAlreadyErroring) }
func (w wsView) setAbortWasAlreadyErroring(on bool) { w.setBit(wsAbortWasAlreadyErroring, on) }
func (w wsView) closedRejected() bool               { return w.bit(wsClosedRejected) }
func (m *realm) isWritableStream(v js.Value) bool   { return v.HasPrivate(sWSFlags) }

// closeQueuedOrInFlight is WritableStreamCloseQueuedOrInFlight.
func (w wsView) closeQueuedOrInFlight() bool {
	return !w.get(fCloseRequest).IsUndefined() || !w.get(fInFlightClose).IsUndefined()
}

// wcView is a WritableStreamDefaultController's slots.
type wcView struct{ view }

func (m *realm) wc(o js.Value) wcView { return wcView{m.view(o)} }

func (c wcView) hwm() float64  { return c.num(fHWM) }
func (c wcView) started() bool { return c.bit(wcStarted) }
func (c wcView) setStarted()   { c.setBit(wcStarted, true) }

// backpressure is WritableStreamDefaultControllerGetBackpressure: the desired size is not positive.
func (c wcView) backpressure() bool { return c.hwm()-c.qTotal() <= 0 }

// tsView is a TransformStream's slots.
type tsView struct{ view }

func (m *realm) ts(o js.Value) tsView { return tsView{m.view(o)} }

func (t tsView) backpressure() bool      { return t.bit(tsBackpressure) }
func (t tsView) setBackpressure(on bool) { t.setBit(tsBackpressure, on) }
func (t tsView) backpressureSet() bool   { return t.bit(tsBackpressureSet) }
func (t tsView) setBackpressureSet()     { t.setBit(tsBackpressureSet, true) }

func (m *realm) isDefaultReader(reader js.Value) bool {
	return reader.HasPrivate(sReaderFlags) && !m.isBYOBReader(reader)
}

// The flags of the objects that hold a tee's, a pipe's or an iterator's state: each is a bit of the
// flags slot, and a pipe's action is above them.
var (
	sStFlags   = js.NewPrivate("webstreams.state")
	sIterFlags = js.NewPrivate("webstreams.iterator")
)

const (
	stBytes               = 1 << 0
	stReading             = 1 << 1
	stReadAgain1          = 1 << 2
	stReadAgain2          = 1 << 3
	stCanceled1           = 1 << 4
	stCanceled2           = 1 << 5
	stPreventClose        = 1 << 6
	stPreventAbort        = 1 << 7
	stPreventCancel       = 1 << 8
	stShuttingDown        = 1 << 9
	stRejected            = 1 << 10
	stPreventAbortSignal  = 1 << 11
	stPreventCancelSignal = 1 << 12
	stSync                = 1 << 13
	stFinished            = 1 << 14
	stIterator            = 1 << 15
	stTee                 = 1 << 16
	stActionShift         = 17
)

// stView is the state object of a tee, a pipe or a stream's async iterator.
type stView struct{ view }

// newState is a state object, with no prototype, whose flags are flags.
func (m *realm) newState(flags int) (js.Value, error) {
	o, err := m.r.NewObjectWithPrototype(m.null)
	if err != nil {
		return js.Value{}, err
	}
	return o, m.brand(o, sStFlags, flags, fWriter+1)
}

func (m *realm) st(o js.Value) stView   { return stView{m.view(o)} }
func (m *realm) iter(o js.Value) stView { return stView{m.view(o)} }

func (s stView) action() int { return s.flags() >> stActionShift }
func (s stView) setAction(a int) {
	s.setFlags(s.flags()&(1<<stActionShift-1) | a<<stActionShift)
}
func (s stView) bytes() bool                    { return s.bit(stBytes) }
func (s stView) setBytes(on bool)               { s.setBit(stBytes, on) }
func (s stView) reading() bool                  { return s.bit(stReading) }
func (s stView) setReading(on bool)             { s.setBit(stReading, on) }
func (s stView) readAgain1() bool               { return s.bit(stReadAgain1) }
func (s stView) setReadAgain1(on bool)          { s.setBit(stReadAgain1, on) }
func (s stView) readAgain2() bool               { return s.bit(stReadAgain2) }
func (s stView) setReadAgain2(on bool)          { s.setBit(stReadAgain2, on) }
func (s stView) canceled1() bool                { return s.bit(stCanceled1) }
func (s stView) setCanceled1(on bool)           { s.setBit(stCanceled1, on) }
func (s stView) canceled2() bool                { return s.bit(stCanceled2) }
func (s stView) setCanceled2(on bool)           { s.setBit(stCanceled2, on) }
func (s stView) preventClose() bool             { return s.bit(stPreventClose) }
func (s stView) setPreventClose(on bool)        { s.setBit(stPreventClose, on) }
func (s stView) preventAbort() bool             { return s.bit(stPreventAbort) }
func (s stView) setPreventAbort(on bool)        { s.setBit(stPreventAbort, on) }
func (s stView) preventCancel() bool            { return s.bit(stPreventCancel) }
func (s stView) setPreventCancel(on bool)       { s.setBit(stPreventCancel, on) }
func (s stView) shuttingDown() bool             { return s.bit(stShuttingDown) }
func (s stView) setShuttingDown(on bool)        { s.setBit(stShuttingDown, on) }
func (s stView) rejected() bool                 { return s.bit(stRejected) }
func (s stView) setRejected(on bool)            { s.setBit(stRejected, on) }
func (s stView) preventAbortSignal() bool       { return s.bit(stPreventAbortSignal) }
func (s stView) setPreventAbortSignal(on bool)  { s.setBit(stPreventAbortSignal, on) }
func (s stView) preventCancelSignal() bool      { return s.bit(stPreventCancelSignal) }
func (s stView) setPreventCancelSignal(on bool) { s.setBit(stPreventCancelSignal, on) }
func (s stView) sync() bool                     { return s.bit(stSync) }
func (s stView) setSync(on bool)                { s.setBit(stSync, on) }
func (s stView) finished() bool                 { return s.bit(stFinished) }
func (s stView) setFinished(on bool)            { s.setBit(stFinished, on) }

// settleIsClosed settles stream's closed promise (ClosedPromise) when something asked for it:
// fulfilled, or rejected with e and marked handled.
func (m *realm) settleIsClosed(stream js.Value, rejected bool, e js.Value) error {
	p := slot(stream, sIsClosed)
	if p.IsUndefined() {
		return nil
	}
	if rejected {
		return m.rejectHandled(p, e)
	}
	return m.resolve(p, js.Value{})
}
