package worker

import (
	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/agen"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/require"
	"github.com/samyfodil/warp/nodejs/util"
)

// node 23.11.1's lib/internal/worker/messaging.js in Go: postMessageToThread and the ports its
// messages travel. The main thread keeps a port to every thread (threadsPorts); a message from a
// thread to another goes through the main thread's, and its receiver answers through the message's
// shared memory: the result, then the status word the sender's Atomics.waitAsync waits on.
// Its functions run in node's frames.

func init() { builtin.RegisterInternal("internal/worker/messaging", loadMessaging) }

const (
	msgRegister   = "registerMainThreadPort"
	msgUnregister = "unregisterMainThreadPort"
	msgSend       = "sendMessageToWorker"
	msgReceive    = "receiveMessageFromWorker"
)

// The shared memory of a message: its status word, set when answered, and its result.
const (
	sharedData          = 2 * 4
	statusIndex         = 0
	resultIndex         = 1
	resultDelivered     = 0
	resultNoListeners   = 1
	resultListenerError = 2
)

var (
	registerLit   = goutil.NewLiteral("type", "threadId", "port")
	unregisterLit = goutil.NewLiteral("type", "threadId")
	sendLit       = goutil.NewLiteral("type", "source", "destination", "value", "memory", "transferList")
	receiveLit    = goutil.NewLiteral("type", "source", "destination", "value", "memory")
)

// messagingMod is internal/worker/messaging in a Runtime.
type messagingMod struct {
	r    *js.Runtime
	l    *goutil.Lib
	f    *goutil.Frames
	main bool
	id   float64

	threadsPorts   map[float64]js.Value
	mainThreadPort js.Value
	agen           *agen.Machines
	pmKind         int // postMessageToThread's machines

	fromThread, fromMain, post                                  js.Value
	process, channel, sab, int32Array, store, notify, waitAsync js.Value
}

type messagingKey struct{}

func loadMessaging(r *js.Runtime, module js.Value) error {
	prims, err := builtin.Primordials(r)
	if err != nil {
		return err
	}
	m := &messagingMod{r: r, l: goutil.NewLib(r), f: goutil.NewFrames(r, "node:internal/worker/messaging"), threadsPorts: map[float64]js.Value{}}
	for _, p := range []struct {
		dst  *js.Value
		name string
	}{{&m.notify, "AtomicsNotify"}, {&m.store, "AtomicsStore"}, {&m.waitAsync, "AtomicsWaitAsync"}, {&m.int32Array, "Int32Array"}} {
		v, err := prims.Get(p.name)
		if err := keep(p.dst, v, err); err != nil {
			return err
		}
	}
	global, err := r.GlobalObject()
	if err != nil {
		return err
	}
	sab, err := global.Get("SharedArrayBuffer")
	if err := keep(&m.sab, sab, err); err != nil {
		return err
	}
	if t, ok := r.Data(infoKey{}).(*thread); ok {
		m.id = float64(t.id)
	} else {
		m.main = true
	}
	if _, err := builtin.Require(r, "internal/errors"); err != nil {
		return err
	}
	channel, err := exported(r, "internal/worker/io", "MessageChannel")
	if err := keep(&m.channel, channel, err); err != nil {
		return err
	}
	if _, err := builtin.Require(r, "internal/validators"); err != nil {
		return err
	}
	process, err := require.Require(r, "process")
	if err := keep(&m.process, process, err); err != nil {
		return err
	}
	fromThread, err := m.l.Function("handleMessageFromThread", 1, m.handleFromThread)
	if err := keep(&m.fromThread, fromThread, err); err != nil {
		return err
	}
	fromMain, err := m.l.Function("handleMessageFromMainThread", 1, m.handleFromMain)
	if err := keep(&m.fromMain, fromMain, err); err != nil {
		return err
	}
	post, err := goutil.AsyncFunction(r, "postMessageToThread", 4, m.postMessageToThread)
	if err := keep(&m.post, post, err); err != nil {
		return err
	}
	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	for _, e := range []struct {
		name   string
		length int
		fn     js.Func
	}{{"createMainThreadPort", 1, m.createMainThreadPort}, {"destroyMainThreadPort", 1, m.destroyMainThreadPort},
		{"setupMainThreadPort", 1, m.setupMainThreadPort}} {
		fn, err := m.l.Function(e.name, e.length, e.fn)
		if err != nil {
			return err
		}
		if err := m.l.Define(exports, e.name, fn); err != nil {
			return err
		}
	}
	if err := m.l.Define(exports, "postMessageToThread", m.post); err != nil {
		return err
	}
	r.SetData(messagingKey{}, m)
	return module.Set("exports", exports)
}

