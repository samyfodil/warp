package webstreams

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// A stream is transferable, as node marks it (markTransferMode(stream, false, true)), by its brand
// (goutil.RegisterTransferable): postMessage and structuredClone take it only in the transfer list,
// and its [kTransferList], [kTransfer] and [kDeserialize] move it. The stream stays where it is,
// piped to or from a stream over a MessagePort (lib/internal/webstreams/transfer.js), and the
// receiving side gets a stream over the other port. A TransformStream goes as its readable and
// writable sides.
//
// The cross-realm source and sink are Go algorithms of an object holding the port, the controller,
// the sink's backpressure promise and whether to ref the port on the first pull or write; the port's
// message handlers are bound to it.

// BaseObject::TransferMode's kCloneable, as markTransferMode sets it.
const modeCloneable = 2

// crUnref is the cross-realm state's flag: the port is to be ref'd on the first pull or write.
const crUnref = 1

const cloneableInfo = "internal/webstreams/transfer:InternalCloneableDOMException"

// transferIntrinsics is what a transfer uses, made the first time one runs.
type transferIntrinsics struct {
	messageChannel, domException, cloneable, internalCloneable, assert js.Value
}

func init() {
	goutil.RegisterTransferable(func(o js.Value) bool {
		return o.HasPrivate(sRSFlags) || o.HasPrivate(sWSFlags) || o.HasPrivate(sTSFlags)
	})
}

func (m *realm) defineTransfer() error {
	r := m.r
	syms, err := builtin.Binding(r, "symbols")
	if err != nil {
		return err
	}
	for _, s := range []struct {
		dst  *js.Value
		name string
	}{{&m.kTransfer, "messaging_transfer_symbol"}, {&m.kTransferList, "messaging_transfer_list_symbol"},
		{&m.kDeserialize, "messaging_deserialize_symbol"}, {&m.kClone, "messaging_clone_symbol"}} {
		if *s.dst, err = syms.Get(s.name); err != nil {
			return err
		}
	}
	if m.transferMode, err = builtin.PrivateSymbol(r, "transfer_mode_private_symbol"); err != nil {
		return err
	}
	if m.noop, err = r.NewLentFunction("", func(js.FunctionCall) (js.Value, error) { return js.Value{}, nil }); err != nil {
		return err
	}
	method := func(proto js.Value, key js.Value, name string, fn js.Func) error {
		f, err := r.NewLentMethod(name, 0, fn)
		if err != nil {
			return err
		}
		return proto.DefineDataProperty(key, f, true, false, true)
	}
	transferList := func(call js.FunctionCall) (js.Value, error) {
		port1, port2, err := m.newChannel()
		if err != nil {
			return js.Value{}, err
		}
		if err := setSlots(call.This, slotVal{sPort1, port1}, slotVal{sPort2, port2}); err != nil {
			return js.Value{}, err
		}
		return r.NewArray(port2)
	}
	for _, d := range []struct {
		proto       js.Value
		transfer    js.Func
		deserialize js.Func
	}{
		{m.readableStream.Proto, func(call js.FunctionCall) (js.Value, error) { return m.transferReadable(call.This) },
			func(call js.FunctionCall) (js.Value, error) {
				return js.Value{}, m.deserializeReadable(call.This, call.Argument(0))
			}},
		{m.writableStream.Proto, func(call js.FunctionCall) (js.Value, error) { return m.transferWritable(call.This) },
			func(call js.FunctionCall) (js.Value, error) {
				return js.Value{}, m.deserializeWritable(call.This, call.Argument(0))
			}},
	} {
		if err := method(d.proto, m.kTransfer, "[kTransfer]", d.transfer); err != nil {
			return err
		}
		if err := method(d.proto, m.kTransferList, "[kTransferList]", transferList); err != nil {
			return err
		}
		if err := method(d.proto, m.kDeserialize, "[kDeserialize]", d.deserialize); err != nil {
			return err
		}
	}
	ts := m.transformStream.Proto
	if err := method(ts, m.kTransfer, "[kTransfer]", func(call js.FunctionCall) (js.Value, error) {
		return m.transferTransform(call.This)
	}); err != nil {
		return err
	}
	if err := method(ts, m.kTransferList, "[kTransferList]", func(call js.FunctionCall) (js.Value, error) {
		return r.NewArray(field(call.This, fReadable), slot(call.This, sWritable))
	}); err != nil {
		return err
	}
	if err := method(ts, m.kDeserialize, "[kDeserialize]", func(call js.FunctionCall) (js.Value, error) {
		readable, err := destructure(r, call.Argument(0), "readable", "")
		if err != nil {
			return js.Value{}, err
		}
		writable, err := call.Argument(0).Get("writable")
		if err != nil {
			return js.Value{}, err
		}
		return js.Value{}, setSlots(call.This, slotVal{sReadable, readable}, slotVal{sWritable, writable})
	}); err != nil {
		return err
	}
	return m.defineTransferred()
}

