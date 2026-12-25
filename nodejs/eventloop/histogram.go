package eventloop

import (
	"math"
	"math/big"
	"slices"
	"strconv"
	"sync"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/hdrhistogram"
	nodehost "github.com/samyfodil/warp/nodejs/internal/host"
)

// internalBinding('performance')'s Histogram and createELDHistogram (src/histogram.cc): the handle
// of a RecordableHistogram, and of monitorEventLoopDelay's histogram, whose libuv timer records the
// loop's delay. A handle's clone (postMessage, structuredClone) shares its histogram, as node's
// HistogramTransferData shares one Histogram; the delay monitor's clones to a plain Histogram.

// histogram is node's Histogram (src/histogram.h): the values, how many were recorded and how many
// fell out of range, and recordDelta's last time.
type histogram struct {
	mu      sync.Mutex
	hdr     *hdrhistogram.Histogram
	count   uint64
	exceeds uint64
	prev    uint64
}

func (h *histogram) record(v int64) {
	if h.hdr.Record(v) {
		h.count++
	} else {
		h.exceeds++
	}
}

func (h *histogram) recordDelta() {
	h.mu.Lock()
	defer h.mu.Unlock()
	now := uint64(nodehost.Hrtime())
	if h.prev > 0 {
		h.record(int64(now - h.prev))
	}
	h.prev = now
}

func (h *histogram) reset() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.hdr.Reset()
	h.count, h.exceeds, h.prev = 0, 0, 0
}

// histogramHandle is a HistogramBase: the binding's Histogram.
type histogramHandle struct{ h *histogram }

func (b *histogramHandle) hist() *histogram { return b.h }

// Clone is HistogramBase::CloneForMessaging: a handle over the same histogram.
func (b *histogramHandle) Clone(r *js.Runtime) (js.Value, error) { return newHistogramHandle(r, b.h) }

// Handle wrap states (HandleWrap::state_).
const (
	handleOpen = iota
	handleClosing
	handleClosed
)

// intervalHistogram is an IntervalHistogram: a HandleWrap over a libuv timer that records the
// delay between its firings, every interval ms once started.
type intervalHistogram struct {
	h        *histogram
	loop     *EventLoop
	wrap     *AsyncWrap
	timer    uvTimer
	interval float64
	enabled  bool
	state    int
	untrack  func()
}

func (ih *intervalHistogram) hist() *histogram { return ih.h }

// Clone is IntervalHistogram::CloneForMessaging: a plain handle over the same histogram.
func (ih *intervalHistogram) Clone(r *js.Runtime) (js.Value, error) {
	return newHistogramHandle(r, ih.h)
}

func (ih *intervalHistogram) start(reset bool) {
	if ih.enabled || ih.state != handleOpen {
		return
	}
	ih.enabled = true
	if reset {
		ih.h.reset()
	}
	ih.loop.startTimer(&ih.timer, ih.interval, ih.interval)
	ih.timer.refed = false
}

func (ih *intervalHistogram) stop() {
	if !ih.enabled || ih.state != handleOpen {
		return
	}
	ih.enabled = false
	ih.loop.stopTimer(&ih.timer)
}

// close is HandleWrap::Close: the timer stops now; the close callback, if any, runs in the closing
// phase.
func (ih *intervalHistogram) close(cb js.Value) {
	if ih.state != handleOpen {
		return
	}
	ih.state = handleClosing
	ih.loop.stopTimer(&ih.timer)
	if cb.IsFunction() {
		cb = cb.Keep()
	}
	w := ih.wrap
	ih.loop.Closing(func() error {
		ih.state = handleClosed
		ih.untrack()
		if cb.IsFunction() {
			if _, err := ih.loop.MakeCallback(w, w.Object(), cb); err != nil {
				return err
			}
		}
		return ih.loop.EmitDestroy(w.ID)
	})
}

func (ih *intervalHistogram) hasRef() bool { return ih.state != handleClosed && ih.timer.refed }

type histogramImpl interface{ hist() *histogram }

// histogramClass is a histogram handle class's prototype and the methods each instance holds as
// its own, as node's instance templates give them.
type histogramClass struct {
	proto js.Value
	own   []namedFn
}

type namedFn struct {
	name string
	fn   js.Value
}

type namedFunc struct {
	name string
	fn   js.Func
}

type (
	histogramKey         struct{}
	intervalHistogramKey struct{}
)

