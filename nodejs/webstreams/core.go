// Package webstreams is the WHATWG Streams Standard in Go: ReadableStream, WritableStream,
// TransformStream, their readers, writers and controllers, and the queuing strategies, with node's
// error codes.
//
// An instance's scalar state is Go data on the object; every JS value it keeps (its controller, its
// queue, a pending promise, the source's algorithms) is in a private slot of the object, where the
// collector traces it with the object. A Go value never holds a js.Value: it would be a root, and a
// stream referencing itself through its source would never be collected. The functions a step hands
// to JS (promise reactions, algorithms) are made once per runtime and bound to their state.
package webstreams

import (
	"errors"
	"fmt"
	"math"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/webidl"
)

// realm is one runtime's interfaces and shared functions.
type realm struct {
	r *js.Runtime

	readableStream, defaultReader, byobReader, defaultController, byteController, byobRequest *webidl.Class
	writableStream, writer, writableController                                                *webidl.Class
	transformStream, transformController                                                      *webidl.Class
	byteLengthStrategy, countStrategy                                                         *webidl.Class
	asyncIteratorProto                                                                        js.Value
	null                                                                                      js.Value
	fulfilled                                                                                 js.Value // a promise fulfilled with undefined (react)

	fns [numFns]js.Value

	errorsMade int // the coded errors made, for tests

	// intrinsics read once, before user code can replace them
	arrayBuffer, uint8Array, dataView js.Value
	typedArrayTag                     js.Value // %TypedArray%.prototype[@@toStringTag]'s getter
	reflectHas                        js.Value
	closeSentinel                     js.Value // the close record a WritableStream queues
	abortCtor                         js.Value // internal/abort_controller's AbortController, once a stream needs one
	typedArrays                       map[string]typedArray

	// a transfer's: the symbols of node's transfer protocol, the transfer mode private symbol (a
	// CloneableDOMException's mark), the constructors a deserializeInfo names, and what a transfer
	// first makes
	kTransfer, kTransferList, kDeserialize, kClone, transferMode   js.Value
	noop                                                           js.Value
	transferredReadable, transferredWritable, transferredTransform js.Value
	xfer                                                           *transferIntrinsics
}

type typedArray struct {
	ctor js.Value
	size int
}

var typedArrayNames = []struct {
	name string
	size int
}{
	{"Int8Array", 1}, {"Uint8Array", 1}, {"Uint8ClampedArray", 1}, {"Int16Array", 2}, {"Uint16Array", 2},
	{"Int32Array", 4}, {"Uint32Array", 4}, {"Float16Array", 2}, {"Float32Array", 4}, {"Float64Array", 8},
	{"BigInt64Array", 8}, {"BigUint64Array", 8},
}

type realmKey struct{}

func get(r *js.Runtime) (*realm, error) {
	if m, ok := r.Data(realmKey{}).(*realm); ok {
		return m, nil
	}
	m := &realm{r: r}
	r.SetData(realmKey{}, m)
	if err := r.Unscoped(m.init); err != nil {
		r.SetData(realmKey{}, nil)
		return nil, err
	}
	return m, nil
}

// fnID is one of the runtime's shared host functions, an index of the realm's fns: their names are
// resolved once, as they are made, not at every reaction.
type fnID int

const (
	fnNone fnID = iota
	fnReadAllRead
	fnReadAllNext
	fnTeePull
	fnTeeCancel
	fnTeeReaderErrored
	fnTeeChunk
	fnTeeReadInto
	fnTeeChunkInto
	fnPipeReady
	fnPipeSourceErrored
	fnPipeDestErrored
	fnPipeSourceClosed
	fnPipeWrote
	fnPipeActionDone
	fnPipeActionFailed
	fnPipeAbort
	fnFromPull
	fnFromNext
	fnFromValue
	fnFromCancel
	fnFromReturned
	fnIterChainNext
	fnIterChainReturn
	fnIterReturned
	fnResolveUndefined
	fnRejectWith
	fnReadIntoRequest
	fnDefaultStarted
	fnDefaultStartFailed
	fnDefaultPulled
	fnDefaultPullFailed
	fnByteStarted
	fnByteStartFailed
	fnBytePulled
	fnBytePullFailed
	fnTsTransformFailed
	fnTsWriteAfterBackpressure
	fnTsAbortCanceled
	fnTsAbortCancelFailed
	fnTsFlushed
	fnTsFlushFailed
	fnTsSourceCanceled
	fnTsSourceCancelFailed
	fnWritableStarted
	fnWritableStartFailed
	fnAbortDone
	fnAbortFailed
	fnSinkClosed
	fnSinkCloseFailed
	fnSinkWrote
	fnSinkWriteFailed
	fnCrossRealmReadableMessage
	fnCrossRealmReadableMessageError
	fnCrossRealmWritableMessage
	fnCrossRealmWritableMessageError
	fnCrossRealmWriteResume
	fnTransferGet
	numFns
)