// defineTransferred makes TransferredReadableStream, TransferredWritableStream and
// TransferredTransformStream, what a deserializeInfo names: each makes a stream with nothing behind
// it yet, which its [kDeserialize] sets up, with an own constructor property as node's has.
func (m *realm) defineTransferred() error {
	r := m.r
	for _, d := range []struct {
		dst       *js.Value
		name      string
		ctor      js.Value
		newStream func() (js.Value, error)
	}{
		{&m.transferredReadable, "TransferredReadableStream", m.readableStream.Ctor, func() (js.Value, error) { return m.newReadableStream(false) }},
		{&m.transferredWritable, "TransferredWritableStream", m.writableStream.Ctor, func() (js.Value, error) {
			s, err := m.writableStream.NewInstance()
			if err != nil {
				return js.Value{}, err
			}
			return s, m.initWritableStream(s)
		}},
		{&m.transferredTransform, "TransferredTransformStream", m.transformStream.Ctor, func() (js.Value, error) {
			s, err := m.transformStream.NewInstance()
			if err != nil {
				return js.Value{}, err
			}
			return s, m.initTransformState(s)
		}},
	} {
		newStream, ctor := d.newStream, d.ctor
		f, err := r.NewLentConstructor(d.name, func(js.FunctionCall) (js.Value, error) {
			s, err := newStream()
			if err != nil {
				return js.Value{}, err
			}
			return s, s.Set("constructor", ctor)
		})
		if err != nil {
			return err
		}
		proto, err := f.Get("prototype")
		if err != nil {
			return err
		}
		if err := proto.SetKeyValue(m.kDeserialize, m.noop); err != nil {
			return err
		}
		*d.dst = f
	}
	return nil
}

// transfer is the intrinsics a transfer uses, made the first time one needs them.
func (m *realm) transfer() (*transferIntrinsics, error) {
	if m.xfer != nil {
		return m.xfer, nil
	}
	x := &transferIntrinsics{}
	err := m.r.Unscoped(func() error {
		io, err := builtin.Require(m.r, "internal/worker/io")
		if err != nil {
			return err
		}
		if x.messageChannel, err = io.Get("MessageChannel"); err != nil {
			return err
		}
		dom, err := builtin.Require(m.r, "internal/per_context/domexception")
		if err != nil {
			return err
		}
		if x.domException, err = dom.Get("DOMException"); err != nil {
			return err
		}
		return m.defineCloneableDOMException(x)
	})
	if err != nil {
		return nil, err
	}
	m.xfer = x
	return x, nil
}