// messagingOf is r's internal/worker/messaging, loaded first when r has not loaded it.
func messagingOf(r *js.Runtime) (*messagingMod, error) {
	if m, ok := r.Data(messagingKey{}).(*messagingMod); ok {
		return m, nil
	}
	if _, err := builtin.Require(r, "internal/worker/messaging"); err != nil {
		return nil, err
	}
	return r.Data(messagingKey{}).(*messagingMod), nil
}

// threadKey is a threadId as a key of threadsPorts, a SafeMap: false for anything but a number,
// which no key equals.
func threadKey(v js.Value) (float64, bool) {
	if !v.IsNumber() {
		return 0, false
	}
	f, _ := v.ToNumber()
	return f, true
}

// isString reports whether v is the string s.
func isString(v js.Value, s string) bool { return v.IsString() && v.String() == s }

// in runs body as the function name of messaging.js, called at line:col.
func (m *messagingMod) in(name string, line, col int, callee js.Value, body func(x *goutil.Run)) error {
	_, err := m.l.In(m.f, name, line, col, js.Value{}, callee, func(x *goutil.Run) js.Value {
		body(x)
		return js.Value{}
	})
	return err
}

// throw throws `new codes[code]()` at line:col.
func (m *messagingMod) throw(x *goutil.Run, line, col int, code string) {
	e := x.Do(line, col, func() (js.Value, error) { return nerrors.New(m.r, "", code) })
	if x.Err == nil {
		x.Fail(m.r.Throw(e))
	}
}

// answer stores response as memory's result and sets and notifies its status word.
func (m *messagingMod) answer(x *goutil.Run, line, statusCol, callCol int, memory js.Value, response int) {
	status := x.Construct(line, statusCol, m.int32Array, memory)
	undef := js.Value{}
	x.Call(line+1, callCol, m.store, undef, "AtomicsStore", status, x.Number(resultIndex), x.Number(float64(response)))
	x.Call(line+2, callCol, m.store, undef, "AtomicsStore", status, x.Number(statusIndex), x.Number(1))
	x.Call(line+3, callCol, m.notify, undef, "AtomicsNotify", status, x.Number(statusIndex), x.Number(1))
}

// handleFromThread is handleMessageFromThread(message), the main thread's listener on each
// thread's port.
func (m *messagingMod) handleFromThread(c js.FunctionCall) (js.Value, error) {
	return js.Value{}, m.fromThreadMsg(c.Argument(0))
}

func (m *messagingMod) fromThreadMsg(message js.Value) error {
	return m.in("handleMessageFromThread", 60, 19, m.fromThread, func(x *goutil.Run) {
		switch typ := x.Get(60, 19, message, "type"); {
		case isString(typ, msgRegister):
			threadID, port := x.Get(63, 17, message, "threadId"), x.Get(63, 27, message, "port")
			if x.Err != nil {
				return
			}
			if k, ok := threadKey(threadID); ok {
				m.threadsPorts[k] = port.Keep()
			}
			x.Invoke(72, 14, port, "on", "port.on", x.Str("message"), m.fromThread)
			x.Invoke(75, 14, port, "unref", "port.unref")
		case isString(typ, msgUnregister):
			threadID := x.Get(80, 32, message, "threadId")
			if x.Err != nil {
				return
			}
			k, ok := threadKey(threadID)
			port := m.threadsPorts[k]
			if !ok {
				port = js.Value{}
			}
			x.Invoke(80, 42, port, "close", "threadsPorts.get(...).close")
			if x.Err == nil && ok {
				delete(m.threadsPorts, k)
			}
		case isString(typ, msgSend):
			source, destination := x.Get(86, 17, message, "source"), x.Get(86, 25, message, "destination")
			value, transferList := x.Get(86, 38, message, "value"), x.Get(86, 45, message, "transferList")
			memory := x.Get(86, 59, message, "memory")
			x.Do(87, 9, func() (js.Value, error) {
				return js.Value{}, m.sendToWorker(source, destination, value, transferList, memory)
			})
		}
	})
}