var fnNames = [numFns]string{
	fnReadAllRead:              "readAllRead",
	fnReadAllNext:              "readAllNext",
	fnTeePull:                  "teePull",
	fnTeeCancel:                "teeCancel",
	fnTeeReaderErrored:         "teeReaderErrored",
	fnTeeChunk:                 "teeChunk",
	fnTeeReadInto:              "teeReadInto",
	fnTeeChunkInto:             "teeChunkInto",
	fnPipeReady:                "pipeReady",
	fnPipeSourceErrored:        "pipeSourceErrored",
	fnPipeDestErrored:          "pipeDestErrored",
	fnPipeSourceClosed:         "pipeSourceClosed",
	fnPipeWrote:                "pipeWrote",
	fnPipeActionDone:           "pipeActionDone",
	fnPipeActionFailed:         "pipeActionFailed",
	fnPipeAbort:                "pipeAbort",
	fnFromPull:                 "fromPull",
	fnFromNext:                 "fromNext",
	fnFromValue:                "fromValue",
	fnFromCancel:               "fromCancel",
	fnFromReturned:             "fromReturned",
	fnIterChainNext:            "iterChainNext",
	fnIterChainReturn:          "iterChainReturn",
	fnIterReturned:             "iterReturned",
	fnResolveUndefined:         "resolveUndefined",
	fnRejectWith:               "rejectWith",
	fnReadIntoRequest:          "readIntoRequest",
	fnDefaultStarted:           "defaultStarted",
	fnDefaultStartFailed:       "defaultStartFailed",
	fnDefaultPulled:            "defaultPulled",
	fnDefaultPullFailed:        "defaultPullFailed",
	fnByteStarted:              "byteStarted",
	fnByteStartFailed:          "byteStartFailed",
	fnBytePulled:               "bytePulled",
	fnBytePullFailed:           "bytePullFailed",
	fnTsTransformFailed:        "tsTransformFailed",
	fnTsWriteAfterBackpressure: "tsWriteAfterBackpressure",
	fnTsAbortCanceled:          "tsAbortCanceled",
	fnTsAbortCancelFailed:      "tsAbortCancelFailed",
	fnTsFlushed:                "tsFlushed",
	fnTsFlushFailed:            "tsFlushFailed",
	fnTsSourceCanceled:         "tsSourceCanceled",
	fnTsSourceCancelFailed:     "tsSourceCancelFailed",
	fnWritableStarted:          "writableStarted",
	fnWritableStartFailed:      "writableStartFailed",
	fnAbortDone:                "abortDone",
	fnAbortFailed:              "abortFailed",
	fnSinkClosed:               "sinkClosed",
	fnSinkCloseFailed:          "sinkCloseFailed",
	fnSinkWrote:                "sinkWrote",
	fnSinkWriteFailed:          "sinkWriteFailed",

	fnCrossRealmReadableMessage:      "crossRealmReadableMessage",
	fnCrossRealmReadableMessageError: "crossRealmReadableMessageError",
	fnCrossRealmWritableMessage:      "crossRealmWritableMessage",
	fnCrossRealmWritableMessageError: "crossRealmWritableMessageError",
	fnCrossRealmWriteResume:          "crossRealmWriteResume",
	fnTransferGet:                    "transferGet",
}

var fnByName = func() map[string]fnID {
	ids := make(map[string]fnID, numFns)
	for id, name := range fnNames {
		if name != "" {
			ids[name] = fnID(id)
		}
	}
	return ids
}()

