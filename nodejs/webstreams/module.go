package webstreams

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/webidl"
	"github.com/samyfodil/warp/nodejs/require"
)

func (m *realm) init() error {
	r := m.r
	intrinsics := []struct {
		dst  *js.Value
		path []string
	}{
		{&m.arrayBuffer, []string{"ArrayBuffer"}},
		{&m.uint8Array, []string{"Uint8Array"}},
		{&m.dataView, []string{"DataView"}},
		{&m.reflectHas, []string{"Reflect", "has"}},
	}
	for _, in := range intrinsics {
		v, err := m.intrinsic(in.path...)
		if err != nil {
			return err
		}
		*in.dst = v
	}
	var err error
	if m.null, err = r.ToValue(nil); err != nil {
		return err
	}
	if m.fulfilled, err = m.resolved(js.Value{}); err != nil {
		return err
	}
	m.typedArrays = map[string]typedArray{}
	for _, t := range typedArrayNames {
		ctor, err := r.Get(t.name)
		if err != nil {
			return err
		}
		if ctor.IsFunction() {
			m.typedArrays[t.name] = typedArray{ctor: ctor, size: t.size}
		}
	}
	u8proto, err := m.intrinsic("Uint8Array", "prototype")
	if err != nil {
		return err
	}
	taProto, err := u8proto.Prototype()
	if err != nil {
		return err
	}
	gopd, err := m.intrinsic("Object", "getOwnPropertyDescriptor")
	if err != nil {
		return err
	}
	tag, err := r.Symbol("toStringTag")
	if err != nil {
		return err
	}
	desc, err := gopd.Call(js.Value{}, taProto, tag)
	if err != nil {
		return err
	}
	if m.typedArrayTag, err = desc.Get("get"); err != nil {
		return err
	}
	if m.closeSentinel, err = r.NewObject(); err != nil {
		return err
	}
	for _, fns := range []map[string]js.Func{m.readableFns(), m.teeFns(), m.pipeFns(), m.fromFns(), m.iterFns(), m.writableFns(), m.transformFns(), m.apiFns(), m.transferFns()} {
		if err := m.defineFns(fns); err != nil {
			return err
		}
	}
	// A pull's end clears the controller's pulling flag in the job queue's machine code, unless it is
	// to pull again.
	for _, id := range []fnID{fnDefaultPulled, fnBytePulled} {
		data := js.FastPathData{Values: []js.Value{r.Number(fFlags), r.Number(dcPulling), r.Number(dcPullAgain)}}
		if err := r.SetFastPath(m.fn(id), js.FastFieldBits, data); err != nil {
			return err
		}
	}
	// A readable controller's start likewise, when it is not to pull.
	for _, id := range []fnID{fnDefaultStarted, fnByteStarted} {
		data := js.FastPathData{Values: []js.Value{r.Number(fFlags), r.Number(dcStarted), r.Number(dcCloseRequested),
			r.Number(fStream), r.Number(stateMask), r.Number(stateReadable), r.Number(fReader), r.Number(fReqCount), r.Number(fHWM)}}
		if err := r.SetFastPath(m.fn(id), js.FastStreamStarted, data); err != nil {
			return err
		}
	}
	// A writable controller's start when it has no write to start.
	data := js.FastPathData{Values: []js.Value{r.Number(fFlags), r.Number(wcStarted), r.Number(fStream),
		r.Number(fInFlightWrite), r.Number(stateMask), r.Number(wsErroring), r.Number(fQHead), r.Number(fQCount)}}
	if err := r.SetFastPath(m.fn(fnWritableStarted), js.FastWritableStarted, data); err != nil {
		return err
	}
	// A sink's write's end when it leaves the queue empty.
	data = js.FastPathData{Values: []js.Value{r.Number(fStream), r.Number(fInFlightWrite), r.Number(fCloseRequest),
		r.Number(fInFlightClose), r.Number(fFlags), r.Number(stateMask), r.Number(wsWritable), r.Number(wsBackpressure),
		r.Number(fQueue), r.Number(fQHead), r.Number(fQCount), r.Number(fQTotal), r.Number(fQSizes), r.Number(fHWM),
		r.Number(fWriter), r.Number(fReady)}}
	if err := r.SetFastPath(m.fn(fnSinkWrote), js.FastSinkWrote, data); err != nil {
		return err
	}
	// A sink's close's end for a writable stream whose closed promise no one asked for.
	data = js.FastPathData{Values: []js.Value{r.Number(fInFlightClose), r.Number(fFlags), r.Number(stateMask | wsClosedAsked),
		r.Number(wsWritable), r.Number(wsClosed), r.Number(fWriter), r.Number(fWriterClosed)}}
	if err := r.SetFastPath(m.fn(fnSinkClosed), js.FastSinkClosed, data); err != nil {
		return err
	}
	// A pipe's read once its writer is ready, from a readable side with an empty queue: a
	// TransformStream's, whose pull is the transform's.
	n := func(vs ...int) []js.Value {
		out := make([]js.Value, len(vs))
		for i, v := range vs {
			out[i] = r.Number(float64(v))
		}
		return out
	}
	data = js.FastPathData{Values: append(n(fFlags, stShuttingDown, fReader, fStream, stateMask, stateReadable, rsBytes,
		rsDisturbed, fController, fQHead, fQCount, fRequests, fReqCount, dcCloseRequested, dcStarted, dcPulling,
		dcPullAgain, fAlgorithm, algTSSourcePull, fAlgoThis, fBackpressureChange, tsBackpressure, tsBackpressureSet),
		m.fn(fnDefaultPulled), m.fn(fnDefaultPullFailed))}
	if err := r.SetFastPath(m.fn(fnPipeReady), js.FastPipeRead, data); err != nil {
		return err
	}
	for _, def := range []func() error{m.defineReadable, m.defineAsyncIterator, m.defineReadableMethods, m.defineWritable, m.defineTransform, m.defineStrategies, m.defineInspect, m.defineTransfer} {
		if err := def(); err != nil {
			return err
		}
	}
	return nil
}

