// Package messaging is node's internalBinding('messaging') (src/node_messaging.cc): structuredClone,
// MessageChannel and MessagePort, and BroadcastChannel's ports, with node's own
// lib/internal/worker/io.js and js_transferable.js over them. A message is V8's serialization of the
// value with node's delegate: a host object is written as its index in the message's transferables
// (a MessagePort, a binding object that clones, or a JS object marked transferable or cloneable,
// whose [kTransfer]/[kClone] data follows the value), transferred ArrayBuffers are detached into
// the message, and the errors are node's DataCloneErrors. A port's queue, its delivery on the event
// loop and its entanglement are MessagePortData's and SiblingGroup's.
package messaging

import (
	"embed"
	"errors"
	"sync"
	"sync/atomic"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/warning"
)

//go:embed all:lib
var lib embed.FS

func init() {
	builtin.RegisterFS(lib, "lib")
	builtin.RegisterBinding("messaging", binding)
	builtin.RegisterBinding("worker", workerBinding)
	builtin.CoreModule("worker_threads", "worker_threads")
}

// Cloneable is a binding's object postMessage and structuredClone may clone (node's
// BaseObject::kCloneable): Clone makes the copy's object in the runtime that receives it.
type Cloneable interface {
	Clone(r *js.Runtime) (js.Value, error)
}

// BaseObject::TransferMode.
const (
	modeDisallow     = 0
	modeTransferable = 1
	modeCloneable    = 2
)

// kNormalObject is the host object index that stands for a plain object (process.env's copy).
const kNormalObject = 0xFFFFFFFF

const (
	cloneUnsupported    = "Cannot clone object of unsupported type."
	cloneTransferNeeded = "Object that needs transfer was found in message but not listed in transferList"
	cloneUntransferable = "Found invalid value in transferList."
	transferUnsupported = "Cannot transfer object of unsupported type."
)

// errSilent is a serialization or deserialization that failed without an exception, which node
// answers with nothing.
var errSilent = errors.New("messaging: failed without an exception")

// transferData is one of a message's transferables: a port's data, a binding object's clone, or a
// JS transferable's deserializeInfo.
type transferData struct {
	port  *portData
	clone Cloneable
	info  string
	js    bool
}

// message is node's Message: the serialized value and what goes with it, or a group's close
// message. It holds nothing of the runtime that made it, so a port of any runtime takes it.
type message struct {
	data          []byte
	arrayBuffers  []*js.ArrayBufferContents
	sabs          []*js.SharedBackingStore
	transferables []transferData
	wasmModules   []Cloneable
	close         bool
}

func (m *message) hasTransferables() bool { return len(m.transferables) > 0 || len(m.arrayBuffers) > 0 }

// siblingGroup is the ports a message is dispatched to: a channel's two, or a BroadcastChannel's.
// Its ports can be in runtimes on other goroutines: mu guards members, and a named group's change
// under groupsMu first, so a group leaves groups with its last port.
type siblingGroup struct {
	name    string
	mu      sync.Mutex
	members []*portData
}

var (
	groupsMu sync.Mutex
	groups   = map[string]*siblingGroup{}
)

func (g *siblingGroup) entangle(d *portData) {
	g.mu.Lock()
	g.members = append(g.members, d)
	g.mu.Unlock()
	d.group = g
}

// disentangle takes d out; the last port of a channel is then sent its close message.
func (g *siblingGroup) disentangle(d *portData) {
	if g.name != "" {
		groupsMu.Lock()
		defer groupsMu.Unlock()
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	for i, m := range g.members {
		if m == d {
			g.members = append(g.members[:i], g.members[i+1:]...)
			break
		}
	}
	d.group = nil
	if g.name != "" {
		if len(g.members) == 0 {
			delete(groups, g.name)
		}
		return
	}
	if len(g.members) == 1 {
		g.members[0].add(&message{close: true})
	}
}

// dispatch is SiblingGroup::Dispatch: m to every other port of the group, false when there is
// none; error is the warning a lost message raises.
func (g *siblingGroup) dispatch(source *portData, m *message) (sent bool, warn string, err error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.members) <= 1 {
		return false, "", nil
	}
	if len(g.members) > 2 && m.hasTransferables() {
		return false, "", errSilent
	}
	for _, o := range g.members {
		if o == source {
			continue
		}
		for _, t := range m.transferables {
			if t.port == o {
				return true, "The target port was posted to itself, and the communication channel was lost", nil
			}
		}
		o.add(m)
	}
	return true, "", nil
}

// portData is node's MessagePortData: the queue and group, which move with a transferred port. A
// port of a runtime on another goroutine adds to the queue: mu guards incoming and owner.
type portData struct {
	mu       sync.Mutex
	incoming []*message
	group    *siblingGroup
	owner    *port
}

func (d *portData) add(m *message) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.incoming = append(d.incoming, m)
	if d.owner != nil {
		d.owner.trigger()
	}
}

// queued is how many messages wait in d.
func (d *portData) queued() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.incoming)
}

// own makes p the owner of d, or d ownerless for a nil p.
func (d *portData) own(p *port) {
	d.mu.Lock()
	d.owner = p
	d.mu.Unlock()
}

// port is node's MessagePort: a handle over a portData, delivering its messages on the loop.
type port struct {
	b         *state
	handle    *eventloop.Handle
	wrap      *eventloop.AsyncWrap // its object, strong until the port closes
	untrack   func()               // out of the loop's handle wraps
	uncleanup func()               // out of the loop's cleanup hooks
	data      *portData
	receiving bool
	closing   bool
	triggered atomic.Bool
}