// defineCloneableDOMException makes CloneableDOMException, the DOMException a transferred stream's
// port carries an error it could not clone as (node's own DOMException is not cloneable), and
// InternalCloneableDOMException, its deserializeInfo's constructor. That constructor's prototype has
// no [kDeserialize], so the error does not deserialize: the port receiving it gets a messageerror, as
// in node.
func (m *realm) defineCloneableDOMException(x *transferIntrinsics) error {
	r := m.r
	ctor, err := r.NewLentConstructor("CloneableDOMException", func(call js.FunctionCall) (js.Value, error) {
		if call.NewTarget.IsUndefined() {
			return js.Value{}, r.ThrowTypeError("Class constructor CloneableDOMException cannot be invoked without 'new'")
		}
		e, err := r.Construct(x.domException, call.NewTarget, call.Argument(0), call.Argument(1))
		if err != nil {
			return js.Value{}, err
		}
		if err := e.SetKeyValue(m.transferMode, r.Number(modeCloneable)); err != nil {
			return js.Value{}, err
		}
		data, err := m.exceptionData(e)
		if err != nil {
			return js.Value{}, err
		}
		deserialize, err := e.GetKey(m.kDeserialize)
		if err != nil {
			return js.Value{}, err
		}
		if _, err := deserialize.Call(e, data); err != nil {
			return js.Value{}, err
		}
		return e, nil
	})
	if err != nil {
		return err
	}
	if err := ctor.DefineDataProperty("length", r.Number(2), false, false, true); err != nil {
		return err
	}
	if err := ctor.SetPrototype(x.domException); err != nil {
		return err
	}
	proto, err := ctor.Get("prototype")
	if err != nil {
		return err
	}
	domProto, err := x.domException.Get("prototype")
	if err != nil {
		return err
	}
	if err := proto.SetPrototype(domProto); err != nil {
		return err
	}
	clone, err := r.NewLentMethod("[kClone]", 0, func(call js.FunctionCall) (js.Value, error) {
		data, err := m.exceptionData(call.This)
		if err != nil {
			return js.Value{}, err
		}
		return m.transferResult(data, cloneableInfo)
	})
	if err != nil {
		return err
	}
	if err := proto.DefineDataProperty(m.kClone, clone, true, false, true); err != nil {
		return err
	}
	deserialize, err := r.NewLentMethod("[kDeserialize]", 1, func(call js.FunctionCall) (js.Value, error) {
		data := call.Argument(0)
		if data.IsNullish() {
			return js.Value{}, r.ThrowTypeError("Cannot destructure '%s' as it is %s.", nullish(data), nullish(data))
		}
		for _, k := range []string{"message", "name", "code"} {
			v, err := data.Get(k)
			if err != nil {
				return js.Value{}, err
			}
			get, err := m.bind(fnTransferGet, 0, v)
			if err != nil {
				return js.Value{}, err
			}
			if err := get.DefineDataProperty("name", m.val("get"), false, false, true); err != nil {
				return js.Value{}, err
			}
			if err := call.This.DefineAccessorProperty(k, get, js.Value{}, true, true); err != nil {
				return js.Value{}, err
			}
		}
		return js.Value{}, nil
	})
	if err != nil {
		return err
	}
	if err := proto.DefineDataProperty(m.kDeserialize, deserialize, true, false, true); err != nil {
		return err
	}
	internal, err := r.NewLentConstructor("InternalCloneableDOMException", func(js.FunctionCall) (js.Value, error) {
		return r.Construct(ctor, x.domException)
	})
	if err != nil {
		return err
	}
	if err := internal.DefineDataProperty("length", r.Number(0), false, false, true); err != nil {
		return err
	}
	if err := internal.SetKeyValue(m.kDeserialize, m.noop); err != nil {
		return err
	}
	x.cloneable, x.internalCloneable = ctor, internal
	return nil
}

// exceptionData is { message, name, code } of e.
func (m *realm) exceptionData(e js.Value) (js.Value, error) {
	data, err := m.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	for _, k := range []string{"message", "name", "code"} {
		v, err := e.Get(k)
		if err != nil {
			return js.Value{}, err
		}
		if err := data.Set(k, v); err != nil {
			return js.Value{}, err
		}
	}
	return data, nil
}

