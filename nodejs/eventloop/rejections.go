package eventloop

import (
	"fmt"

	"github.com/samyfodil/warp/js"
)

// Node's unhandled-rejection handling (lib/internal/process/promises.js) in its default
// --unhandled-rejections=throw mode: the VM's HostPromiseRejectionTracker reports reach
// promiseRejected; processPromiseRejections, at the end of a checkpoint, emits
// 'unhandledRejection' and 'rejectionHandled' and raises the uncaught exception nothing handled.
// Async hooks, domains and the other modes are not ported.

// warnedKey marks a promise whose rejection was reported (node's maybeUnhandledPromises WeakMap):
// its value is the rejection's id. A private slot dies with the promise, as the WeakMap's entry does.
var warnedKey = js.NewPrivate("unhandled rejection id")

// A promise waiting in the rejection queues holds its place in rejections.store (pendingKey), its
// reason (reasonKey) and, handled late, its warning (warningKey): the queues keep only the promise,
// in an array the loop owns, as node's are arrays, and let go of it when it leaves them.
var (
	pendingKey = js.NewPrivate("pending rejection slot")
	reasonKey  = js.NewPrivate("pending rejection reason")
	warningKey = js.NewPrivate("rejection handled warning")
)

type pendingRejection struct {
	promise, reason js.Value
	id              int
}

type queuedRejection struct{ slot, id int }

type rejections struct {
	store        js.Value          // the queued promises, by slot
	free         []int             // store's empty slots
	pending      []queuedRejection // node's pendingUnhandledRejections, in insertion order
	asyncHandled []int             // the slots of promises handled after their rejection was reported
	lastID       int
}

func (rj *rejections) put(r *js.Runtime, promise js.Value) (int, error) {
	if !rj.store.IsObject() {
		store, err := r.NewArray()
		if err != nil {
			return 0, err
		}
		rj.store = store.Keep()
	}
	slot := len(rj.free)
	if slot > 0 {
		slot = rj.free[slot-1]
		rj.free = rj.free[:len(rj.free)-1]
	} else {
		n, err := rj.store.Get("length")
		if err != nil {
			return 0, err
		}
		f, _ := n.ToNumber()
		slot = int(f)
	}
	return slot, rj.store.SetIndex(int64(slot), promise)
}

func (rj *rejections) take(r *js.Runtime, slot int) (js.Value, error) {
	k, err := r.ToValue(slot)
	if err != nil {
		return js.Value{}, err
	}
	promise, err := rj.store.GetKey(k)
	if err != nil {
		return js.Value{}, err
	}
	rj.free = append(rj.free, slot)
	return promise, rj.store.SetIndex(int64(slot), js.Value{})
}

func (loop *EventLoop) promiseRejected(promise, reason js.Value, handled bool) error {
	rj := &loop.rejections
	slot, queued := promise.GetPrivateNumber(pendingKey)
	if !handled {
		rj.lastID++
		loop.hasRejectionToWarn = true
		if queued {
			for i := range rj.pending {
				if rj.pending[i].slot == int(slot) {
					rj.pending[i].id = rj.lastID
				}
			}
			return promise.SetPrivate(reasonKey, reason)
		}
		s, err := rj.put(loop.vm, promise)
		if err != nil {
			return err
		}
		sv, err := loop.vm.ToValue(s)
		if err != nil {
			return err
		}
		if err := promise.SetPrivate(pendingKey, sv); err != nil {
			return err
		}
		rj.pending = append(rj.pending, queuedRejection{s, rj.lastID})
		return promise.SetPrivate(reasonKey, reason)
	}
	if queued {
		for i := range rj.pending {
			if rj.pending[i].slot == int(slot) {
				rj.pending = append(rj.pending[:i], rj.pending[i+1:]...)
				break
			}
		}
		if _, err := rj.take(loop.vm, int(slot)); err != nil {
			return err
		}
		if err := promise.SetPrivate(pendingKey, js.Value{}); err != nil {
			return err
		}
		return promise.SetPrivate(reasonKey, js.Value{})
	}
	if !promise.IsObject() {
		return nil
	}
	id, ok := promise.GetPrivateNumber(warnedKey)
	if !ok {
		return nil
	}
	if err := promise.SetPrivate(warnedKey, js.Value{}); err != nil {
		return err
	}
	warning, err := loop.newRejectionError(fmt.Sprintf("Promise rejection was handled asynchronously (rejection id: %d)", int(id)),
		"name", "PromiseRejectionHandledWarning")
	if err != nil {
		return err
	}
	idVal, err := loop.vm.ToValue(int(id))
	if err != nil {
		return err
	}
	if err := warning.DefineDataProperty("id", idVal, true, true, true); err != nil {
		return err
	}
	s, err := rj.put(loop.vm, promise)
	if err != nil {
		return err
	}
	rj.asyncHandled = append(rj.asyncHandled, s)
	loop.hasRejectionToWarn = true
	return promise.SetPrivate(warningKey, warning)
}

// newRejectionError is an Error with own data properties defined after construction, in order, as
// the class fields and assignments of node's error classes are.
func (loop *EventLoop) newRejectionError(msg string, props ...string) (js.Value, error) {
	e, err := loop.vm.NewError("Error", msg)
	if err != nil {
		return js.Value{}, err
	}
	for i := 0; i+1 < len(props); i += 2 {
		v, err := loop.vm.ToValue(props[i+1])
		if err != nil {
			return js.Value{}, err
		}
		if err := e.DefineDataProperty(props[i], v, true, true, true); err != nil {
			return js.Value{}, err
		}
	}
	return e, nil
}