// fn is the runtime's host function id.
func (m *realm) fn(id fnID) js.Value { return m.fns[id] }

// defineFns makes the runtime's host functions: lent, since they keep no Value past a call (a
// stream's state is in its slots).
func (m *realm) defineFns(fns map[string]js.Func) error {
	for name, f := range fns {
		v, err := m.r.NewLentFunction(name, f)
		if err != nil {
			return err
		}
		id, ok := fnByName[name]
		if !ok {
			return fmt.Errorf("webstreams: no fnID for host function %q", name)
		}
		m.fns[id] = v
	}
	return nil
}

// class is a web streams interface, whose constructor, operations and attributes keep no Value past
// a call: webidl.NewLentClass.
func (m *realm) class(name string, length int, construct func(call js.FunctionCall) (any, error)) (*webidl.Class, error) {
	return webidl.NewLentClass(m.r, name, length, construct)
}

// rawClass is class with a raw constructor, for the interfaces a server constructs per request.
func (m *realm) rawClass(name string, length int, construct func(c js.RawCall) (any, error)) (*webidl.Class, error) {
	return webidl.NewRawClass(m.r, name, length, construct)
}

// bind is fn(id) with state ahead of its arguments.
func (m *realm) bind(id fnID, length int, state ...js.Value) (js.Value, error) {
	return m.r.Bind(m.fn(id), length, state...)
}

func (m *realm) intrinsic(path ...string) (js.Value, error) {
	v, err := m.r.Get(path[0])
	for _, p := range path[1:] {
		if err != nil {
			return js.Value{}, err
		}
		v, err = v.Get(p)
	}
	return v, err
}

// ── slots ───────────────────────────────────────────────────────────────────────────────────────

// The private slots of the interfaces' instances, and what a stream's numbers and flags are in them.
var (
	sController, sReader, sStoredError, sStream, sClosed, sRequests, sPull, sCancel, sSize js.Private
	sByobRequest, sPending, sQueue, sView, sBranch1, sBranch2, sReason1, sReason2          js.Private
	sCancelPromise, sSource, sDest, sPromise, sCurrentWrite, sError, sSignal               js.Private
	sAbortAlgorithm, sIterator, sNext, sOngoing, sWriter, sInFlightWrite, sCloseRequest    js.Private
	sInFlightClose, sAbortPromise, sAbortReason, sWriteRequests, sReady, sWrite, sClose    js.Private
	sAbort, sAbortController, sReadable, sWritable, sBackpressureChange, sTransform        js.Private
	sFlush, sFinish, sIsClosed, sPort, sPort1, sPort2, sBackpressure                       js.Private
)

func init() {
	for name, p := range map[string]*js.Private{
		"controller": &sController, "reader": &sReader, "storedError": &sStoredError, "stream": &sStream,
		"closed": &sClosed, "requests": &sRequests, "pull": &sPull, "cancel": &sCancel, "size": &sSize,
		"byobRequest": &sByobRequest, "pending": &sPending, "queue": &sQueue, "view": &sView,
		"branch1": &sBranch1, "branch2": &sBranch2, "reason1": &sReason1, "reason2": &sReason2,
		"cancelPromise": &sCancelPromise, "source": &sSource, "dest": &sDest, "promise": &sPromise,
		"currentWrite": &sCurrentWrite, "error": &sError, "signal": &sSignal, "abortAlgorithm": &sAbortAlgorithm,
		"iterator": &sIterator, "next": &sNext, "ongoing": &sOngoing, "writer": &sWriter,
		"inFlightWrite": &sInFlightWrite, "closeRequest": &sCloseRequest, "inFlightClose": &sInFlightClose,
		"abortPromise": &sAbortPromise, "abortReason": &sAbortReason, "writeRequests": &sWriteRequests,
		"ready": &sReady, "write": &sWrite, "close": &sClose, "abort": &sAbort,
		"abortController": &sAbortController, "readable": &sReadable, "writable": &sWritable,
		"backpressureChange": &sBackpressureChange, "transform": &sTransform, "flush": &sFlush, "finish": &sFinish,
		"isClosed": &sIsClosed, "port": &sPort, "transfer.port1": &sPort1, "transfer.port2": &sPort2,
		"backpressure": &sBackpressure,
	} {
		*p = js.NewPrivate("webstreams." + name)
	}
}