// transferResult is what [kTransfer] and [kClone] return: { data, deserializeInfo }.
func (m *realm) transferResult(data js.Value, info string) (js.Value, error) {
	o, err := m.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := o.Set("data", data); err != nil {
		return js.Value{}, err
	}
	return o, o.Set("deserializeInfo", info)
}

// portData is { port }.
func (m *realm) portData(port js.Value) (js.Value, error) {
	o, err := m.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	return o, o.Set("port", port)
}

// destructure is const { key } = v, v named src in the error, or by its value when src is "" (a
// parameter's pattern).
func destructure(r *js.Runtime, v js.Value, key, src string) (js.Value, error) {
	if v.IsNullish() {
		if src == "" {
			src = nullish(v)
		}
		return js.Value{}, r.ThrowTypeError("Cannot destructure property '%s' of '%s' as it is %s.", key, src, nullish(v))
	}
	return v.Get(key)
}

func nullish(v js.Value) string {
	if v.IsNull() {
		return "null"
	}
	return "undefined"
}

func (m *realm) newChannel() (port1, port2 js.Value, err error) {
	x, err := m.transfer()
	if err != nil {
		return js.Value{}, js.Value{}, err
	}
	ch, err := m.r.New(x.messageChannel)
	if err != nil {
		return js.Value{}, js.Value{}, err
	}
	if port1, err = ch.Get("port1"); err != nil {
		return js.Value{}, js.Value{}, err
	}
	port2, err = ch.Get("port2")
	return port1, port2, err
}

// dataCloneError throws new DOMException(msg, 'DataCloneError').
func (m *realm) dataCloneError(msg string) error {
	x, err := m.transfer()
	if err != nil {
		return err
	}
	e, err := m.r.New(x.domException, m.val(msg), m.val("DataCloneError"))
	if err != nil {
		return err
	}
	return m.r.Throw(e)
}

// dropTransferPorts is a locked stream's [kTransfer] letting go of the ports [kTransferList] made.
func (m *realm) dropTransferPorts(stream js.Value) error {
	if port1 := slot(stream, sPort1); !port1.IsNullish() {
		if err := m.portCall(port1, "close"); err != nil {
			return err
		}
	}
	return setSlots(stream, slotVal{sPort1, js.Value{}}, slotVal{sPort2, js.Value{}})
}

func (m *realm) transferReadable(this js.Value) (js.Value, error) {
	if !m.isReadableStream(this) {
		return js.Value{}, m.r.Throw(m.invalidThis("ReadableStream"))
	}
	if m.isLocked(this) {
		if err := m.dropTransferPorts(this); err != nil {
			return js.Value{}, err
		}
		return js.Value{}, m.dataCloneError("Cannot transfer a locked ReadableStream")
	}
	writable, err := m.crossRealmWritable(slot(this, sPort1), false)
	if err != nil {
		return js.Value{}, err
	}
	p, err := m.pipeTo(this, writable, false, false, false, js.Value{})
	if err != nil {
		return js.Value{}, err
	}
	m.r.MarkPromiseHandled(p)
	data, err := m.portData(slot(this, sPort2))
	if err != nil {
		return js.Value{}, err
	}
	return m.transferResult(data, "internal/webstreams/readablestream:TransferredReadableStream")
}

func (m *realm) transferWritable(this js.Value) (js.Value, error) {
	if !m.isWritableStream(this) {
		return js.Value{}, m.r.Throw(m.invalidThis("WritableStream"))
	}
	if m.isWritableLocked(this) {
		if err := m.dropTransferPorts(this); err != nil {
			return js.Value{}, err
		}
		return js.Value{}, m.dataCloneError("Cannot transfer a locked WritableStream")
	}
	readable, err := m.crossRealmReadable(slot(this, sPort1), false, 1)
	if err != nil {
		return js.Value{}, err
	}
	p, err := m.pipeTo(readable, this, false, false, false, js.Value{})
	if err != nil {
		return js.Value{}, err
	}
	m.r.MarkPromiseHandled(p)
	data, err := m.portData(slot(this, sPort2))
	if err != nil {
		return js.Value{}, err
	}
	return m.transferResult(data, "internal/webstreams/writablestream:TransferredWritableStream")
}