// processPromiseRejections reports whether it may have queued ticks or microtasks, or left
// rejections to report.
func (loop *EventLoop) processPromiseRejections() (more bool, err error) {
	err = loop.vm.HandleScope(func() error {
		rj := &loop.rejections
		more = len(rj.asyncHandled) > 0
		for len(rj.asyncHandled) > 0 {
			promise, err := rj.take(loop.vm, rj.asyncHandled[0])
			rj.asyncHandled = rj.asyncHandled[1:]
			if err != nil {
				return err
			}
			warning, err := promise.GetPrivate(warningKey)
			if err != nil {
				return err
			}
			if err := promise.SetPrivate(warningKey, js.Value{}); err != nil {
				return err
			}
			if !loop.process.IsObject() {
				continue
			}
			heard, err := loop.emitProcess("rejectionHandled", promise)
			if err != nil {
				return err
			}
			if !heard {
				if _, err := loop.callProcess("emitWarning", warning); err != nil {
					return err
				}
			}
		}
		if len(rj.pending) > 0 {
			pending := rj.pending
			rj.pending = nil
			for _, q := range pending {
				promise, err := rj.take(loop.vm, q.slot)
				if err != nil {
					return err
				}
				reason, err := promise.GetPrivate(reasonKey)
				if err != nil {
					return err
				}
				id, err := loop.vm.ToValue(q.id)
				if err != nil {
					return err
				}
				for _, kv := range []struct {
					key js.Private
					v   js.Value
				}{{pendingKey, js.Value{}}, {reasonKey, js.Value{}}, {warnedKey, id}} {
					if err := promise.SetPrivate(kv.key, kv.v); err != nil {
						return err
					}
				}
				if err := loop.throwUnhandledRejection(pendingRejection{promise, reason, q.id}); err != nil {
					return err
				}
				more = true
			}
		}
		more = more || len(rj.pending) > 0
		return nil
	})
	return more, err
}

// throwUnhandledRejection is node's throwUnhandledRejectionsMode: 'unhandledRejection', and when
// nothing listens, an uncaught exception: the reason if it is error-like, else an
// UnhandledPromiseRejection.
func (loop *EventLoop) throwUnhandledRejection(p pendingRejection) error {
	if loop.process.IsObject() {
		heard, err := loop.emitProcess("unhandledRejection", p.reason, p.promise)
		if err != nil || heard {
			return err
		}
	}
	errVal := p.reason
	like, err := loop.isErrorLike(p.reason)
	if err != nil {
		return err
	}
	if !like {
		desc, err := loop.noSideEffectsToString(p.reason)
		if err != nil {
			return err
		}
		if errVal, err = loop.newRejectionError("This error originated either by throwing inside of an async "+
			"function without a catch block, or by rejecting a promise which was not handled with .catch(). "+
			`The promise rejected with the reason "`+desc+`".`,
			"code", "ERR_UNHANDLED_REJECTION", "name", "UnhandledPromiseRejection"); err != nil {
			return err
		}
	}
	return loop.TriggerUncaughtException(errVal, true)
}

func (loop *EventLoop) isErrorLike(v js.Value) (bool, error) {
	if !v.IsObject() {
		return false, nil
	}
	stack, err := loop.vm.ToValue("stack")
	if err != nil {
		return false, err
	}
	if _, _, found, err := v.OwnDataProperty(stack); err != nil || found {
		return found, err
	}
	return loop.instanceOfError(v)
}

func (loop *EventLoop) instanceOfError(v js.Value) (bool, error) {
	g, err := loop.vm.GlobalObject()
	if err != nil {
		return false, err
	}
	ctor, err := g.Get("Error")
	if err != nil {
		return false, err
	}
	return loop.vm.InstanceOf(v, ctor)
}

// noSideEffectsToString describes a rejection reason without running user code where node's does not.
func (loop *EventLoop) noSideEffectsToString(v js.Value) (string, error) {
	switch {
	case v.IsString():
		return v.String(), nil
	case v.IsSymbol():
		return v.ToString()
	case v.IsNull():
		return "null", nil
	case v.IsObject():
		isErr, err := loop.instanceOfError(v)
		if err != nil {
			return "", err
		}
		if isErr {
			if s, err := loop.errorToString.Call(v); err == nil {
				return s.ToString()
			}
		}
		g, err := loop.vm.GlobalObject()
		if err != nil {
			return "", err
		}
		obj, err := g.Get("Object")
		if err != nil {
			return "", err
		}
		proto, err := obj.Get("prototype")
		if err != nil {
			return "", err
		}
		toString, err := proto.Get("toString")
		if err != nil {
			return "", err
		}
		s, err := toString.Call(v)
		if err != nil {
			return "", err
		}
		return s.ToString()
	}
	return v.ToString()
}

// emitProcess is process.emit(event, args...), whether a listener heard it.
func (loop *EventLoop) emitProcess(event string, args ...js.Value) (bool, error) {
	ev, err := loop.vm.ToValue(event)
	if err != nil {
		return false, err
	}
	res, err := loop.callProcess("emit", append([]js.Value{ev}, args...)...)
	return res.ToBoolean(), err
}

func (loop *EventLoop) callProcess(method string, args ...js.Value) (js.Value, error) {
	fn, err := loop.process.Get(method)
	if err != nil {
		return js.Value{}, err
	}
	return fn.Call(loop.process, args...)
}