// handleFromMain is handleMessageFromMainThread(message), a thread's listener on its port to the
// main thread.
func (m *messagingMod) handleFromMain(c js.FunctionCall) (js.Value, error) {
	message := c.Argument(0)
	return js.Value{}, m.in("handleMessageFromMainThread", 94, 19, m.fromMain, func(x *goutil.Run) {
		if typ := x.Get(94, 19, message, "type"); isString(typ, msgReceive) {
			source, value := x.Get(96, 40, message, "source"), x.Get(96, 56, message, "value")
			memory := x.Get(96, 71, message, "memory")
			x.Do(96, 7, func() (js.Value, error) { return js.Value{}, m.receiveFromWorker(source, value, memory) })
		}
	})
}

// sendToWorker is sendMessageToWorker: the main thread's own message, or one for a thread's port,
// answered with no listeners when there is none.
func (m *messagingMod) sendToWorker(source, destination, value, transferList, memory js.Value) error {
	return m.in("sendMessageToWorker", 103, 3, js.Value{}, func(x *goutil.Run) {
		k, ok := threadKey(destination)
		if ok && k == 0 {
			x.Do(104, 5, func() (js.Value, error) { return js.Value{}, m.receiveFromWorker(source, value, memory) })
			return
		}
		port, found := m.threadsPorts[k]
		if !ok || !found {
			m.answer(x, 112, 20, 5, memory, resultNoListeners)
			return
		}
		msg := x.New(receiveLit, x.Str(msgReceive), source, destination, value, memory)
		x.Invoke(119, 8, port, "postMessage", "port.postMessage", msg, transferList)
	})
}

// receiveFromWorker is receiveMessageFromWorker: process's workerMessage event, its result
// answered.
func (m *messagingMod) receiveFromWorker(source, value, memory js.Value) error {
	return m.in("receiveMessageFromWorker", 132, 3, js.Value{}, func(x *goutil.Run) {
		response := resultNoListeners
		x.At(135, 17)
		handled, err := m.l.Invoke(m.process, "emit", "process.emit", x.Str("workerMessage"), value, source)
		switch _, thrown := goutil.Thrown(err); {
		case err == nil && handled.ToBoolean():
			response = resultDelivered
		case thrown:
			response = resultListenerError
		case err != nil:
			x.Fail(err)
			return
		}
		m.answer(x, 143, 18, 3, memory, response)
	})
}

// createMainThreadPort(threadId) is the port a new thread's messages to the main thread go
// through, the other end registered with the main thread's.
func (m *messagingMod) createMainThreadPort(c js.FunctionCall) (js.Value, error) {
	threadID := c.Argument(0)
	var toThread js.Value
	err := m.in("createMainThreadPort", 154, 7, js.Value{}, func(x *goutil.Run) {
		channel := x.Construct(154, 7, m.channel)
		toMain := x.Get(152, 11, channel, "port1")
		toThread = x.Get(153, 11, channel, "port2")
		msg := x.New(registerLit, x.Str(msgRegister), threadID, toMain)
		if m.main {
			x.Do(163, 5, func() (js.Value, error) { return js.Value{}, m.fromThreadMsg(msg) })
			return
		}
		x.Invoke(165, 20, m.mainThreadPort, "postMessage", "mainThreadPort.postMessage", msg, x.Array(toMain))
	})
	return toThread, err
}

// destroyMainThreadPort(threadId) unregisters the thread's port with the main thread's.
func (m *messagingMod) destroyMainThreadPort(c js.FunctionCall) (js.Value, error) {
	threadID := c.Argument(0)
	return js.Value{}, m.in("destroyMainThreadPort", 172, 3, js.Value{}, func(x *goutil.Run) {
		msg := x.New(unregisterLit, x.Str(msgUnregister), threadID)
		if m.main {
			x.Do(178, 5, func() (js.Value, error) { return js.Value{}, m.fromThreadMsg(msg) })
			return
		}
		x.Invoke(180, 20, m.mainThreadPort, "postMessage", "mainThreadPort.postMessage", msg)
	})
}

// setupMainThreadPort(port) is a thread's: its port to the main thread, which keeps no loop alive.
func (m *messagingMod) setupMainThreadPort(c js.FunctionCall) (js.Value, error) {
	return js.Value{}, m.setupPort(c.Argument(0))
}