// The hottest slots are internal fields, at one index in every object that has them, so a read is
// an index and not a key lookup: the flags of the object's kind (state.go), its stream, controller
// and reader, a controller's queue-with-sizes, strategy and algorithm, and what a write and a read
// go through per chunk. An object gets its fields as it is made (brand),
// or all of them with the first one it is given.
const (
	fFlags = iota
	fStream
	fController
	fReader
	fQueue
	fQHead
	fQCount
	fQTotal
	fRequests // a reader's read requests
	fHWM
	fQSizes
	fSize
	fAlgorithm // a readable controller's pull, a writable one's write, a transform one's transform
	fAlgoThis  // what a controller's algorithms are called on: its source, sink or transformer
	fBackpressureChange
	fWriter // a writable stream's writer, a pipe's
	fWriteRequests
	fInFlightWrite
	fCloseRequest
	fInFlightClose
	numFields
)

// Fields a kind keeps where it has nothing of the field's own: a reader's count of the requests in
// fRequests (a reader has no queue), so asking whether a read is pending reads a number rather than
// an array's length; a writer's ready promise; a pipe's current write; a TransformStream's
// readable side; a writer's closed promise. Each is read or replaced per chunk, the closed promise
// as a writable stream closes.
const (
	fReqCount     = fQCount
	fReady        = fController
	fCurrentWrite = fQueue
	fReadable     = fReader
	fWriterClosed = fReader
)

// fieldOf is the internal field of slot k, -1 for a slot kept as a private value.
func fieldOf(k js.Private) int {
	switch k {
	case sStream:
		return fStream
	case sController:
		return fController
	case sReader:
		return fReader
	case sQueue:
		return fQueue
	case sQHead:
		return fQHead
	case sQCount:
		return fQCount
	case sQTotal:
		return fQTotal
	case sRequests:
		return fRequests
	case sHWM:
		return fHWM
	case sQSizes:
		return fQSizes
	case sSize:
		return fSize
	case sPull, sWrite, sTransform:
		return fAlgorithm
	case sBackpressureChange:
		return fBackpressureChange
	case sWriter:
		return fWriter
	case sWriteRequests:
		return fWriteRequests
	case sInFlightWrite:
		return fInFlightWrite
	case sCloseRequest:
		return fCloseRequest
	case sInFlightClose:
		return fInFlightClose
	case sReady:
		return fReady
	case sCurrentWrite:
		return fCurrentWrite
	case sReadable:
		return fReadable
	}
	return -1
}

func field(o js.Value, i int) js.Value {
	v, err := o.GetInternalField(i)
	if err != nil {
		return js.Value{}
	}
	return v
}

func setField(o js.Value, i int, v js.Value) error {
	err := o.SetInternalField(i, v)
	if err == nil || o.InternalFieldCount() != 0 {
		return err
	}
	if err := o.SetInternalFieldCount(numFields); err != nil {
		return err
	}
	return o.SetInternalField(i, v)
}

func slot(o js.Value, k js.Private) js.Value {
	v, err := o.GetPrivate(k)
	if err != nil {
		return js.Value{}
	}
	return v
}

func setSlot(o js.Value, k js.Private, v js.Value) error { return o.SetPrivate(k, v) }

// slotVal is a slot's key and the value to set it to.
type slotVal struct {
	k js.Private
	v js.Value
}