func (m *realm) transferTransform(this js.Value) (js.Value, error) {
	if !this.HasPrivate(sTSFlags) {
		return js.Value{}, m.r.Throw(m.invalidThis("TransformStream"))
	}
	readable, writable := field(this, fReadable), slot(this, sWritable)
	if m.isLocked(readable) {
		return js.Value{}, m.dataCloneError("Cannot transfer a locked ReadableStream")
	}
	if m.isWritableLocked(writable) {
		return js.Value{}, m.dataCloneError("Cannot transfer a locked WritableStream")
	}
	data, err := m.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := data.Set("readable", readable); err != nil {
		return js.Value{}, err
	}
	if err := data.Set("writable", writable); err != nil {
		return js.Value{}, err
	}
	return m.transferResult(data, "internal/webstreams/transformstream:TransferredTransformStream")
}

// deserializeReadable sets up a transferred ReadableStream over its port: a default controller with
// a high-water mark of 0.
func (m *realm) deserializeReadable(this, data js.Value) error {
	port, err := destructure(m.r, data, "port", "")
	if err != nil {
		return err
	}
	return m.setupCrossRealmReadable(this, port, true, 0)
}

// deserializeWritable sets up a transferred WritableStream over its port, with a high-water mark of 1.
func (m *realm) deserializeWritable(this, data js.Value) error {
	port, err := destructure(m.r, data, "port", "")
	if err != nil {
		return err
	}
	return m.setupCrossRealmWritable(this, port, true)
}

// crossRealmState is the state of a CrossRealmTransformReadableSource or WritableSink over port; with
// unref, the port is ref'd at the first pull or write. Setting its handlers starts the port, and it
// is unref'd.
func (m *realm) crossRealmState(port js.Value, unref bool, onMessage, onMessageError fnID) (js.Value, error) {
	state, err := m.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	flags := 0
	if unref {
		flags = crUnref
	}
	if err := setSlots(state, slotVal{sPort, port}); err != nil {
		return js.Value{}, err
	}
	if err := setField(state, fFlags, m.r.Number(float64(flags))); err != nil {
		return js.Value{}, err
	}
	msg, err := m.bind(onMessage, 1, state)
	if err != nil {
		return js.Value{}, err
	}
	if err := port.Set("onmessage", msg); err != nil {
		return js.Value{}, err
	}
	msgErr, err := m.bind(onMessageError, 0, state)
	if err != nil {
		return js.Value{}, err
	}
	if err := port.Set("onmessageerror", msgErr); err != nil {
		return js.Value{}, err
	}
	return state, m.portCall(port, "unref")
}

// crossRealmReadable is new ReadableStream(new CrossRealmTransformReadableSource(port, unref)).
func (m *realm) crossRealmReadable(port js.Value, unref bool, hwm float64) (js.Value, error) {
	stream, err := m.newReadableStream(false)
	if err != nil {
		return js.Value{}, err
	}
	return stream, m.setupCrossRealmReadable(stream, port, unref, hwm)
}

func (m *realm) setupCrossRealmReadable(stream, port js.Value, unref bool, hwm float64) error {
	state, err := m.crossRealmState(port, unref, fnCrossRealmReadableMessage, fnCrossRealmReadableMessageError)
	if err != nil {
		return err
	}
	controller, err := m.defaultController.NewInstance()
	if err != nil {
		return err
	}
	return m.setupDefaultController(stream, controller, func() (js.Value, error) {
		return js.Value{}, setField(state, fController, controller)
	}, m.alg(algCrossRealmPull), m.alg(algCrossRealmCancel), state, hwm, js.Value{})
}

