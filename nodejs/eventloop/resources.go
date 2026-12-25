package eventloop

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// The loop's handle wraps and request wraps, in the order they were made, as node keeps them
// (Environment's handle_wrap_queue and req_wrap_queue): what process.getActiveResourcesInfo(),
// _getActiveHandles() and _getActiveRequests() report. Each carries node's name for it
// (MemoryInfoName: "TCPSocketWrap", "FSReqCallback") and its JS object.

// wrapNames are node's MemoryInfoName for the wraps of each provider.
var wrapNames = map[string]string{
	"TCPWRAP": "TCPSocketWrap", "TCPSERVERWRAP": "TCPServerWrap", "PIPEWRAP": "PipeWrap", "PIPESERVERWRAP": "PipeWrap",
	"TTYWRAP": "TTYWrap", "PROCESSWRAP": "ProcessWrap", "MESSAGEPORT": "MessagePort", "UDPWRAP": "UDPWrap",
	"SIGNALWRAP": "SignalWrap", "FSEVENTWRAP": "FSEventWrap", "STATWATCHER": "StatWatcher",
	"FSREQCALLBACK": "FSReqCallback", "FSREQPROMISE": "FSReqPromise", "GETADDRINFOREQWRAP": "GetAddrInfoReqWrap",
	"GETNAMEINFOREQWRAP": "GetNameInfoReqWrap", "QUERYWRAP": "QueryWrap", "TCPCONNECTWRAP": "ConnectWrap",
	"PIPECONNECTWRAP": "ConnectWrap", "SHUTDOWNWRAP": "SimpleShutdownWrap", "WRITEWRAP": "SimpleWriteWrap",
	"UDPSENDWRAP": "SendWrap", "ELDHISTOGRAM": "IntervalHistogram",
}

// TrackHandleWrap is TrackHandle for w, named as node names its provider's wraps, over the libuv
// handle h.
func (loop *EventLoop) TrackHandleWrap(w *AsyncWrap, h UVHandle, hasRef func() bool) func() {
	return loop.track(&loop.handleWraps, &resource{name: wrapNames[providerName(w.Provider)], object: w.Object, hasRef: hasRef, uv: h})
}

// TrackRequestWrap is TrackRequest for w, named as node names its provider's wraps.
func (loop *EventLoop) TrackRequestWrap(w *AsyncWrap) func() {
	return loop.track(&loop.reqWraps, &resource{name: wrapNames[providerName(w.Provider)], object: w.Object})
}

// resource is a tracked wrap. A wrap's object comes from its AsyncWrap, which holds it only as
// strongly as the wrap does: the record lives as long as the Go state that can forget it, and that
// state is often the object's own host data.
type resource struct {
	name       string
	object     func() js.Value
	hasRef     func() bool // a handle wrap's ref state (uv_has_ref), nil for a request
	uv         UVHandle    // a handle wrap's libuv handle, as a report shows it
	prev, next *resource
	gone       bool
	early      bool // made before the environment's own libuv handles (BeforeLibuv)
}

// resources is node's ListHead of wraps: in the order they were made, each forgotten in constant
// time. A forgotten record keeps its next, so a walk standing on it goes on.
type resources struct{ head, tail *resource }

func (l *resources) push(res *resource) {
	res.prev = l.tail
	if l.tail != nil {
		l.tail.next = res
	} else {
		l.head = res
	}
	l.tail = res
}

func (l *resources) remove(res *resource) {
	if res.gone {
		return
	}
	res.gone = true
	if res.prev != nil {
		res.prev.next = res.next
	} else {
		l.head = res.next
	}
	if res.next != nil {
		res.next.prev = res.prev
	} else {
		l.tail = res.prev
	}
}

// each calls fn with each record, in order, until fn fails.
func (l *resources) each(fn func(*resource) error) error {
	for res := l.head; res != nil; res = res.next {
		if res.gone {
			continue
		}
		if err := fn(res); err != nil {
			return err
		}
	}
	return nil
}

// TrackHandle records an open handle wrap named name over object, reported while hasRef says it is
// referenced (uv_has_ref: not unref'd, which a closing handle still is). The returned func forgets
// it, when the handle has closed.
func (loop *EventLoop) TrackHandle(name string, object js.Value, hasRef func() bool) func() {
	return loop.track(&loop.handleWraps, &resource{name: name, object: func() js.Value { return object }, hasRef: hasRef})
}

// TrackRequest records a pending request wrap named name over object. The returned func forgets it,
// when the request completes.
func (loop *EventLoop) TrackRequest(name string, object js.Value) func() {
	return loop.track(&loop.reqWraps, &resource{name: name, object: func() js.Value { return object }})
}

func (loop *EventLoop) track(list *resources, res *resource) func() {
	res.early = loop.early
	list.push(res)
	return func() { list.remove(res) }
}

// BeforeLibuv runs fn with the handles it makes coming, in uv_walk's order, before the ones the
// environment makes itself: those node makes in Environment::InitializeLibuv, when LoadEnvironment
// starts the environment, which a worker's environment port precedes (Worker::CreateEnvMessagePort).
func (loop *EventLoop) BeforeLibuv(fn func() error) error {
	loop.early = true
	defer func() { loop.early = false }()
	return fn()
}

// ActiveResourcesInfo is process.getActiveResourcesInfo(): the pending requests' names, the referenced
// handles', then "Timeout" for each referenced timer and "Immediate" for each referenced immediate.
func (loop *EventLoop) ActiveResourcesInfo() ([]string, error) {
	names := loop.ActiveWrapsInfo()
	for range int32(loop.timeoutInfo.Uint32(0)) {
		names = append(names, "Timeout")
	}
	for range loop.immediateInfo.Uint32(kRefCount) {
		names = append(names, "Immediate")
	}
	return names, nil
}

// ActiveWrapsInfo is the process_methods binding's getActiveResourcesInfo(): the pending requests'
// names, then the referenced handles'.
func (loop *EventLoop) ActiveWrapsInfo() []string {
	var names []string
	loop.reqWraps.each(func(res *resource) error {
		names = append(names, res.name)
		return nil
	})
	loop.handleWraps.each(func(res *resource) error {
		if res.hasRef() {
			names = append(names, res.name)
		}
		return nil
	})
	return names
}

// ActiveHandles is process._getActiveHandles(): the owners of the referenced handles.
func (loop *EventLoop) ActiveHandles() ([]js.Value, error) {
	var out []js.Value
	err := loop.handleWraps.each(func(res *resource) error {
		if !res.hasRef() {
			return nil
		}
		owner, err := loop.owner(res.object())
		out = append(out, owner)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ActiveRequests is process._getActiveRequests(): the owners of the pending requests.
func (loop *EventLoop) ActiveRequests() ([]js.Value, error) {
	out := []js.Value{}
	err := loop.reqWraps.each(func(res *resource) error {
		owner, err := loop.owner(res.object())
		out = append(out, owner)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// owner is a wrap's owner, as node's GetOwner finds it: the object its owner_symbol names, else the
// wrap object itself.
func (loop *EventLoop) owner(object js.Value) (js.Value, error) {
	symbols, err := builtin.Binding(loop.vm, "symbols")
	if err != nil {
		return js.Value{}, err
	}
	sym, err := symbols.Get("owner_symbol")
	if err != nil {
		return js.Value{}, err
	}
	o, err := object.GetKey(sym)
	if err != nil || o.IsNullish() {
		return object, err
	}
	return o, nil
}

func providerName(p int) string {
	if p >= 0 && p < len(Providers) {
		return Providers[p]
	}
	return ""
}
