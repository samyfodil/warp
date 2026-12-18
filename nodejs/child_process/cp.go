package child_process

import (
	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/events"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// node 23.11.1's lib/child_process.js, lib/internal/child_process.js,
// lib/internal/child_process/serialization.js and lib/internal/socket_list.js in Go. Each function
// runs in the frame node's has (goutil.Run), moved to each of its operations that can throw or run
// JavaScript, at the operation's line and column in node's file, so what they throw shows node's
// stack. They read and call what node's code does, in its order.

const (
	socketListScript    = "node:internal/socket_list"
	internalScript      = "node:internal/child_process"
	serializationScript = "node:internal/child_process/serialization"
	publicScript        = "node:child_process"
)

func init() {
	builtin.RegisterInternal("internal/socket_list", loadSocketList)
	builtin.RegisterInternal("internal/child_process", loadInternalChildProcess)
	builtin.RegisterInternal("internal/child_process/serialization", loadSerialization)
	builtin.RegisterInternal("child_process", loadChildProcess)
}

type cpKey struct{}

// cpMod is what the child_process modules share in a Runtime.
type cpMod struct {
	r  *js.Runtime
	l  *goutil.Lib
	fl *goutil.Frames // node:internal/socket_list's

	eventEmitter js.Value

	// internal/socket_list's
	socketListSend, socketListReceive js.Value
	slMethods                         map[string]js.Value
	slExitT, slOnCloseT, slOnReplyT   *js.FunctionTemplate
	slCountT, slOnEmptyT, slMsgT      *js.FunctionTemplate
	slAddCloseT                       *js.FunctionTemplate

	// internal/child_process's
	fi                                          *goutil.Frames
	asr                                         js.FrameSite
	errnoException, net, dgram, inspect, dc     js.Value
	processCtor, writeWrap, pipe, tcp, tty, udp js.Value
	pipeSocket, pipeIPC, ownerSymbol            js.Value
	convertToValidSignal, spawnSyncBinding      js.Value
	kStateSymbol, cpChannel, proc               js.Value
	isArray, reduce, slice, nop                 js.Value
	reflectApply, reflectGet, uint8Array        js.Value
	symbolDispose                               js.Value
	kChannelHandle, kIsUsedAsStdio              js.Value
	kPendingMessages                            js.Value
	childProcess, cpProto, control              js.Value
	handleConversion, serialization             js.Value
	freeParser, httpParser                      js.Value
	fn, cpMethods, ctlMethods                   map[string]js.Value
	uv                                          struct{ eacces, eagain, einval, emfile, enfile, enoent, enosys, esrch float64 }
	onexitT, stdioCloseT, reducerT, emitT       *js.FunctionTemplate
	chGetT, chSetT, onreadT, internalMsgT       *js.FunctionTemplate
	newListenerT, sendT, sendInnerT             *js.FunctionTemplate
	disconnectT, disconnectInnerT, gotEmitT     *js.FunctionTemplate
	flushPendingT, sendErrorT, writeErrorT      *js.FunctionTemplate
	writeDoneT, finishT, gotListenT, gotBindT   *js.FunctionTemplate

	// internal/child_process/serialization's
	fs                                     *goutil.Frames
	buffer, jsonParse, jsonStringify       js.Value
	split, subarray                        js.Value
	kMessageBuffer, kMessageBufferSize     js.Value
	kJSONBuffer, kStringDecoder            js.Value
	cpSerializer, cpDeserializer, genBrand js.Value
	parseJSON, parseJSONProto              js.Value
	parseAdvanced, parseAdvancedProto      js.Value
	serAdvanced, serJSON                   js.Value

	// child_process's
	fp                                                    *goutil.Frames
	debug                                                 *builtin.Debug
	isZOS                                                 bool
	cpExports, internalExports, promisifyCustom           js.Value
	getSystemErrorName, kEmptyObject, bufferCtor          js.Value
	abortError, genericNodeError, getValidatedPath        js.Value
	clearTimeout, setTimeout, addAbortListener            js.Value
	includes, join, lastIndexOf, pushApply, sort          js.Value
	splice, unshift, objectAssign, hasOwn, regExpExec     js.Value
	stringSlice, toUpperCase, promiseWithResolvers        js.Value
	pubFn                                                 map[string]js.Value
	units                                                 []uint16
	promisifiedT, promisifyCbT, onNewListenerT            *js.FunctionTemplate
	onRemoveListenerT, delayedKillT, onStdoutT, onStderrT *js.FunctionTemplate
	exithandlerT, errorhandlerT, spawnTimeoutT            *js.FunctionTemplate
	spawnExitT, onAbortT                                  *js.FunctionTemplate
}

func cpOf(r *js.Runtime) (*cpMod, error) {
	if m, ok := r.Data(cpKey{}).(*cpMod); ok {
		return m, nil
	}
	m := &cpMod{r: r, l: goutil.NewLib(r), fl: goutil.NewFrames(r, socketListScript)}
	m.l.Body = func(fn js.Value) js.Func {
		if b, ok := events.Method(r, fn); ok {
			return b
		}
		return nil
	}
	ee, err := builtin.Require(r, "events")
	if err := keepValue(&m.eventEmitter, ee, err); err != nil {
		return nil, err
	}
	r.SetData(cpKey{}, m)
	return m, nil
}

func keepValue(dst *js.Value, v js.Value, err error) error {
	if err == nil {
		*dst = v.Keep()
	}
	return err
}

// run runs body as the function name of the file whose frames f are, called on this, at line:col;
// callee is the function, the zero Value for one no script sees.
func (m *cpMod) run(f *goutil.Frames, name string, line, col int, this, callee js.Value, body func(x *goutil.Run) js.Value) (js.Value, error) {
	return m.l.In(f, name, line, col, this, callee, body)
}

// construct runs body as the constructor of the class name of the file whose frames f are, at
// line:col.
func (m *cpMod) construct(f *goutil.Frames, name string, line, col int, body func(x *goutil.Run) js.Value) (out js.Value, err error) {
	x := &goutil.Run{L: m.l, F: f, Name: name, Ctor: true}
	err = f.Construct(name, line, col, js.Value{}, func() error {
		out = body(x)
		return x.Err
	})
	return out, err
}

// newCode is `new codes[code](...args)` at line:col.
func (m *cpMod) newCode(x *goutil.Run, line, col int, code string, args ...js.Value) js.Value {
	return x.Do(line, col, func() (js.Value, error) { return nerrors.New(m.r, "", code, args...) })
}

// classMethods defines each method on proto as class syntax does: not enumerable, no constructor.
func (m *cpMod) classMethods(proto js.Value, dst map[string]js.Value, methods []classMethod) error {
	for _, cm := range methods {
		fn, err := m.r.NewScopedMethod(cm.name, cm.length, cm.body)
		if err != nil {
			return err
		}
		fn = fn.Keep()
		dst[cm.name] = fn
		if err := goutil.AddBody(m.r, fn, cm.body); err != nil {
			return err
		}
		if err := proto.DefineDataProperty(cm.name, fn, true, false, true); err != nil {
			return err
		}
	}
	return nil
}

type classMethod struct {
	name   string
	length int
	body   js.Func
}

// class makes name, a class extending EventEmitter whose constructor is init, with methods.
func (m *cpMod) class(name string, length int, init js.Func, dst map[string]js.Value, methods []classMethod) (js.Value, error) {
	c, err := goutil.Subclass(m.r, name, length, m.eventEmitter, m.r.NewScopedFunction, init)
	if err != nil {
		return js.Value{}, err
	}
	c = c.Keep()
	proto, err := c.Get("prototype")
	if err != nil {
		return js.Value{}, err
	}
	return c, m.classMethods(proto, dst, methods)
}

// exports sets module.exports to an object of the names and values in pairs.
func (m *cpMod) exports(module js.Value, kv ...any) error {
	exports, err := m.r.NewObject()
	if err != nil {
		return err
	}
	for i := 0; i < len(kv); i += 2 {
		if err := m.l.Define(exports, kv[i].(string), kv[i+1].(js.Value)); err != nil {
			return err
		}
	}
	return module.Set("exports", exports)
}