func (m *messagingMod) setupPort(port js.Value) error {
	m.mainThreadPort = port.Keep()
	return m.in("setupMainThreadPort", 186, 18, js.Value{}, func(x *goutil.Run) {
		x.Invoke(186, 18, port, "on", "mainThreadPort.on", x.Str("message"), m.fromMain)
		x.Invoke(189, 18, port, "unref", "mainThreadPort.unref")
	})
}

// postMessageToThread's own field: the Int32Array over its message's shared memory.
const (
	pmStatus = agen.MFields + iota
	pmFields = iota
)

// postMessageToThread(threadId, value, transferList, timeout) is the async function of
// worker_threads: it settles once the destination answered, or the timeout passed.
func (m *messagingMod) postMessageToThread(c js.FunctionCall) (js.Value, error) {
	r := m.r
	if m.agen == nil {
		a, err := agen.Of(r)
		if err != nil {
			return js.Value{}, err
		}
		m.agen, m.pmKind = a, a.Register(agen.Kind{Step: m.postStep})
	}
	st, err := m.agen.Async(m.pmKind, pmFields)
	if err != nil {
		return js.Value{}, err
	}
	threadID, value, transferList, timeout := c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3)
	var waited js.Value
	err = m.in("postMessageToThread", 193, 3, m.post, func(x *goutil.Run) {
		if transferList.IsNumber() && timeout.IsUndefined() {
			timeout, transferList = transferList, x.Array()
		}
		if !timeout.IsUndefined() {
			x.Do(199, 5, func() (js.Value, error) {
				return util.Validate(r, util.ValidateNumber, timeout, x.Str("timeout"), x.Number(0))
			})
		}
		if k, ok := threadKey(threadID); ok && k == m.id && x.Err == nil {
			m.throw(x, 203, 11, "ERR_WORKER_MESSAGING_SAME_THREAD")
			return
		}
		memory := x.Construct(206, 18, m.sab, x.Number(sharedData))
		status := x.Construct(207, 18, m.int32Array, memory)
		res := x.Call(208, 19, m.waitAsync, js.Value{}, "AtomicsWaitAsync", status, x.Number(statusIndex), x.Number(0), timeout)
		waited = x.Get(208, 88, res, "value")
		msg := x.New(sendLit, x.Str(msgSend), x.Number(m.id), threadID, value, memory, transferList)
		if x.Err != nil {
			return
		}
		x.Fail(st.SetInternalField(pmStatus, status))
		if m.main {
			x.Do(220, 5, func() (js.Value, error) { return js.Value{}, m.fromThreadMsg(msg) })
			return
		}
		x.Invoke(222, 20, m.mainThreadPort, "postMessage", "mainThreadPort.postMessage", msg, transferList)
	})
	if err == nil {
		err = m.agen.AwaitAt(st, waited, 0, m.f.Site("postMessageToThread", 226, 20), js.Value{})
	}
	if err != nil {
		if err := m.agen.EndErr(st, err); err != nil {
			return js.Value{}, err
		}
	}
	return agen.Field(st, agen.MPromise), nil
}

// postStep goes on from postMessageToThread's await of the answer.
func (m *messagingMod) postStep(st js.Value, _ int, ok bool, response js.Value) error {
	if !ok {
		return m.agen.End(st, agen.Throwing(response))
	}
	err := m.in("postMessageToThread", 228, 3, m.post, func(x *goutil.Run) {
		if isString(response, "timed-out") {
			m.throw(x, 229, 11, "ERR_WORKER_MESSAGING_TIMEOUT")
			return
		}
		res := x.GetK(230, 20, agen.Field(st, pmStatus), x.Number(resultIndex))
		if x.Err != nil || !res.IsNumber() {
			return
		}
		switch f, _ := res.ToNumber(); f {
		case resultNoListeners:
			m.throw(x, 231, 11, "ERR_WORKER_MESSAGING_FAILED")
		case resultListenerError:
			m.throw(x, 233, 11, "ERR_WORKER_MESSAGING_ERRORED")
		}
	})
	if err != nil {
		return m.agen.EndErr(st, err)
	}
	return m.agen.End(st, agen.Normal(js.Value{}))
}

// keep stores v, kept, in dst when err is nil.
func keep(dst *js.Value, v js.Value, err error) error {
	if err == nil {
		*dst = v.Keep()
	}
	return err
}

// exported is the export name of the builtin module id.
func exported(r *js.Runtime, id, name string) (js.Value, error) {
	m, err := builtin.Require(r, id)
	if err != nil {
		return js.Value{}, err
	}
	return m.Get(name)
}