// crossRealmWritable is new WritableStream(new CrossRealmTransformWritableSink(port, unref)).
func (m *realm) crossRealmWritable(port js.Value, unref bool) (js.Value, error) {
	stream, err := m.writableStream.NewInstance()
	if err != nil {
		return js.Value{}, err
	}
	if err := m.initWritableStream(stream); err != nil {
		return js.Value{}, err
	}
	return stream, m.setupCrossRealmWritable(stream, port, unref)
}

func (m *realm) setupCrossRealmWritable(stream, port js.Value, unref bool) error {
	bp, err := m.newPromise()
	if err != nil {
		return err
	}
	state, err := m.crossRealmState(port, unref, fnCrossRealmWritableMessage, fnCrossRealmWritableMessageError)
	if err != nil {
		return err
	}
	if err := setSlot(state, sBackpressure, bp); err != nil {
		return err
	}
	controller, err := m.writableController.NewInstance()
	if err != nil {
		return err
	}
	return m.setupWritableController(stream, controller, func() (js.Value, error) {
		return js.Value{}, setField(state, fController, controller)
	}, m.alg(algCrossRealmWrite), m.alg(algCrossRealmClose), m.alg(algCrossRealmAbort), state, 1, js.Value{})
}

// post is port.postMessage({ type, value }), without value when it is not given.
func (m *realm) post(port js.Value, typ string, value ...js.Value) error {
	msg, err := m.r.NewObject()
	if err != nil {
		return err
	}
	if err := msg.Set("type", typ); err != nil {
		return err
	}
	if len(value) > 0 {
		if err := msg.Set("value", value[0]); err != nil {
			return err
		}
	}
	return m.portCall(port, "postMessage", msg)
}

func (m *realm) portCall(port js.Value, method string, args ...js.Value) error {
	f, err := port.Get(method)
	if err != nil {
		return err
	}
	_, err = f.Call(port, args...)
	return err
}

// refOnFirstUse is the source's pull and the sink's write ref'ing an unref'd port.
func (m *realm) refOnFirstUse(state js.Value) error {
	v := m.view(state)
	if v.flags()&crUnref == 0 {
		return nil
	}
	v.setFlags(v.flags() &^ crUnref)
	return m.portCall(slot(state, sPort), "ref")
}

// postFailed is what the source and sink do when posting err's value failed: a DOMException becomes
// a CloneableDOMException, which is posted as the error. It returns the error to throw.
func (m *realm) postFailed(port js.Value, err error) (js.Value, error) {
	e, ok := thrown(err)
	if !ok {
		return js.Value{}, err
	}
	x, err := m.transfer()
	if err != nil {
		return js.Value{}, err
	}
	if is, err := m.r.InstanceOf(e, x.domException); err != nil {
		return js.Value{}, err
	} else if is {
		msg, err := e.Get("message")
		if err != nil {
			return js.Value{}, err
		}
		name, err := e.Get("name")
		if err != nil {
			return js.Value{}, err
		}
		if e, err = m.r.New(x.cloneable, msg, name); err != nil {
			return js.Value{}, err
		}
	}
	return e, m.post(port, "error", e)
}

// crossRealmError is the source's cancel and the sink's abort: the reason posted as the error, or
// the error posting it threw, and the port closed.
func (m *realm) crossRealmError(state, reason js.Value) error {
	port := slot(state, sPort)
	err := m.post(port, "error", reason)
	if err != nil {
		e, perr := m.postFailed(port, err)
		if perr != nil {
			err = perr
		} else {
			err = m.r.Throw(e)
		}
	}
	if cerr := m.portCall(port, "close"); cerr != nil {
		return cerr
	}
	return err
}