func (c *histogramClass) init(obj js.Value) error {
	for _, m := range c.own {
		if err := obj.Set(m.name, m.fn); err != nil {
			return err
		}
	}
	return nil
}

func newHistogramHandle(r *js.Runtime, h *histogram) (js.Value, error) {
	if r.Data(histogramKey{}) == nil {
		if _, err := builtin.Binding(r, "performance"); err != nil {
			return js.Value{}, err
		}
	}
	c := r.Data(histogramKey{}).(*histogramClass)
	obj, err := r.NewHostObject(c.proto, &histogramHandle{h: h})
	if err != nil {
		return js.Value{}, err
	}
	return obj, c.init(obj)
}

// assertionFailed is a failed CHECK in node's C++ (CheckFailed), which aborts the process; without
// a loop, an Error r throws.
func assertionFailed(r *js.Runtime, function, fileLine, expr string) error {
	if loop := Get(r); loop != nil {
		return loop.CheckFailed(function, fileLine, expr)
	}
	return nerrors.Throw(r.NewError("Error", "Assertion failed: "+expr))
}

// int64Of is a Number's or a BigInt's value as node reads it (Integer::Value, BigInt::Int64Value):
// a BigInt's low 64 bits, and whether that is all of it.
func int64Of(v js.Value) (int64, bool) {
	if v.IsBigInt() {
		n := v.ToBigInt()
		if n.IsInt64() {
			return n.Int64(), true
		}
		low := new(big.Int).Mod(n, new(big.Int).Lsh(big.NewInt(1), 64))
		return int64(low.Uint64()), false
	}
	f, _ := v.ToNumber()
	return int64(f), true
}