// state is the binding's per-Runtime state.
type state struct {
	r            *js.Runtime
	loop         *eventloop.EventLoop
	proto        js.Value
	emit         js.Value
	oninit       js.Value
	onclose      js.Value
	noMessage    js.Value
	domException js.Value
	createObject js.Value
	kClone       js.Value
	kTransfer    js.Value
	kTransferLst js.Value
	kDeserialize js.Value
	transferMode js.Value
	untransfer   js.Value
}

func (p *port) detached() bool { return p.data == nil || p.closing }

type stateKey struct{}

// stateOf is r's binding state, the binding loaded first when r has not loaded it.
func stateOf(r *js.Runtime) (*state, error) {
	if b, ok := r.Data(stateKey{}).(*state); ok {
		return b, nil
	}
	if _, err := builtin.Binding(r, "messaging"); err != nil {
		return nil, err
	}
	b, ok := r.Data(stateKey{}).(*state)
	if !ok {
		return nil, errors.New("messaging: the binding keeps no state")
	}
	return b, nil
}

// PortData is the queue of a MessagePort another runtime makes: node's MessagePortData, which a
// Worker entangles with its parent port and hands its thread.
type PortData struct{ d *portData }

// EntangledPort is a new MessagePort of r entangled with the PortData it returns, over which
// NewPort makes its sibling in another runtime: the Worker constructor's MessagePort::New, then
// MessagePort::Entangle with a new MessagePortData.
func EntangledPort(r *js.Runtime) (js.Value, *PortData, error) {
	b, err := stateOf(r)
	if err != nil {
		return js.Value{}, nil, err
	}
	p, err := b.newPort(nil)
	if err != nil {
		return js.Value{}, nil, err
	}
	d := &portData{}
	g := &siblingGroup{}
	g.entangle(p.data)
	g.entangle(d)
	return p.wrap.Object(), &PortData{d}, nil
}

// NewPort is r's MessagePort over d (MessagePort::New with the data).
func NewPort(r *js.Runtime, d *PortData) (js.Value, error) {
	b, err := stateOf(r)
	if err != nil {
		return js.Value{}, err
	}
	p, err := b.newPort(d.d)
	if err != nil {
		return js.Value{}, err
	}
	return p.wrap.Object(), nil
}

// Close disentangles d when no port was made over it, as a MessagePortData's destructor does: its
// sibling is sent the close message. Any goroutine may call it.
func (d *PortData) Close() {
	d.d.mu.Lock()
	owned := d.d.owner != nil
	d.d.mu.Unlock()
	if !owned && d.d.group != nil {
		d.d.group.disentangle(d.d)
	}
}

// trigger is uv_async_send: deliver on the loop. Any goroutine may call it.
func (p *port) trigger() {
	if p.triggered.Swap(true) {
		return
	}
	if !p.handle.Post(func(*js.Runtime) error {
		p.triggered.Store(false)
		if p.closing {
			return nil
		}
		return p.onMessage(false)
	}) {
		p.triggered.Store(false)
	}
}

// receive pops the next message the port takes: any, when forced, else only while receiving (a
// close message always). nil for none; a close message closes the port.
func (p *port) receive(force bool) (*message, error) {
	d := p.data
	if d == nil {
		return nil, nil
	}
	d.mu.Lock()
	if len(d.incoming) == 0 || !force && !p.receiving && !d.incoming[0].close {
		d.mu.Unlock()
		return nil, nil
	}
	m := d.incoming[0]
	d.incoming[0] = nil
	d.incoming = d.incoming[1:]
	d.mu.Unlock()
	if m.close {
		return nil, p.close(js.Value{})
	}
	return m, nil
}

// onMessage is MessagePort::OnMessage: each message deserialized and emitted, at most the queue's
// length (or 1000) at a time. A message whose deserialization throws is emitted as a messageerror
// and delivery resumes on the next turn.
func (p *port) onMessage(force bool) error {
	b := p.b
	limit := -1
	if !force && p.data != nil {
		limit = max(p.data.queued(), 1000)
	}
	for p.data != nil {
		if limit == 0 {
			p.trigger()
			return nil
		}
		limit--
		m, err := p.receive(force)
		if err != nil || m == nil {
			return err
		}
		payload, ports, err := b.deserialize(m, true)
		if err != nil {
			if ex, ok := err.(*js.Exception); ok {
				if _, err := b.loop.MakeCallback(p.wrap, p.wrap.Object(), b.emit, ex.Value(), js.Value{}, mustString(b.r, "messageerror")); err != nil {
					return err
				}
			} else if err != errSilent {
				return err
			}
			if p.data != nil {
				p.trigger()
			}
			return nil
		}
		if _, err := b.loop.MakeCallback(p.wrap, p.wrap.Object(), b.emit, payload, ports, mustString(b.r, "message")); err != nil {
			if p.data != nil {
				p.trigger()
			}
			return err
		}
	}
	return nil
}

func mustString(r *js.Runtime, s string) js.Value {
	v, err := r.ToValue(s)
	if err != nil {
		return js.Value{}
	}
	return v
}

// close is HandleWrap::Close: the port stops, is disentangled in the closing phase, and its
// handle_onclose runs.
func (p *port) close(cb js.Value) error {
	if p.closing {
		return nil
	}
	p.closing = true
	b := p.b
	if cb.IsFunction() {
		if err := p.wrap.Object().SetKey(b.onclose, cb); err != nil {
			return err
		}
	}
	b.loop.Closing(func() error {
		p.handle.Close()
		p.untrack()
		p.uncleanup()
		p.disentangle()
		obj := p.wrap.Object()
		fn, err := obj.GetKey(b.onclose)
		if err != nil {
			return err
		}
		if fn.IsFunction() {
			if _, err := b.loop.MakeCallback(p.wrap, obj, fn); err != nil {
				return err
			}
		}
		p.wrap.MakeWeak()
		return b.loop.EmitDestroy(p.wrap.ID)
	})
	return nil
}