func setSlots(o js.Value, kv ...slotVal) error {
	for _, s := range kv {
		var err error
		if f := fieldOf(s.k); f >= 0 {
			err = setField(o, f, s.v)
		} else {
			err = o.SetPrivate(s.k, s.v)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (m *realm) undef() js.Value { return js.Value{} }

func (m *realm) val(x any) js.Value {
	v, err := m.r.ToValue(x)
	if err != nil {
		return js.Value{}
	}
	return v
}

// ── promises ────────────────────────────────────────────────────────────────────────────────────

func (m *realm) newPromise() (js.Value, error) { return m.r.NewPendingPromise() }

// rawOf is a raw function's result v.
func rawOf(v js.Value, err error) (js.Raw, error) { return v.Raw(), err }

func (m *realm) resolved(v js.Value) (js.Value, error) {
	p, err := m.r.NewPendingPromise()
	if err != nil {
		return js.Value{}, err
	}
	return p, m.r.ResolvePromise(p, v)
}

func (m *realm) rejected(reason js.Value) (js.Value, error) {
	p, err := m.r.NewPendingPromise()
	if err != nil {
		return js.Value{}, err
	}
	return p, m.r.RejectPromise(p, reason)
}

// rejectedWith returns a promise rejected with the value err throws, or err when it is not a throw.
func (m *realm) rejectedWith(err error) (js.Value, error) {
	v, ok := thrown(err)
	if !ok {
		return js.Value{}, err
	}
	return m.rejected(v)
}

// settled returns p for a step whose throw becomes p's rejection: a host function returning a
// promise.
func (m *realm) settled(p js.Value, err error) (js.Value, error) {
	if err != nil {
		return m.rejectedWith(err)
	}
	return p, nil
}

func (m *realm) resolve(p, v js.Value) error { return m.r.ResolvePromise(p, v) }
func (m *realm) reject(p, v js.Value) error  { return m.r.RejectPromise(p, v) }

// rejectHandled rejects p and marks it handled (the spec's "reject and set [[PromiseIsHandled]]").
// It is marked first, so the rejection is never reported to the host's rejection tracker as
// unhandled and then as handled.
func (m *realm) rejectHandled(p, v js.Value) error {
	m.r.MarkPromiseHandled(p)
	return m.r.RejectPromise(p, v)
}

// rejectedHandled is a promise rejected with reason, marked handled (rejectHandled).
func (m *realm) rejectedHandled(reason js.Value) (js.Value, error) {
	p, err := m.r.NewPendingPromise()
	if err != nil {
		return js.Value{}, err
	}
	return p, m.rejectHandled(p, reason)
}

// react is the web platform's "react to" v, made a promise as PromiseResolve makes it: fn(onFulfilled)
// runs on its fulfillment with state and then the value, fn(onRejected) likewise; fnNone does nothing
// for that outcome.
//
// The promise PromiseResolve would make of a value that is not one is the algorithm's alone: nothing
// else sees it, and reacting to one fulfilled promise runs the steps after the same microtask as
// reacting to a fresh one. An undefined value, what most algorithms return, reacts to the realm's
// promise fulfilled with undefined, and no promise is made.
func (m *realm) react(v js.Value, onFulfilled, onRejected fnID, state ...js.Value) error {
	p, err := m.promiseOf(v)
	if err != nil {
		return err
	}
	f, rj := m.handlers(onFulfilled, onRejected)
	return m.r.React(p, f, rj, state...)
}

// promiseOf is v as react reacts to it: v when it is a promise, else one fulfilled with v.
func (m *realm) promiseOf(v js.Value) (js.Value, error) {
	switch {
	case v.IsUndefined() && !m.fulfilled.IsUndefined():
		return m.fulfilled, nil
	case v.IsPromise():
		return v, nil
	}
	return m.resolved(v)
}

// handlers are the functions onFulfilled and onRejected, undefined for fnNone.
func (m *realm) handlers(onFulfilled, onRejected fnID) (f, rj js.Value) {
	if onFulfilled != fnNone {
		f = m.fn(onFulfilled)
	}
	if onRejected != fnNone {
		rj = m.fn(onRejected)
	}
	return f, rj
}

// then is react with a result: the promise settled with what fn(onFulfilled) or fn(onRejected)
// returns or throws, or as v settles for an outcome whose handler is fnNone, with no call at all.
func (m *realm) then(v js.Value, onFulfilled, onRejected fnID, state ...js.Value) (js.Value, error) {
	p, err := m.promiseOf(v)
	if err != nil {
		return js.Value{}, err
	}
	f, rj := m.handlers(onFulfilled, onRejected)
	return m.r.ThenBound(p, f, rj, state...)
}

// thrown is the JS value err throws, if it is a throw.
func thrown(err error) (js.Value, bool) {
	var ex *js.Exception
	if errors.As(err, &ex) && ex.Value().Runtime() != nil {
		return ex.Value(), true
	}
	return js.Value{}, false
}

// An algorithm of a controller is undefined, the algorithm that does nothing; a function, called on
// the controller's fAlgoThis (an underlying source's, sink's or transformer's method, or a bound host
// function, which ignores it); or the number of a Go algorithm of the stream in fAlgoThis, run
// without a call through JS.
const (
	algTSSinkWrite = iota + 1
	algTSSinkAbort
	algTSSinkClose
	algTSSourcePull
	algTSSourceCancel
	algTSIdentity
	algCrossRealmPull
	algCrossRealmCancel
	algCrossRealmWrite
	algCrossRealmClose
	algCrossRealmAbort
)

// callAlgorithm calls controller's algorithm f with args: its result, a promise or a value to react
// to, or a promise rejected with its throw.
func (m *realm) callAlgorithm(controller, f js.Value, args ...js.Value) (js.Value, error) {
	var res js.Value
	var err error
	switch {
	case f.IsUndefined():
		return js.Value{}, nil
	case f.IsNumber():
		n, _ := f.ToNumber()
		res, err = m.goAlgorithm(int(n), field(controller, fAlgoThis), args)
	default:
		res, err = f.Call(field(controller, fAlgoThis), args...)
	}
	if err != nil {
		return m.rejectedWith(err)
	}
	return res, nil
}

func (m *realm) goAlgorithm(alg int, stream js.Value, args []js.Value) (js.Value, error) {
	arg := func(i int) js.Value {
		if i < len(args) {
			return args[i]
		}
		return js.Value{}
	}
	switch alg {
	case algTSSinkWrite:
		return m.tsSinkWrite(stream, arg(0))
	case algTSSinkAbort:
		return m.tsFinish(stream, fnTsAbortCanceled, fnTsAbortCancelFailed, arg(0))
	case algTSSinkClose:
		return m.tsSinkClose(stream)
	case algTSSourcePull:
		return m.tsSourcePull(stream)
	case algTSSourceCancel:
		return m.tsFinish(stream, fnTsSourceCanceled, fnTsSourceCancelFailed, arg(0))
	case algTSIdentity:
		return js.Value{}, m.tsEnqueue(arg(1), arg(0))
	}
	return m.crossRealmAlgorithm(alg, stream, arg)
}

func (m *realm) alg(a int) js.Value { return m.r.Number(float64(a)) }

// thenUndefined is a new promise fulfilled with undefined when v fulfills, rejected as v rejects
// ("the result of reacting to v with a fulfillment step that returns undefined").
func (m *realm) thenUndefined(v js.Value) (js.Value, error) {
	p, err := m.newPromise()
	if err != nil {
		return js.Value{}, err
	}
	return p, m.react(v, fnResolveUndefined, fnRejectWith, p)
}

// push appends v to the JS array a; shift removes and returns its first element.
func (m *realm) push(a, v js.Value) error { return a.Push(v) }

func (m *realm) shift(a js.Value) (js.Value, error) { return a.Shift() }

func (m *realm) length(a js.Value) int {
	n, err := a.Length()
	if err != nil {
		return 0
	}
	return int(n)
}

func (m *realm) index(a js.Value, i int) js.Value {
	v, err := a.GetKey(m.r.Number(float64(i)))
	if err != nil {
		return js.Value{}
	}
	return v
}

// iterResult is {value, done}.
func (m *realm) iterResult(v js.Value, done bool) (js.Value, error) {
	return m.r.NewIterResult(v, done)
}

// ── errors ──────────────────────────────────────────────────────────────────────────────────────

// invalidState is node's ERR_INVALID_STATE TypeError ("Invalid state: msg") as a value.
func (m *realm) invalidState(msg string) js.Value {
	return m.coded("TypeError", "ERR_INVALID_STATE", "Invalid state: "+msg)
}

func (m *realm) invalidStateRange(msg string) js.Value {
	return m.coded("RangeError", "ERR_INVALID_STATE", "Invalid state: "+msg)
}

func (m *realm) coded(ctor, code, msg string) js.Value {
	m.errorsMade++
	v, err := webidl.CodedError(m.r, ctor, code, "%s", msg)
	if err != nil {
		return js.Value{}
	}
	return v
}

func (m *realm) throwInvalidState(msg string) error { return m.r.Throw(m.invalidState(msg)) }

func (m *realm) invalidThis(iface string) js.Value {
	return m.coded("TypeError", "ERR_INVALID_THIS", "Value of \"this\" must be of type "+iface)
}

// ── queue-with-sizes ────────────────────────────────────────────────────────────────────────────

// A controller's queue-with-sizes is in its slots: the values in the sQueue array from index sQHead
// on, up to sQCount, their sizes in the sQSizes array at the same indexes, and sQTotal their sum.
// While every size is 1 there is no sizes array.
var sQSizes, sQHead, sQCount, sQTotal = js.NewPrivate("webstreams.qSizes"), js.NewPrivate("webstreams.qHead"),
	js.NewPrivate("webstreams.qCount"), js.NewPrivate("webstreams.qTotal")

// num is the number in o's slot k, 0 for a slot not set.
func (m *realm) num(o js.Value, k js.Private) float64 {
	if f, ok := o.GetPrivateNumber(k); ok && f == f {
		return f
	}
	return 0
}

func (m *realm) setNum(o js.Value, k js.Private, f float64) error {
	return o.SetPrivate(k, m.r.Number(f))
}

// fnum is the number in o's internal field i, 0 for a field not set.
func (m *realm) fnum(o js.Value, i int) float64 {
	if f, ok := o.GetInternalFieldNumber(i); ok && f == f {
		return f
	}
	return 0
}

func (m *realm) setFNum(o js.Value, i int, f float64) error { return setField(o, i, m.r.Number(f)) }

// qReset is ResetQueue. The queue's array is made by the first enqueue.
func (m *realm) qReset(o js.Value) error {
	return setSlots(o, slotVal{sQueue, js.Value{}}, slotVal{sQSizes, js.Value{}}, slotVal{sQHead, m.r.Number(0)},
		slotVal{sQCount, m.r.Number(0)}, slotVal{sQTotal, m.r.Number(0)})
}

func (v view) qLen() int { return int(v.num(fQCount) - v.num(fQHead)) }

func (v view) qTotal() float64 { return v.num(fQTotal) }

// qEnqueue is EnqueueValueWithSize. The arrays keep the length they grew to (dequeuing clears what
// it takes): a value is stored at the count, which past the end appends it.
func (v view) qEnqueue(x js.Value, size float64) error {
	m := v.m
	if math.IsNaN(size) || size < 0 || math.IsInf(size, 1) {
		return m.r.Throw(m.coded("RangeError", "ERR_INVALID_ARG_VALUE", "The argument 'size' is invalid."))
	}
	count := v.num(fQCount)
	q := v.get(fQueue)
	if q.IsUndefined() {
		var err error
		if q, err = m.r.NewArray(); err != nil {
			return err
		}
		if err := v.set(fQueue, q); err != nil {
			return err
		}
	}
	if err := q.SetIndex(int64(count), x); err != nil {
		return err
	}
	sizes := v.get(fQSizes)
	if size != 1 && sizes.IsUndefined() {
		var err error
		if sizes, err = m.r.NewArray(); err != nil {
			return err
		}
		for i := 0; i < int(count); i++ {
			if err := sizes.SetIndex(int64(i), m.r.Number(1)); err != nil {
				return err
			}
		}
		if err := v.set(fQSizes, sizes); err != nil {
			return err
		}
	}
	if !sizes.IsUndefined() {
		if err := sizes.SetIndex(int64(count), m.r.Number(size)); err != nil {
			return err
		}
	}
	v.setNum(fQCount, count+1)
	v.setNum(fQTotal, v.num(fQTotal)+size)
	return nil
}

// qDequeue is DequeueValue.
func (v view) qDequeue() (js.Value, error) {
	a := v.get(fQueue)
	head, count := v.num(fQHead), v.num(fQCount)
	x, err := a.GetIndex(int64(head))
	if err != nil {
		return js.Value{}, err
	}
	if err := a.SetIndex(int64(head), js.Value{}); err != nil {
		return js.Value{}, err
	}
	size := 1.0
	if sizes := v.get(fQSizes); !sizes.IsUndefined() {
		s, err := sizes.GetIndex(int64(head))
		if err != nil {
			return js.Value{}, err
		}
		if size, err = s.ToNumber(); err != nil {
			return js.Value{}, err
		}
	}
	v.setNum(fQTotal, max(v.num(fQTotal)-size, 0))
	if head++; head == count {
		head = 0
		v.setNum(fQCount, 0)
	}
	v.setNum(fQHead, head)
	return x, nil
}

// qPeek is PeekQueueValue.
func (v view) qPeek() (js.Value, error) { return v.get(fQueue).GetIndex(int64(v.num(fQHead))) }

// ── strategies ──────────────────────────────────────────────────────────────────────────────────

// highWaterMark is ExtractHighWaterMark: the strategy's, else def; NaN or negative is a RangeError.
func (m *realm) highWaterMark(v js.Value, def float64) (float64, error) {
	if v.IsUndefined() {
		return def, nil
	}
	n, err := v.ToNumber()
	if err != nil {
		return 0, err
	}
	if math.IsNaN(n) || n < 0 {
		return 0, webidl.Coded(m.r, "RangeError", "ERR_INVALID_ARG_VALUE", "The property 'strategy.highWaterMark' is invalid. Received %s", webidl.Inspect(m.r, v))
	}
	return n, nil
}

// sizeOf runs a chunk through the size algorithm (undefined: every chunk is 1).
func sizeOf(size, chunk js.Value) (float64, error) {
	if size.IsUndefined() {
		return 1, nil
	}
	v, err := size.Call(js.Value{}, chunk)
	if err != nil {
		return 0, err
	}
	return v.ToNumber()
}

// ── buffers ─────────────────────────────────────────────────────────────────────────────────────

// transferBuffer is TransferArrayBuffer: a new ArrayBuffer with b's bytes, b detached.
func (m *realm) transferBuffer(b js.Value) (js.Value, error) { return m.r.TransferArrayBuffer(b) }

func (m *realm) isDetached(b js.Value) bool { return m.r.WasDetached(b) }

func (m *realm) byteLength(b js.Value) int {
	n, err := b.Get("byteLength")
	if err != nil {
		return 0
	}
	f, _ := n.ToNumber()
	return int(f)
}

func (m *realm) newView(ctor, buffer js.Value, off, n int) (js.Value, error) {
	return m.r.New(ctor, buffer, m.r.Number(float64(off)), m.r.Number(float64(n)))
}

// copyBytes copies n bytes of src from so into dst at do (CopyDataBlockBytes).
func (m *realm) copyBytes(dst js.Value, do int, src js.Value, so, n int) {
	d, ok1 := m.r.Bytes(dst)
	s, ok2 := m.r.Bytes(src)
	if ok1 && ok2 && do+n <= len(d) && so+n <= len(s) {
		copy(d[do:do+n], s[so:so+n])
	}
}

// viewParts is a view's buffer, byteOffset and byteLength: its internal slots, as node reads them
// through its primordials, or the getters for a view whose length they compute.
func (m *realm) viewParts(v js.Value) (buf js.Value, off, n int, err error) {
	if b, o, l, ok := m.r.ViewInfo(v); ok {
		return b, o, l, nil
	}
	if buf, err = v.Get("buffer"); err != nil {
		return
	}
	o, err := v.Get("byteOffset")
	if err != nil {
		return
	}
	l, err := v.Get("byteLength")
	if err != nil {
		return
	}
	fo, _ := o.ToNumber()
	fl, _ := l.ToNumber()
	return buf, int(fo), int(fl), nil
}

func (m *realm) isView(v js.Value) bool { return v.IsArrayBufferView() }

// typedArrayKind is a typed array's intrinsic constructor and element size (its
// [[TypedArrayName]]); ok is false for a DataView or anything else.
func (m *realm) typedArrayKind(v js.Value) (js.Value, int, bool) {
	name, err := m.typedArrayTag.Call(v)
	if err != nil || !name.IsString() {
		return js.Value{}, 0, false
	}
	t, ok := m.typedArrays[name.String()]
	return t.ctor, t.size, ok
}

// has is `key in o`.
func (m *realm) has(o js.Value, key string) bool {
	if !o.IsObject() {
		return false
	}
	res, err := m.reflectHas.Call(js.Value{}, o, m.val(key))
	return err == nil && res.ToBoolean()
}