// crossRealmWrite is the sink's write: once the other side has pulled, the chunk is posted.
func (m *realm) crossRealmWrite(state, chunk js.Value) (js.Value, error) {
	if err := m.refOnFirstUse(state); err != nil {
		return js.Value{}, err
	}
	bp := slot(state, sBackpressure)
	if bp.IsUndefined() {
		bp = m.fulfilled
		if err := setSlot(state, sBackpressure, bp); err != nil {
			return js.Value{}, err
		}
	}
	return m.then(bp, fnCrossRealmWriteResume, fnNone, state, chunk)
}

// relieve is the sink's backpressure promise resolved and dropped.
func (m *realm) relieve(state js.Value) error {
	bp := slot(state, sBackpressure)
	if bp.IsUndefined() {
		return nil
	}
	if err := m.resolve(bp, js.Value{}); err != nil {
		return err
	}
	return setSlot(state, sBackpressure, js.Value{})
}

// internalAssert is node's assert(false) from internal/assert.
func (m *realm) internalAssert() error {
	x, err := m.transfer()
	if err != nil {
		return err
	}
	if x.assert.IsUndefined() {
		if err := m.r.Unscoped(func() error {
			var err error
			x.assert, err = builtin.Require(m.r, "internal/assert")
			return err
		}); err != nil {
			return err
		}
	}
	_, err = x.assert.Call(js.Value{}, m.r.Bool(false))
	return err
}

func (m *realm) transferFns() map[string]js.Func {
	r := m.r
	return map[string]js.Func{
		// crossRealmReadableMessage(state, event) is the readable side's port.onmessage.
		"crossRealmReadableMessage": func(call js.FunctionCall) (js.Value, error) {
			state := call.Argument(0)
			data, err := destructure(r, call.Argument(1), "data", "")
			if err != nil {
				return js.Value{}, err
			}
			typ, err := destructure(r, data, "type", "data")
			if err != nil {
				return js.Value{}, err
			}
			value, err := data.Get("value")
			if err != nil {
				return js.Value{}, err
			}
			controller, port := field(state, fController), slot(state, sPort)
			if !typ.IsString() {
				return js.Value{}, nil
			}
			switch typ.String() {
			case "chunk":
				return js.Value{}, m.defaultEnqueue(controller, value)
			case "close":
				if err := m.defaultClose(controller); err != nil {
					return js.Value{}, err
				}
				return js.Value{}, m.portCall(port, "close")
			case "error":
				if err := m.defaultError(controller, value); err != nil {
					return js.Value{}, err
				}
				return js.Value{}, m.portCall(port, "close")
			}
			return js.Value{}, nil
		},
		// crossRealmReadableMessageError(state) is its port.onmessageerror.
		"crossRealmReadableMessageError": func(call js.FunctionCall) (js.Value, error) {
			state := call.Argument(0)
			port := slot(state, sPort)
			e, err := m.cloneableError()
			if err != nil {
				return js.Value{}, err
			}
			if err := m.post(port, "error", e); err != nil {
				return js.Value{}, err
			}
			if err := m.defaultError(field(state, fController), e); err != nil {
				return js.Value{}, err
			}
			return js.Value{}, m.portCall(port, "close")
		},
		// crossRealmWritableMessage(state, event) is the writable side's port.onmessage.
		"crossRealmWritableMessage": func(call js.FunctionCall) (js.Value, error) {
			state := call.Argument(0)
			data, err := destructure(r, call.Argument(1), "data", "")
			if err != nil {
				return js.Value{}, err
			}
			if !data.IsNull() && (!data.IsObject() || data.IsFunction()) {
				return js.Value{}, m.internalAssert()
			}
			var typ, value js.Value
			if data.IsObject() {
				if typ, err = data.Get("type"); err != nil {
					return js.Value{}, err
				}
				if value, err = data.Get("value"); err != nil {
					return js.Value{}, err
				}
			}
			if !typ.IsString() {
				return js.Value{}, m.internalAssert()
			}
			switch typ.String() {
			case "pull":
				return js.Value{}, m.relieve(state)
			case "error":
				if err := m.writableErrorIfNeeded(field(state, fController), value); err != nil {
					return js.Value{}, err
				}
				return js.Value{}, m.relieve(state)
			}
			return js.Value{}, nil
		},
		// crossRealmWritableMessageError(state) is its port.onmessageerror.
		"crossRealmWritableMessageError": func(call js.FunctionCall) (js.Value, error) {
			state := call.Argument(0)
			port := slot(state, sPort)
			e, err := m.cloneableError()
			if err != nil {
				return js.Value{}, err
			}
			if err := m.post(port, "error", e); err != nil {
				return js.Value{}, err
			}
			if err := m.writableErrorIfNeeded(field(state, fController), e); err != nil {
				return js.Value{}, err
			}
			return js.Value{}, m.portCall(port, "close")
		},
		// crossRealmWriteResume(state, chunk) is the sink's write once the other side pulled: a new
		// backpressure promise, and the chunk posted. A chunk that does not clone is posted as the
		// error, the port closed, and the write fails.
		"crossRealmWriteResume": func(call js.FunctionCall) (js.Value, error) {
			state, chunk := call.Argument(0), call.Argument(1)
			bp, err := m.newPromise()
			if err != nil {
				return js.Value{}, err
			}
			if err := setSlot(state, sBackpressure, bp); err != nil {
				return js.Value{}, err
			}
			port := slot(state, sPort)
			if err := m.post(port, "chunk", chunk); err != nil {
				e, err := m.postFailed(port, err)
				if err != nil {
					return js.Value{}, err
				}
				if err := m.portCall(port, "close"); err != nil {
					return js.Value{}, err
				}
				return js.Value{}, r.Throw(e)
			}
			return js.Value{}, nil
		},
		// transferGet(value) is a CloneableDOMException's message, name or code getter.
		"transferGet": func(call js.FunctionCall) (js.Value, error) { return call.Argument(0), nil },
	}
}