// disentangle takes the port's data out of it and out of its group.
func (p *port) disentangle() {
	if d := p.detach(); d != nil && d.group != nil {
		d.group.disentangle(d)
	}
}

// detach is MessagePort::Detach: the port's data, taken out of it for a transfer.
func (p *port) detach() *portData {
	d := p.data
	if d != nil {
		d.own(nil)
		p.data = nil
	}
	return d
}

// newPort makes a port object over data (a new portData when nil) and runs its oninit.
func (b *state) newPort(data *portData) (*port, error) {
	p := &port{b: b, handle: b.loop.NewHandle()}
	if data == nil {
		data = &portData{}
	}
	p.data = data
	data.own(p)
	obj, err := b.r.NewHostObject(b.proto, p)
	if err != nil {
		return nil, err
	}
	if p.wrap, err = b.loop.NewAsyncWrap(obj, eventloop.Provider("MESSAGEPORT")); err != nil {
		return nil, err
	}
	p.untrack = b.loop.TrackHandleWrap(p.wrap, p.handle.HasRef)
	// An environment freed with the port open (a worker's that ended) closes it, as node's
	// CleanupHandles does: its siblings are no longer entangled with it.
	p.uncleanup = b.loop.AddCleanupHook(func() {
		p.closing = true
		p.disentangle()
	})
	init, err := obj.GetKey(b.oninit)
	if err != nil {
		return nil, err
	}
	if init.IsFunction() {
		if _, err := b.r.Call(init, obj); err != nil {
			return nil, err
		}
	}
	if data.queued() > 0 {
		p.trigger()
	}
	return p, nil
}

func (b *state) portOf(v js.Value) *port {
	d, _ := b.r.HostData(v)
	p, _ := d.(*port)
	return p
}

// dataCloneError throws node's DataCloneError DOMException.
func (b *state) dataCloneError(msg string) error {
	m, err := b.r.ToValue(msg)
	if err != nil {
		return err
	}
	name, err := b.r.ToValue("DataCloneError")
	if err != nil {
		return err
	}
	e, err := b.r.New(b.domException, m, name)
	if err != nil {
		return err
	}
	return b.r.Throw(e)
}

func (b *state) nativeError(ctor, code, msg string) error {
	return nerrors.Throw(nerrors.NewNativeError(b.r, ctor, code, msg))
}

// isJSTransferable is JSTransferable::IsJSTransferable: the object has a transfer mode, a mark or a
// registered package's (goutil.RegisterTransferable).
func (b *state) isJSTransferable(o js.Value) (bool, error) {
	if goutil.Transferable(o) {
		return true, nil
	}
	_, _, found, err := o.OwnDataProperty(b.transferMode)
	return found, err
}

// isBaseObject is BaseObject::IsBaseObject: an object a binding made.
func (b *state) isBaseObject(o js.Value) bool {
	_, ok := b.bindingData(o)
	return ok
}

// bindingData is the Go data of o when o is a binding's object, not one node's lib makes.
func (b *state) bindingData(o js.Value) (any, bool) {
	d, ok := b.r.HostData(o)
	if _, lib := d.(goutil.LibObject); lib {
		return nil, false
	}
	return d, ok
}

// transferModeOf is GetTransferMode: a port's, a cloneable binding object's, or a JS transferable's.
func (b *state) transferModeOf(o js.Value) (uint32, error) {
	if d, ok := b.bindingData(o); ok {
		switch d := d.(type) {
		case *port:
			if d.detached() {
				return modeDisallow, nil
			}
			return modeTransferable, nil
		case Cloneable:
			return modeCloneable, nil
		}
		return modeDisallow, nil
	}
	if goutil.Transferable(o) {
		return modeTransferable, nil
	}
	v, err := o.GetKey(b.transferMode)
	if err != nil {
		return 0, err
	}
	if !v.IsNumber() {
		return modeDisallow, nil
	}
	f, _ := v.ToNumber()
	if f < 0 || f > 0xFFFFFFFF || f != float64(uint32(f)) {
		return modeDisallow, nil
	}
	return uint32(f), nil
}

// serializer is node's SerializerDelegate.
type serializer struct {
	js.SerializerDelegateDefaults
	b           *state
	s           *js.ValueSerializer
	m           *message
	hosts       []js.Value
	sabs        []js.Value // the message's SharedArrayBuffers, by their ids
	firstCloned int
}

func (d *serializer) ThrowDataCloneError(_ *js.ValueSerializer, msg string) error {
	return d.b.dataCloneError(msg)
}

func (d *serializer) HasCustomHostObject() bool { return true }

func (d *serializer) IsHostObject(_ *js.ValueSerializer, o js.Value) (bool, error) {
	if d.b.isBaseObject(o) {
		return true, nil
	}
	return d.b.isJSTransferable(o)
}

func (d *serializer) WriteHostObject(_ *js.ValueSerializer, o js.Value) error {
	b := d.b
	if b.isBaseObject(o) {
		return d.writeHost(o)
	}
	if t, err := b.isJSTransferable(o); err != nil {
		return err
	} else if t {
		return d.writeHost(o)
	}
	if builtin.IsEnvObject(b.r, o) {
		// process.env goes as a plain object of its variables.
		plain, err := b.r.NewObject()
		if err != nil {
			return err
		}
		keys, err := o.Keys()
		if err != nil {
			return err
		}
		for _, k := range keys {
			v, err := o.Get(k)
			if err != nil {
				return err
			}
			if err := plain.Set(k, v); err != nil {
				return err
			}
		}
		d.s.WriteUint32(kNormalObject)
		return d.s.WriteValue(plain)
	}
	return b.dataCloneError(cloneUnsupported)
}