// histogramClasses is the binding's Histogram constructor and createELDHistogram.
func histogramClasses(r *js.Runtime) (js.Value, js.Value, error) {
	prim, err := builtin.Primordials(r)
	if err != nil {
		return js.Value{}, js.Value{}, err
	}
	mapSet, err := prim.Get("MapPrototypeSet")
	if err != nil {
		return js.Value{}, js.Value{}, err
	}
	mapSet = mapSet.Keep()
	impl := func(f func(h *histogram, call js.FunctionCall) (js.Value, error)) js.Func {
		return func(call js.FunctionCall) (js.Value, error) {
			d, _ := r.HostData(call.This)
			hi, ok := d.(histogramImpl)
			if !ok {
				return js.Value{}, nil
			}
			return f(hi.hist(), call)
		}
	}
	locked := func(f func(h *histogram) any) js.Func {
		return impl(func(h *histogram, _ js.FunctionCall) (js.Value, error) {
			h.mu.Lock()
			v := f(h)
			h.mu.Unlock()
			if n, ok := v.(*big.Int); ok {
				return r.NewBigInt(n)
			}
			return r.ToValue(v)
		})
	}
	// percentile is the percentile HistogramImpl's GetPercentile (method, at line) reads, which
	// Histogram::Percentile checks.
	percentile := func(call js.FunctionCall, method, line string) (float64, error) {
		if !call.Argument(0).IsNumber() {
			return 0, assertionFailed(r, "static void node::HistogramImpl::"+method+"(const v8::FunctionCallbackInfo<v8::Value>&)",
				"../src/histogram.cc:"+line, "args[0]->IsNumber()")
		}
		p, _ := call.Argument(0).ToNumber()
		const fn = "int64_t node::Histogram::Percentile(double) const"
		switch {
		case !(p > 0):
			return 0, assertionFailed(r, fn, "../src/histogram-inl.h:56", "(percentile) > (0)")
		case !(p <= 100):
			return 0, assertionFailed(r, fn, "../src/histogram-inl.h:57", "(percentile) <= (100)")
		}
		return p, nil
	}
	percentiles := func(bigint bool) js.Func {
		return impl(func(h *histogram, call js.FunctionCall) (js.Value, error) {
			m := call.Argument(0)
			type entry struct {
				p float64
				v int64
			}
			var entries []entry
			h.mu.Lock()
			h.hdr.Percentiles(func(p float64, v int64) { entries = append(entries, entry{p, v}) })
			h.mu.Unlock()
			for _, e := range entries {
				k, err := r.ToValue(e.p)
				if err != nil {
					return js.Value{}, err
				}
				var v js.Value
				if bigint {
					v, err = r.NewBigInt(big.NewInt(e.v))
				} else {
					v, err = r.ToValue(float64(e.v))
				}
				if err != nil {
					return js.Value{}, err
				}
				if _, err := r.Call(mapSet, js.Value{}, m, k, v); err != nil {
					return js.Value{}, err
				}
			}
			return js.Value{}, nil
		})
	}
	// HistogramImpl::AddMethods: the instance methods, then the prototype's.
	implOwn := []namedFunc{
		{"count", locked(func(h *histogram) any { return float64(h.count) })},
		{"exceeds", locked(func(h *histogram) any { return float64(h.exceeds) })},
		{"min", locked(func(h *histogram) any { return float64(h.hdr.Min()) })},
		{"max", locked(func(h *histogram) any { return float64(h.hdr.Max()) })},
		{"mean", locked(func(h *histogram) any { return h.hdr.Mean() })},
		{"stddev", locked(func(h *histogram) any { return h.hdr.Stddev() })},
		{"percentile", impl(func(h *histogram, call js.FunctionCall) (js.Value, error) {
			p, err := percentile(call, "GetPercentile", "525")
			if err != nil {
				return js.Value{}, err
			}
			h.mu.Lock()
			v := h.hdr.ValueAtPercentile(p)
			h.mu.Unlock()
			return r.ToValue(float64(v))
		})},
		{"reset", impl(func(h *histogram, _ js.FunctionCall) (js.Value, error) {
			h.reset()
			return js.Value{}, nil
		})},
	}
	implProto := []namedFunc{
		{"countBigInt", locked(func(h *histogram) any { return new(big.Int).SetUint64(h.count) })},
		{"exceedsBigInt", locked(func(h *histogram) any { return big.NewInt(int64(h.exceeds)) })},
		{"minBigInt", locked(func(h *histogram) any { return big.NewInt(h.hdr.Min()) })},
		{"maxBigInt", locked(func(h *histogram) any { return big.NewInt(h.hdr.Max()) })},
		{"percentileBigInt", impl(func(h *histogram, call js.FunctionCall) (js.Value, error) {
			p, err := percentile(call, "GetPercentileBigInt", "535")
			if err != nil {
				return js.Value{}, err
			}
			h.mu.Lock()
			v := h.hdr.ValueAtPercentile(p)
			h.mu.Unlock()
			return r.NewBigInt(big.NewInt(v))
		})},
		{"percentiles", percentiles(false)},
		{"percentilesBigInt", percentiles(true)},
	}
	newClass := func(ctor js.Value, own []namedFunc, proto []namedFunc) (*histogramClass, error) {
		p, err := ctor.Get("prototype")
		if err != nil {
			return nil, err
		}
		if err := goutil.DropConstructor(p); err != nil {
			return nil, err
		}
		c := &histogramClass{proto: p.Keep()}
		for _, m := range own {
			f, err := r.NewScopedFunction(m.name, m.fn)
			if err != nil {
				return nil, err
			}
			c.own = append(c.own, namedFn{m.name, f.Keep()})
		}
		for _, m := range proto {
			if err := goutil.SetScopedFunc(r, p, m.name, m.fn); err != nil {
				return nil, err
			}
		}
		return c, goutil.ConstructorLast(p, ctor)
	}

	// HistogramBase: record and recordDelta on each instance, add on the prototype.
	var base *histogramClass
	baseCtor, err := r.NewScopedAPIConstructor("Histogram", func(call js.FunctionCall) (js.Value, error) {
		const fn = "static void node::HistogramBase::New(const v8::FunctionCallbackInfo<v8::Value>&)"
		for i, arg := range []string{"args[0]", "args[1]"} {
			if a := call.Argument(i); !a.IsNumber() && !a.IsBigInt() {
				return js.Value{}, assertionFailed(r, fn, "../src/histogram.cc:"+strconv.Itoa(252+i),
					"!(!"+arg+"->IsNumber()) || ("+arg+"->IsBigInt())")
			}
		}
		fig := call.Argument(2)
		f, _ := fig.ToNumber()
		if !fig.IsNumber() || f < 0 || f > 1<<32-1 || f != float64(int64(f)) {
			return js.Value{}, assertionFailed(r, fn, "../src/histogram.cc:254", "args[2]->IsUint32()")
		}
		lowest, _ := int64Of(call.Argument(0))
		highest, _ := int64Of(call.Argument(1))
		hdr, ok := hdrhistogram.New(lowest, highest, int32(uint32(f)))
		if !ok {
			return js.Value{}, assertionFailed(r, "node::Histogram::Histogram(const Options&)", "../src/histogram.cc:31",
				"(0) == (hdr_init(options.lowest, options.highest, options.figures, &histogram))")
		}
		if err := r.SetHostData(call.This, &histogramHandle{h: &histogram{hdr: hdr}}); err != nil {
			return js.Value{}, err
		}
		return js.Value{}, base.init(call.This)
	})
	if err != nil {
		return js.Value{}, js.Value{}, err
	}
	baseOwn := append([]namedFunc{
		{"record", impl(func(h *histogram, call js.FunctionCall) (js.Value, error) {
			a := call.Argument(0)
			if !a.IsNumber() && !a.IsBigInt() {
				return js.Value{}, assertionFailed(r, "static void node::HistogramBase::Record(const v8::FunctionCallbackInfo<v8::Value>&)",
					"../src/histogram.cc:182", "!(!args[0]->IsNumber()) || (args[0]->IsBigInt())")
			}
			v, lossless := int64Of(a)
			if !lossless || v < 1 {
				e, err := nerrors.NewNativeError(r, "RangeError", "ERR_OUT_OF_RANGE", "value is out of range")
				return js.Value{}, nerrors.Throw(e, err)
			}
			h.mu.Lock()
			h.record(v)
			h.mu.Unlock()
			return js.Value{}, nil
		})},
		{"recordDelta", impl(func(h *histogram, _ js.FunctionCall) (js.Value, error) {
			h.recordDelta()
			return js.Value{}, nil
		})},
	}, implOwn...)
	baseProto := append([]namedFunc{
		{"add", impl(func(h *histogram, call js.FunctionCall) (js.Value, error) {
			d, _ := r.HostData(call.Argument(0))
			other, ok := d.(*histogramHandle)
			if !ok {
				return js.Value{}, assertionFailed(r, "static void node::HistogramBase::Add(const v8::FunctionCallbackInfo<v8::Value>&)",
					"../src/histogram.cc:213", "GetConstructorTemplate(env->isolate_data())->HasInstance(args[0])")
			}
			h.mu.Lock()
			o := other.h
			h.count += o.count
			h.exceeds += o.exceeds
			h.prev = max(h.prev, o.prev)
			dropped := h.hdr.Add(o.hdr)
			h.mu.Unlock()
			return r.ToValue(float64(dropped))
		})},
	}, implProto...)
	if base, err = newClass(baseCtor, baseOwn, baseProto); err != nil {
		return js.Value{}, js.Value{}, err
	}
	r.SetData(histogramKey{}, base)

	// IntervalHistogram: a HandleWrap (close, hasRef, ref, unref), itself an AsyncWrap.
	interval := func(f func(ih *intervalHistogram, call js.FunctionCall) (js.Value, error)) js.Func {
		return func(call js.FunctionCall) (js.Value, error) {
			d, _ := r.HostData(call.This)
			ih, ok := d.(*intervalHistogram)
			if !ok {
				return js.Value{}, nil
			}
			return f(ih, call)
		}
	}
	illegal := func(js.FunctionCall) (js.Value, error) {
		return js.Value{}, nerrors.Throw(r.NewError("TypeError", "Illegal constructor"))
	}
	asyncCtor, err := r.NewScopedAPIConstructor("AsyncWrap", illegal)
	if err != nil {
		return js.Value{}, js.Value{}, err
	}
	asyncProto, err := asyncCtor.Get("prototype")
	if err != nil {
		return js.Value{}, js.Value{}, err
	}
	for _, m := range []namedFunc{
		{"getAsyncId", interval(func(ih *intervalHistogram, _ js.FunctionCall) (js.Value, error) { return r.ToValue(ih.wrap.ID) })},
		{"asyncReset", interval(func(ih *intervalHistogram, call js.FunctionCall) (js.Value, error) {
			id := -1.0
			if v := call.Argument(1); v.IsNumber() {
				id, _ = v.ToNumber()
			}
			return js.Value{}, ih.wrap.Reset(call.Argument(0), id)
		})},
		{"getProviderType", interval(func(ih *intervalHistogram, _ js.FunctionCall) (js.Value, error) {
			return r.ToValue(ih.wrap.Provider)
		})},
	} {
		if err := goutil.SetScopedFunc(r, asyncProto, m.name, m.fn); err != nil {
			return js.Value{}, js.Value{}, err
		}
	}
	handleCtor, err := r.NewScopedAPIConstructor("HandleWrap", illegal)
	if err != nil {
		return js.Value{}, js.Value{}, err
	}
	handleProto, err := handleCtor.Get("prototype")
	if err != nil {
		return js.Value{}, js.Value{}, err
	}
	if err := handleProto.SetPrototype(asyncProto); err != nil {
		return js.Value{}, js.Value{}, err
	}
	for _, m := range []namedFunc{
		{"close", interval(func(ih *intervalHistogram, call js.FunctionCall) (js.Value, error) {
			ih.close(call.Argument(0))
			return js.Value{}, nil
		})},
		{"hasRef", interval(func(ih *intervalHistogram, _ js.FunctionCall) (js.Value, error) { return r.ToValue(ih.hasRef()) })},
		{"ref", interval(func(ih *intervalHistogram, _ js.FunctionCall) (js.Value, error) {
			if ih.state != handleClosed {
				ih.timer.refed = true
			}
			return js.Value{}, nil
		})},
		{"unref", interval(func(ih *intervalHistogram, _ js.FunctionCall) (js.Value, error) {
			if ih.state != handleClosed {
				ih.timer.refed = false
			}
			return js.Value{}, nil
		})},
	} {
		if err := goutil.SetScopedFunc(r, handleProto, m.name, m.fn); err != nil {
			return js.Value{}, js.Value{}, err
		}
	}
	intervalCtor, err := r.NewScopedAPIConstructor("Histogram", illegal)
	if err != nil {
		return js.Value{}, js.Value{}, err
	}
	intervalProto, err := intervalCtor.Get("prototype")
	if err != nil {
		return js.Value{}, js.Value{}, err
	}
	if err := intervalProto.SetPrototype(handleProto); err != nil {
		return js.Value{}, js.Value{}, err
	}
	intervalOwn := append(slices.Clip(implOwn),
		namedFunc{"start", interval(func(ih *intervalHistogram, call js.FunctionCall) (js.Value, error) {
			a := call.Argument(0)
			ih.start(a.IsBool() && a.ToBoolean())
			return js.Value{}, nil
		})},
		namedFunc{"stop", interval(func(ih *intervalHistogram, _ js.FunctionCall) (js.Value, error) {
			ih.stop()
			return js.Value{}, nil
		})},
	)
	ic, err := newClass(intervalCtor, intervalOwn, implProto)
	if err != nil {
		return js.Value{}, js.Value{}, err
	}
	r.SetData(intervalHistogramKey{}, ic)

	// createELDHistogram(interval): the delay monitor's handle, 1000 its lowest value (ns).
	eld, err := r.NewMethod("createELDHistogram", 0, func(call js.FunctionCall) (js.Value, error) {
		loop := Get(r)
		if loop == nil {
			return js.Value{}, nerrors.Throw(r.NewError("Error", "createELDHistogram needs an event loop"))
		}
		ms, _ := int64Of(call.Argument(0))
		if ms <= 0 {
			return js.Value{}, assertionFailed(r, "void node::performance::CreateELDHistogram(const v8::FunctionCallbackInfo<v8::Value>&)",
				"../src/node_perf.cc:284", "(interval) > (0)")
		}
		hdr, _ := hdrhistogram.New(1000, math.MaxInt64, 3)
		ih := &intervalHistogram{h: &histogram{hdr: hdr}, loop: loop, interval: float64(int32(ms))}
		ih.timer.refed = true
		ih.timer.cb = ih.h.recordDelta
		obj, err := r.NewHostObject(ic.proto, ih)
		if err != nil {
			return js.Value{}, err
		}
		if err := ic.init(obj); err != nil {
			return js.Value{}, err
		}
		if ih.wrap, err = loop.NewAsyncWrap(obj, Provider("ELDHISTOGRAM")); err != nil {
			return js.Value{}, err
		}
		ih.wrap.MakeWeak()
		ih.untrack = loop.TrackHandleWrap(ih.wrap, ih, ih.hasRef)
		err = loop.OnCollect(obj, func() error {
			ih.close(js.Value{})
			return nil
		})
		return obj, err
	})
	return baseCtor, eld, err
}