// Exports is what node's stream/web exports.
func Exports(r *js.Runtime) (js.Value, error) {
	m, err := get(r)
	if err != nil {
		return js.Value{}, err
	}
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	for _, c := range m.classes() {
		if err := o.Set(c.Name, c.Ctor); err != nil {
			return js.Value{}, err
		}
	}
	for _, e := range extraExports {
		v, err := e.get(r)
		if err != nil {
			return js.Value{}, err
		}
		if err := o.Set(e.name, v); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

var extraExports []struct {
	name string
	get  func(*js.Runtime) (js.Value, error)
}

// RegisterExport adds an interface stream/web exports that another package defines (the encoding
// and compression streams, which are built on these).
func RegisterExport(name string, get func(*js.Runtime) (js.Value, error)) {
	extraExports = append(extraExports, struct {
		name string
		get  func(*js.Runtime) (js.Value, error)
	}{name, get})
}

func (m *realm) classes() []*webidl.Class {
	return []*webidl.Class{m.readableStream, m.defaultReader, m.byobReader, m.byobRequest, m.byteController,
		m.defaultController, m.transformStream, m.transformController, m.writableStream, m.writer,
		m.writableController, m.byteLengthStrategy, m.countStrategy}
}

// moduleExports maps the module ids node's own code requires the streams by to what each exports:
// the classes, and the constructors a transferred stream's deserializeInfo names.
var moduleExports = map[string][]string{
	"internal/webstreams/readablestream": {"ReadableStream", "ReadableStreamDefaultReader", "ReadableStreamBYOBReader",
		"ReadableStreamBYOBRequest", "ReadableByteStreamController", "ReadableStreamDefaultController",
		"TransferredReadableStream"},
	"internal/webstreams/writablestream": {"WritableStream", "WritableStreamDefaultWriter", "WritableStreamDefaultController",
		"TransferredWritableStream"},
	"internal/webstreams/transformstream":   {"TransformStream", "TransformStreamDefaultController", "TransferredTransformStream"},
	"internal/webstreams/queuingstrategies": {"ByteLengthQueuingStrategy", "CountQueuingStrategy"},
	"internal/webstreams/transfer":          {"CloneableDOMException", "InternalCloneableDOMException"},
}

// moduleExport is the value moduleExports names.
func (m *realm) moduleExport(name string) (js.Value, error) {
	for _, c := range m.classes() {
		if c.Name == name {
			return c.Ctor, nil
		}
	}
	v, _, err := m.transferExport(name)
	return v, err
}

func init() {
	require.RegisterCoreModule("stream/web", func(r *js.Runtime, module js.Value) error {
		exports, err := Exports(r)
		if err != nil {
			return err
		}
		return module.Set("exports", exports)
	})
	for id, names := range moduleExports {
		require.RegisterCoreModule(id, func(r *js.Runtime, module js.Value) error {
			m, err := get(r)
			if err != nil {
				return err
			}
			o, err := r.NewObject()
			if err != nil {
				return err
			}
			for _, n := range names {
				v, err := m.moduleExport(n)
				if err != nil {
					return err
				}
				if err := o.Set(n, v); err != nil {
					return err
				}
			}
			return module.Set("exports", o)
		})
	}
}