// GetWasmModuleTransferID is node's: the module goes in the message's list of modules.
func (d *serializer) GetWasmModuleTransferID(_ *js.ValueSerializer, module js.Value) (uint32, bool, error) {
	data, _ := d.b.r.HostData(module)
	c, ok := data.(Cloneable)
	if !ok {
		return 0, false, nil
	}
	d.m.wasmModules = append(d.m.wasmModules, c)
	return uint32(len(d.m.wasmModules) - 1), true, nil
}

func (d *serializer) GetSharedArrayBufferID(_ *js.ValueSerializer, sab js.Value) (uint32, error) {
	for i, s := range d.sabs {
		if s.SameAs(sab) {
			return uint32(i), nil
		}
	}
	store, ok := d.b.r.SharedArrayBufferBackingStore(sab)
	if !ok {
		return 0, errSilent
	}
	d.sabs = append(d.sabs, sab)
	d.m.sabs = append(d.m.sabs, store)
	return uint32(len(d.sabs) - 1), nil
}

func (d *serializer) indexOf(o js.Value) int {
	for i, h := range d.hosts {
		if h.SameAs(o) {
			return i
		}
	}
	return -1
}

func (d *serializer) writeHost(o js.Value) error {
	mode, err := d.b.transferModeOf(o)
	if err != nil {
		return err
	}
	if mode == modeDisallow {
		return d.b.dataCloneError(cloneUnsupported)
	}
	if mode&modeTransferable != 0 {
		if i := d.indexOf(o); i >= 0 {
			d.s.WriteUint32(uint32(i))
			return nil
		}
		return d.b.dataCloneError(cloneTransferNeeded)
	}
	if d.firstCloned < 0 {
		d.firstCloned = len(d.hosts)
	}
	d.s.WriteUint32(uint32(len(d.hosts)))
	d.hosts = append(d.hosts, o)
	return nil
}

// nested is JSTransferable::NestedTransferables: what this[kTransferList]() names.
func (d *serializer) nested(o js.Value) ([]js.Value, error) {
	b := d.b
	if t, err := b.isJSTransferable(o); err != nil || !t {
		return nil, err
	}
	method, err := o.GetKey(b.kTransferLst)
	if err != nil || !method.IsFunction() {
		return nil, err
	}
	list, err := method.Call(o)
	if err != nil || !list.IsArray() {
		return nil, err
	}
	lv, err := list.Get("length")
	if err != nil {
		return nil, err
	}
	n, err := lv.ToInteger()
	if err != nil {
		return nil, err
	}
	var out []js.Value
	for i := int64(0); i < n; i++ {
		k, err := b.r.ToValue(i)
		if err != nil {
			return nil, err
		}
		v, err := list.GetKey(k)
		if err != nil {
			return nil, err
		}
		if !v.IsObject() {
			continue
		}
		if b.isBaseObject(v) {
			out = append(out, v)
			continue
		}
		if t, err := b.isJSTransferable(v); err != nil {
			return nil, err
		} else if t {
			out = append(out, v)
		}
	}
	return out, nil
}

// transferOrClone is JSTransferable::TransferOrClone: this[kTransfer or kClone]()'s data, written
// after the value, and its deserializeInfo.
func (d *serializer) transferOrClone(o js.Value, clone bool) (string, bool, error) {
	b := d.b
	sym := b.kTransfer
	if clone {
		sym = b.kClone
	}
	method, err := o.GetKey(sym)
	if err != nil || !method.IsFunction() {
		return "", false, err
	}
	res, err := method.Call(o)
	if err != nil || !res.IsObject() {
		return "", false, err
	}
	data, err := res.Get("data")
	if err != nil {
		return "", false, err
	}
	infoV, err := res.Get("deserializeInfo")
	if err != nil {
		return "", false, err
	}
	info, err := infoV.ToString()
	if err != nil {
		return "", false, err
	}
	return info, true, d.s.WriteValue(data)
}

// finish is SerializerDelegate::Finish: each host object transferred, up to the first that is
// cloned, or cloned. The data of a JS transferable may hold more host objects, which it adds.
func (d *serializer) finish() error {
	for i := 0; i < len(d.hosts); i++ {
		o := d.hosts[i]
		transfer := d.firstCloned < 0 || i < d.firstCloned
		if dd, ok := d.b.bindingData(o); ok {
			switch dd := dd.(type) {
			case *port:
				if !transfer {
					return errSilent
				}
				data := dd.detach()
				if err := dd.close(js.Value{}); err != nil {
					return err
				}
				d.m.transferables = append(d.m.transferables, transferData{port: data})
				continue
			case Cloneable:
				if transfer {
					return errSilent
				}
				d.m.transferables = append(d.m.transferables, transferData{clone: dd})
				continue
			}
			return errSilent
		}
		info, ok, err := d.transferOrClone(o, !transfer)
		if err != nil {
			return err
		}
		if !ok {
			return errSilent
		}
		d.m.transferables = append(d.m.transferables, transferData{info: info, js: true})
	}
	return nil
}

