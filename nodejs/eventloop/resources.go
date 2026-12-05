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

// TrackHandleWrap is TrackHandle for w, named as node names its provider's wraps.
func (loop *EventLoop) TrackHandleWrap(w *AsyncWrap, hasRef func() bool) func() {
	return loop.track(&loop.handleWraps, &resource{name: wrapNames[providerName(w.Provider)], object: w.Object, hasRef: hasRef})
}

// TrackRequestWrap is TrackRequest for w, named as node names its provider's wraps.
func (loop *EventLoop) TrackRequestWrap(w *AsyncWrap) func() {
	return loop.track(&loop.reqWraps, &resource{name: wrapNames[providerName(w.Provider)], object: w.Object})
}

// resource is a tracked wrap. A wrap's object comes from its AsyncWrap, which holds it only as
// strongly as the wrap does: the record lives as long as the Go state that can forget it, and that
// state is often the object's own host data.
type resource struct {
	name   string
	object func() js.Value
	hasRef func() bool // a handle wrap's ref state (uv_has_ref), nil for a request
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

func (loop *EventLoop) track(list *[]*resource, res *resource) func() {
	*list = append(*list, res)
	return func() {
		for i, x := range *list {
			if x == res {
				*list = append((*list)[:i:i], (*list)[i+1:]...)
				return
			}
		}
	}
}

// ActiveResourcesInfo is process.getActiveResourcesInfo(): the pending requests' names, the referenced
// handles', then "Timeout" for each referenced timer and "Immediate" for each referenced immediate.
func (loop *EventLoop) ActiveResourcesInfo() ([]string, error) {
	var names []string
	for _, res := range loop.reqWraps {
		names = append(names, res.name)
	}
	for _, res := range loop.handleWraps {
		if res.hasRef() {
			names = append(names, res.name)
		}
	}
	timeouts, err := loop.infoCount(loop.timeoutInfo, 0)
	if err != nil {
		return nil, err
	}
	immediates, err := loop.infoCount(loop.immediateInfo, kRefCount)
	if err != nil {
		return nil, err
	}
	for range timeouts {
		names = append(names, "Timeout")
	}
	for range immediates {
		names = append(names, "Immediate")
	}
	return names, nil
}

func (loop *EventLoop) infoCount(info js.Value, i int) (int, error) {
	if !info.IsObject() {
		return 0, nil
	}
	v, err := info.GetKey(loop.index(i))
	if err != nil {
		return 0, err
	}
	n, err := v.ToInteger()
	return int(n), err
}

func (loop *EventLoop) index(i int) js.Value {
	v, err := loop.vm.ToValue(i)
	if err != nil {
		return js.Value{}
	}
	return v
}

// ActiveHandles is process._getActiveHandles(): the owners of the referenced handles.
func (loop *EventLoop) ActiveHandles() ([]js.Value, error) {
	var out []js.Value
	for _, res := range loop.handleWraps {
		if !res.hasRef() {
			continue
		}
		owner, err := loop.owner(res.object())
		if err != nil {
			return nil, err
		}
		out = append(out, owner)
	}
	return out, nil
}

// ActiveRequests is process._getActiveRequests(): the owners of the pending requests.
func (loop *EventLoop) ActiveRequests() ([]js.Value, error) {
	out := make([]js.Value, 0, len(loop.reqWraps))
	for _, res := range loop.reqWraps {
		owner, err := loop.owner(res.object())
		if err != nil {
			return nil, err
		}
		out = append(out, owner)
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