// cloneableError is new CloneableDOMException('Internal transferred ReadableStream error',
// 'DataCloneError'), what a side sends and errors with when a message to it does not deserialize.
func (m *realm) cloneableError() (js.Value, error) {
	x, err := m.transfer()
	if err != nil {
		return js.Value{}, err
	}
	return m.r.New(x.cloneable, m.val("Internal transferred ReadableStream error"), m.val("DataCloneError"))
}

// crossRealmAlgorithm runs the cross-realm source's or sink's algorithm alg on its state.
func (m *realm) crossRealmAlgorithm(alg int, state js.Value, arg func(int) js.Value) (js.Value, error) {
	switch alg {
	case algCrossRealmPull:
		if err := m.refOnFirstUse(state); err != nil {
			return js.Value{}, err
		}
		return js.Value{}, m.post(slot(state, sPort), "pull")
	case algCrossRealmCancel, algCrossRealmAbort:
		return js.Value{}, m.crossRealmError(state, arg(0))
	case algCrossRealmWrite:
		return m.crossRealmWrite(state, arg(0))
	case algCrossRealmClose:
		port := slot(state, sPort)
		if err := m.post(port, "close"); err != nil {
			return js.Value{}, err
		}
		return js.Value{}, m.portCall(port, "close")
	}
	return js.Value{}, nil
}

// transferExport is what internal/webstreams/transfer and the streams' modules export for a
// transfer.
func (m *realm) transferExport(name string) (js.Value, bool, error) {
	switch name {
	case "TransferredReadableStream":
		return m.transferredReadable, true, nil
	case "TransferredWritableStream":
		return m.transferredWritable, true, nil
	case "TransferredTransformStream":
		return m.transferredTransform, true, nil
	case "CloneableDOMException", "InternalCloneableDOMException":
		x, err := m.transfer()
		if err != nil {
			return js.Value{}, true, err
		}
		if name == "CloneableDOMException" {
			return x.cloneable, true, nil
		}
		return x.internalCloneable, true, nil
	}
	return js.Value{}, false, nil
}