// serialize is Message::Serialize: the transfer list checked and taken, the value written, the
// transferred ArrayBuffers detached into the message, then each transferable's data.
func (b *state) serialize(value js.Value, transferList []js.Value, sourcePort js.Value) (*message, error) {
	r := b.r
	m := &message{}
	d := &serializer{b: b, m: m, firstCloned: -1}
	d.s = r.NewValueSerializer(d)
	var buffers []js.Value
	for _, entry := range transferList {
		if !entry.IsObject() {
			return nil, b.dataCloneError(cloneUntransferable)
		}
		if _, _, found, err := entry.OwnDataProperty(b.untransfer); err != nil {
			return nil, err
		} else if found {
			return nil, b.dataCloneError(transferUnsupported)
		}
		if r.InternalClass(entry) == "ArrayBuffer" && !r.IsSharedArrayBuffer(entry) {
			if detached, err := entry.Get("detached"); err != nil {
				return nil, err
			} else if detached.ToBoolean() || !r.IsDetachable(entry) {
				return nil, b.dataCloneError(transferUnsupported)
			}
			for _, ab := range buffers {
				if ab.SameAs(entry) {
					return nil, b.dataCloneError("Transfer list contains duplicate ArrayBuffer")
				}
			}
			d.s.TransferArrayBuffer(uint32(len(buffers)), entry)
			buffers = append(buffers, entry)
			continue
		}
		if sourcePort.IsObject() && entry.SameAs(sourcePort) {
			return nil, b.dataCloneError("Transfer list contains source port")
		}
		if !b.isBaseObject(entry) {
			if t, err := b.isJSTransferable(entry); err != nil {
				return nil, err
			} else if !t {
				return nil, b.dataCloneError(cloneUntransferable)
			}
		}
		if p := b.portOf(entry); p != nil && p.detached() {
			return nil, b.dataCloneError("MessagePort in transfer list is already detached")
		}
		if d.indexOf(entry) >= 0 {
			name, err := constructorName(entry)
			if err != nil {
				return nil, err
			}
			return nil, b.dataCloneError("Transfer list contains duplicate " + name)
		}
		mode, err := b.transferModeOf(entry)
		if err != nil {
			return nil, err
		}
		if mode != modeTransferable {
			return nil, b.dataCloneError(cloneUntransferable)
		}
		d.hosts = append(d.hosts, entry)
	}
	for i := 0; i < len(d.hosts); i++ {
		nested, err := d.nested(d.hosts[i])
		if err != nil {
			return nil, err
		}
		for _, n := range nested {
			if d.indexOf(n) < 0 {
				d.hosts = append(d.hosts, n)
			}
		}
	}
	d.s.WriteHeader()
	if err := d.s.WriteValue(value); err != nil {
		return nil, err
	}
	for _, ab := range buffers {
		c, err := r.DetachArrayBufferContents(ab)
		if err != nil {
			return nil, err
		}
		m.arrayBuffers = append(m.arrayBuffers, c)
	}
	if err := d.finish(); err != nil {
		return nil, err
	}
	m.data = d.s.Release()
	return m, nil
}

// constructorName is V8's GetConstructorName as the duplicate message names an object: the first
// constructor up its prototype chain with a name.
func constructorName(o js.Value) (string, error) {
	r := o.Runtime()
	key, err := r.ToValue("constructor")
	if err != nil {
		return "", err
	}
	for p := o; p.IsObject(); {
		v, isData, _, err := p.OwnDataProperty(key)
		if err != nil {
			return "", err
		}
		if isData && v.IsFunction() {
			n, err := v.Get("name")
			if err != nil {
				return "", err
			}
			if n.IsString() && n.String() != "" {
				return n.String(), nil
			}
		}
		if p, err = p.Prototype(); err != nil {
			return "", err
		}
	}
	return "Object", nil
}

// deserializer is node's DeserializerDelegate.
type deserializer struct {
	js.DeserializerDelegateDefaults
	hosts []js.Value
	sabs  []js.Value
	wasm  []Cloneable
}

func (d *deserializer) GetWasmModuleFromID(vd *js.ValueDeserializer, id uint32) (js.Value, error) {
	if int(id) >= len(d.wasm) {
		return d.DeserializerDelegateDefaults.GetWasmModuleFromID(vd, id)
	}
	return d.wasm[id].Clone(vd.Runtime())
}

func (d *deserializer) ReadHostObject(vd *js.ValueDeserializer) (js.Value, error) {
	id, ok := vd.ReadUint32()
	if !ok {
		return js.Value{}, errSilent
	}
	if id != kNormalObject {
		if int(id) >= len(d.hosts) {
			return js.Value{}, errSilent
		}
		return d.hosts[id], nil
	}
	o, err := vd.ReadValue()
	if err != nil {
		return js.Value{}, err
	}
	return o, nil
}

func (d *deserializer) GetSharedArrayBufferFromID(vd *js.ValueDeserializer, id uint32) (js.Value, error) {
	if int(id) >= len(d.sabs) {
		return d.DeserializerDelegateDefaults.GetSharedArrayBufferFromID(vd, id)
	}
	return d.sabs[id], nil
}

// deserialize is Message::Deserialize: the transferables made first, the value read, then each JS
// transferable given its data. With portList, ports is the MessagePorts among them (undefined when
// the message has no transferables).
func (b *state) deserialize(m *message, portList bool) (value, ports js.Value, err error) {
	r := b.r
	var list []js.Value
	hosts := make([]js.Value, len(m.transferables))
	var made []*port
	defer func() {
		if err != nil {
			for _, p := range made {
				p.close(js.Value{})
			}
		}
	}()
	for i, t := range m.transferables {
		switch {
		case t.port != nil:
			p, err := b.newPort(t.port)
			if err != nil {
				return js.Value{}, js.Value{}, err
			}
			made = append(made, p)
			hosts[i] = p.wrap.Object()
			list = append(list, p.wrap.Object())
		case t.clone != nil:
			if hosts[i], err = t.clone.Clone(r); err != nil {
				return js.Value{}, js.Value{}, err
			}
		default:
			info, err := r.ToValue(t.info)
			if err != nil {
				return js.Value{}, js.Value{}, err
			}
			null, err := r.ToValue(nil)
			if err != nil {
				return js.Value{}, js.Value{}, err
			}
			if err := b.setupJSTransferables(); err != nil {
				return js.Value{}, js.Value{}, err
			}
			o, err := b.createObject.Call(null, info)
			if err != nil {
				return js.Value{}, js.Value{}, err
			}
			if !o.IsObject() {
				return js.Value{}, js.Value{}, errSilent
			}
			if ok, err := b.isJSTransferable(o); err != nil || !ok {
				if err == nil {
					err = errSilent
				}
				return js.Value{}, js.Value{}, err
			}
			hosts[i] = o
		}
	}
	if portList && len(m.transferables) > 0 {
		if ports, err = r.NewArray(list...); err != nil {
			return js.Value{}, js.Value{}, err
		}
	}
	sabs := make([]js.Value, len(m.sabs))
	for i, s := range m.sabs {
		if sabs[i], err = r.NewSharedArrayBufferFrom(s); err != nil {
			return js.Value{}, js.Value{}, err
		}
	}
	vd := r.NewValueDeserializer(m.data, &deserializer{hosts: hosts, sabs: sabs, wasm: m.wasmModules})
	for i, c := range m.arrayBuffers {
		ab, err := r.NewArrayBufferFrom(c)
		if err != nil {
			return js.Value{}, js.Value{}, err
		}
		vd.TransferArrayBuffer(uint32(i), ab)
	}
	if err := vd.ReadHeader(); err != nil {
		return js.Value{}, js.Value{}, err
	}
	if value, err = vd.ReadValue(); err != nil {
		return js.Value{}, js.Value{}, err
	}
	for i, t := range m.transferables {
		if !t.js {
			continue
		}
		data, err := vd.ReadValue()
		if err != nil {
			return js.Value{}, js.Value{}, err
		}
		method, err := hosts[i].GetKey(b.kDeserialize)
		if err != nil {
			return js.Value{}, js.Value{}, err
		}
		if method.IsFunction() {
			if _, err := method.Call(hosts[i], data); err != nil {
				return js.Value{}, js.Value{}, err
			}
		}
	}
	return value, ports, nil
}

// setupJSTransferables runs internal/worker/js_transferable's setup, which node's bootstrap/node.js
// runs, the first time a message holds an object node's lib makes: it gives the binding the
// function that makes such an object from its deserializeInfo.
func (b *state) setupJSTransferables() error {
	if b.createObject.IsFunction() {
		return nil
	}
	m, err := builtin.Require(b.r, "internal/worker/js_transferable")
	if err != nil {
		return err
	}
	setup, err := m.Get("setup")
	if err != nil {
		return err
	}
	_, err = setup.Call(m)
	return err
}

// readIterable is ReadIterable: an array's elements, or what an iterable yields; false for
// anything else.
func (b *state) readIterable(v js.Value) ([]js.Value, bool, error) {
	r := b.r
	if !v.IsObject() {
		return nil, false, nil
	}
	if v.IsArray() {
		lv, err := v.Get("length")
		if err != nil {
			return nil, false, err
		}
		n, err := lv.ToInteger()
		if err != nil {
			return nil, false, err
		}
		out := make([]js.Value, n)
		for i := range out {
			k, err := r.ToValue(i)
			if err != nil {
				return nil, false, err
			}
			if out[i], err = v.GetKey(k); err != nil {
				return nil, false, err
			}
		}
		return out, true, nil
	}
	iterSym, err := r.Symbol("iterator")
	if err != nil {
		return nil, false, err
	}
	method, err := v.GetKey(iterSym)
	if err != nil || !method.IsFunction() {
		return nil, false, err
	}
	it, err := method.Call(v)
	if err != nil || !it.IsObject() {
		return nil, false, err
	}
	next, err := it.Get("next")
	if err != nil || !next.IsFunction() {
		return nil, false, err
	}
	var out []js.Value
	for {
		res, err := next.Call(it)
		if err != nil || !res.IsObject() {
			return nil, false, err
		}
		done, err := res.Get("done")
		if err != nil {
			return nil, false, err
		}
		if done.ToBoolean() {
			return out, true, nil
		}
		val, err := res.Get("value")
		if err != nil {
			return nil, false, err
		}
		out = append(out, val)
	}
}

// transferList is GetTransferList: postMessage's second argument, a transfer list or { transfer }.
func (b *state) transferList(v js.Value) ([]js.Value, error) {
	if v.IsNullish() {
		return nil, nil
	}
	if !v.IsObject() {
		return nil, b.nativeError("TypeError", "ERR_INVALID_ARG_TYPE", "Optional transferList argument must be an iterable")
	}
	list, ok, err := b.readIterable(v)
	if err != nil || ok {
		return list, err
	}
	opt, err := v.Get("transfer")
	if err != nil || opt.IsUndefined() {
		return nil, err
	}
	if list, ok, err = b.readIterable(opt); err != nil {
		return nil, err
	}
	if !ok {
		return nil, b.nativeError("TypeError", "ERR_INVALID_ARG_TYPE", "Optional options.transfer argument must be an iterable")
	}
	return list, nil
}

// postMessage is MessagePort::PostMessage: the message serialized even when the port is closed or
// detached, then dispatched to the group; false when nothing receives it.
func (b *state) postMessage(p *port, obj js.Value, value js.Value, list []js.Value) (js.Value, error) {
	m, err := b.serialize(value, list, obj)
	if p == nil || p.closing {
		if err == errSilent {
			err = nil
		}
		return js.Value{}, err
	}
	if err != nil {
		if err == errSilent {
			return js.Value{}, nil
		}
		return js.Value{}, err
	}
	if p.data == nil || p.data.group == nil {
		return js.Value{}, nil
	}
	sent, warn, err := p.data.group.dispatch(p.data, m)
	if err != nil {
		return js.Value{}, nil
	}
	if warn != "" {
		if err := warning.Plain(b.r, warn); err != nil {
			return js.Value{}, err
		}
	}
	return b.r.ToValue(sent)
}

func binding(r *js.Runtime) (js.Value, error) {
	loop := eventloop.Get(r)
	if loop == nil {
		return js.Value{}, nerrors.Throw(r.NewError("Error", "messaging needs an event loop"))
	}
	b := &state{r: r, loop: loop}
	r.SetData(stateKey{}, b)
	syms, err := builtin.Binding(r, "symbols")
	if err != nil {
		return js.Value{}, err
	}
	for _, s := range []struct {
		dst  *js.Value
		name string
	}{
		{&b.oninit, "oninit"}, {&b.onclose, "handle_onclose"}, {&b.noMessage, "no_message_symbol"},
		{&b.kClone, "messaging_clone_symbol"}, {&b.kTransfer, "messaging_transfer_symbol"},
		{&b.kTransferLst, "messaging_transfer_list_symbol"}, {&b.kDeserialize, "messaging_deserialize_symbol"},
	} {
		if *s.dst, err = syms.Get(s.name); err != nil {
			return js.Value{}, err
		}
	}
	if b.transferMode, err = builtin.PrivateSymbol(r, "transfer_mode_private_symbol"); err != nil {
		return js.Value{}, err
	}
	if b.untransfer, err = builtin.PrivateSymbol(r, "untransferable_object_private_symbol"); err != nil {
		return js.Value{}, err
	}
	domexception, err := builtin.Require(r, "internal/per_context/domexception")
	if err != nil {
		return js.Value{}, err
	}
	if b.domException, err = domexception.Get("DOMException"); err != nil {
		return js.Value{}, err
	}
	perContext, err := builtin.Require(r, "internal/per_context/messageport")
	if err != nil {
		return js.Value{}, err
	}
	if b.emit, err = perContext.Get("emitMessage"); err != nil {
		return js.Value{}, err
	}
	undef := js.Value{}
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}

	channel, err := r.NewConstructor("MessageChannel", func(call js.FunctionCall) (js.Value, error) {
		if call.NewTarget.IsUndefined() {
			return undef, b.nativeError("TypeError", "ERR_CONSTRUCT_CALL_REQUIRED", "Cannot call constructor without `new`")
		}
		p1, err := b.newPort(nil)
		if err != nil {
			return undef, err
		}
		p2, err := b.newPort(nil)
		if err != nil {
			return undef, p1.close(undef)
		}
		g := &siblingGroup{}
		g.entangle(p1.data)
		g.entangle(p2.data)
		if err := call.This.Set("port1", p1.wrap.Object()); err != nil {
			return undef, err
		}
		return undef, call.This.Set("port2", p2.wrap.Object())
	})
	if err != nil {
		return js.Value{}, err
	}
	if err := o.Set("MessageChannel", channel); err != nil {
		return js.Value{}, err
	}

	// MessagePort, over HandleWrap's close, ref, unref and hasRef and AsyncWrap's getAsyncId.
	handleProto, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	handleMethods := []struct {
		name string
		fn   func(p *port, call js.FunctionCall) (js.Value, error)
	}{
		{"close", func(p *port, call js.FunctionCall) (js.Value, error) { return undef, p.close(call.Argument(0)) }},
		{"hasRef", func(p *port, _ js.FunctionCall) (js.Value, error) {
			return r.ToValue(!p.closing && p.handle.HasRef())
		}},
		{"ref", func(p *port, _ js.FunctionCall) (js.Value, error) {
			if !p.closing {
				p.handle.Ref()
			}
			return undef, nil
		}},
		{"unref", func(p *port, _ js.FunctionCall) (js.Value, error) {
			p.handle.Unref()
			return undef, nil
		}},
		{"getAsyncId", func(p *port, _ js.FunctionCall) (js.Value, error) { return r.ToValue(p.wrap.ID) }},
	}
	illegal := func() error { return nerrors.Throw(r.NewError("TypeError", "Illegal invocation")) }
	method := func(fn func(p *port, call js.FunctionCall) (js.Value, error)) js.Func {
		return func(call js.FunctionCall) (js.Value, error) {
			p := b.portOf(call.This)
			if p == nil {
				return undef, illegal()
			}
			return fn(p, call)
		}
	}
	for _, m := range handleMethods {
		f, err := r.NewMethod(m.name, 0, method(m.fn))
		if err != nil {
			return js.Value{}, err
		}
		if err := handleProto.DefineDataProperty(m.name, f, true, true, true); err != nil {
			return js.Value{}, err
		}
	}
	portCtor, err := r.NewConstructor("MessagePort", func(js.FunctionCall) (js.Value, error) {
		return undef, b.nativeError("TypeError", "ERR_CONSTRUCT_CALL_INVALID", "Constructor cannot be called")
	})
	if err != nil {
		return js.Value{}, err
	}
	if b.proto, err = portCtor.Get("prototype"); err != nil {
		return js.Value{}, err
	}
	if err := goutil.DropConstructor(b.proto); err != nil {
		return js.Value{}, err
	}
	if err := b.proto.SetPrototype(handleProto); err != nil {
		return js.Value{}, err
	}
	portMethods := []struct {
		name string
		fn   func(call js.FunctionCall) (js.Value, error)
	}{
		{"postMessage", func(call js.FunctionCall) (js.Value, error) {
			if len(call.Arguments) == 0 {
				return undef, b.nativeError("TypeError", "ERR_MISSING_ARGS", "Not enough arguments to MessagePort.postMessage")
			}
			list, err := b.transferList(call.Argument(1))
			if err != nil {
				return undef, err
			}
			return b.postMessage(b.portOf(call.This), call.This, call.Argument(0), list)
		}},
		{"start", func(call js.FunctionCall) (js.Value, error) {
			p := b.portOf(call.This)
			if p == nil {
				return undef, illegal()
			}
			if p.data != nil {
				p.receiving = true
				if p.data.queued() > 0 {
					p.trigger()
				}
			}
			return undef, nil
		}},
	}
	for _, m := range portMethods {
		f, err := r.NewMethod(m.name, 0, m.fn)
		if err != nil {
			return js.Value{}, err
		}
		if err := b.proto.DefineDataProperty(m.name, f, true, true, true); err != nil {
			return js.Value{}, err
		}
	}
	if err := goutil.ConstructorLast(b.proto, portCtor); err != nil {
		return js.Value{}, err
	}
	if err := o.Set("MessagePort", portCtor); err != nil {
		return js.Value{}, err
	}

	fns := []struct {
		name string
		fn   js.Func
	}{
		{"exposeLazyDOMExceptionProperty", func(call js.FunctionCall) (js.Value, error) {
			return undef, call.Argument(0).SetLazyDataProperty("DOMException", func() (js.Value, error) {
				return b.domException, nil
			}, false)
		}},
		{"stopMessagePort", func(call js.FunctionCall) (js.Value, error) {
			if p := b.portOf(call.Argument(0)); p != nil && p.data != nil {
				p.receiving = false
			}
			return undef, nil
		}},
		{"checkMessagePort", func(call js.FunctionCall) (js.Value, error) {
			return r.ToValue(b.portOf(call.Argument(0)) != nil)
		}},
		{"drainMessagePort", func(call js.FunctionCall) (js.Value, error) {
			if p := b.portOf(call.Argument(0)); p != nil {
				return undef, p.onMessage(true)
			}
			return undef, nil
		}},
		{"receiveMessageOnPort", func(call js.FunctionCall) (js.Value, error) {
			p := b.portOf(call.Argument(0))
			if p == nil {
				return undef, b.nativeError("TypeError", "ERR_INVALID_ARG_TYPE", `The "port" argument must be a MessagePort instance`)
			}
			if p.data == nil {
				return b.noMessage, nil
			}
			m, err := p.receive(true)
			if err != nil {
				return undef, err
			}
			if m == nil {
				return b.noMessage, nil
			}
			v, _, err := b.deserialize(m, false)
			if err == errSilent {
				return undef, nil
			}
			return v, err
		}},
		{"moveMessagePortToContext", func(call js.FunctionCall) (js.Value, error) {
			p := b.portOf(call.Argument(0))
			if p == nil {
				return undef, b.nativeError("TypeError", "ERR_INVALID_ARG_TYPE", `The "port" argument must be a MessagePort instance`)
			}
			if p.closing {
				return undef, b.nativeError("Error", "ERR_CLOSED_MESSAGE_PORT", "Cannot send data on closed MessagePort")
			}
			if ctx := call.Argument(1); !ctx.IsObject() || !builtin.IsContextified(r, ctx) {
				return undef, b.nativeError("TypeError", "ERR_INVALID_ARG_TYPE", "Invalid context argument")
			}
			var data *portData
			if !p.detached() {
				data = p.detach()
				if err := p.close(undef); err != nil {
					return undef, err
				}
			}
			target, err := b.newPort(data)
			if err != nil {
				return undef, err
			}
			return target.wrap.Object(), nil
		}},
		{"setDeserializerCreateObjectFunction", func(call js.FunctionCall) (js.Value, error) {
			b.createObject = call.Argument(0)
			return undef, nil
		}},
		{"broadcastChannel", func(call js.FunctionCall) (js.Value, error) {
			name := call.Argument(0).String()
			p, err := b.newPort(nil)
			if err != nil {
				return undef, err
			}
			groupsMu.Lock()
			g := groups[name]
			if g == nil {
				g = &siblingGroup{name: name}
				groups[name] = g
			}
			g.entangle(p.data)
			groupsMu.Unlock()
			return p.wrap.Object(), nil
		}},
		// structuredClone(value, options) takes the options webidl converted, their transfer an array.
		{"structuredClone", func(call js.FunctionCall) (js.Value, error) {
			options := call.Argument(1)
			transfer, err := options.Get("transfer")
			if err != nil {
				return undef, err
			}
			list, _, err := b.readIterable(transfer)
			if err != nil {
				return undef, err
			}
			m, err := b.serialize(call.Argument(0), list, undef)
			if err == nil {
				var v js.Value
				if v, _, err = b.deserialize(m, false); err == nil {
					return v, nil
				}
			}
			if err == errSilent {
				return undef, nil
			}
			return undef, err
		}},
	}
	for _, f := range fns {
		if err := goutil.SetMethod(r, o, f.name, f.fn); err != nil {
			return js.Value{}, err
		}
	}
	return o, o.Set("DOMException", b.domException)
}

// workerBinding is internalBinding('worker') for the main thread: no environment message port, no
// resource limits (a worker's context alone has them). Worker threads are not run yet: Worker is
// absent.
func workerBinding(r *js.Runtime) (js.Value, error) {
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	err = goutil.SetFunc(r, o, "getEnvMessagePort", func(js.FunctionCall) (js.Value, error) { return js.Value{}, nil })
	if err != nil {
		return js.Value{}, err
	}
	for _, kv := range []struct {
		k string
		v any
	}{{"threadId", 0}, {"isMainThread", true}, {"isInternalThread", false}, {"ownsProcessState", true},
		{"kMaxYoungGenerationSizeMb", 0}, {"kMaxOldGenerationSizeMb", 1}, {"kCodeRangeSizeMb", 2},
		{"kStackSizeMb", 3}, {"kTotalResourceLimitCount", 4}} {
		if err := o.Set(kv.k, kv.v); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}
