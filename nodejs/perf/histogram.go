package perf

import (
	"math"
	"math/big"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

const (
	histogramScript = "node:internal/histogram"
	maxSafeInteger  = 1<<53 - 1
)

// histMod is internal/histogram. A histogram's state is the binding's handle at this[kHandle].
type histMod struct {
	kDestroy, kHandle, kMap, kRecordable, kSkipThrow js.Value
	kClone, kDeserialize, markTransferMode           js.Value
	ctor, proto, recCtor, recProto, binding          js.Value
	mapEntries, fromEntries, clonedRecordable        js.Value
	exports                                          js.Value
	// The literals of [inspect.custom] and toJSON, of [kClone] and its data.
	inspectLit, jsonLit, cloneLit, dataLit literal

	isSite js.FrameSite
}

// literal is an object literal's template and its keys.
type literal struct {
	t    *js.ObjectTemplate
	keys []js.Value
}

func (m *mod) literal(keys ...string) (literal, error) {
	l := literal{t: m.r.NewObjectTemplate(), keys: make([]js.Value, len(keys))}
	for i, k := range keys {
		l.keys[i] = m.key(k)
		if err := l.t.Set(l.keys[i], js.Value{}); err != nil {
			return literal{}, err
		}
	}
	return l, nil
}

// handleSite is where `this[kHandle]?.name(...)` stands: its `[` and its name.
type handleSite struct{ read, call js.FrameSite }

func handleAt(at func(string, int, int) js.FrameSite, fn string, line, name int) handleSite {
	return handleSite{read: at(fn, line, name-len("[kHandle]?.")), call: at(fn, line, name)}
}

// key is the property key s, kept.
func (m *mod) key(s string) js.Value { return m.str(s).Keep() }

func (m *mod) histogramExports() (js.Value, error) {
	h, err := m.histograms()
	if err != nil {
		return js.Value{}, err
	}
	return h.exports, nil
}

func (m *mod) histograms() (*histMod, error) {
	if m.hist != nil {
		return m.hist, nil
	}
	r := m.r
	h := &histMod{isSite: r.FrameSite("isHistogram", histogramScript, 52, 18)}
	at := func(fn string, line, column int) js.FrameSite { return r.FrameSite(fn, histogramScript, line, column) }
	if err := m.symbols([]*js.Value{&h.kDestroy, &h.kHandle, &h.kMap, &h.kRecordable, &h.kSkipThrow},
		"kDestroy", "kHandle", "kMap", "kRecordable", "kSkipThrow"); err != nil {
		return nil, err
	}
	transferable, err := builtin.Require(r, "internal/worker/js_transferable")
	if err != nil {
		return nil, err
	}
	prim, err := builtin.Primordials(r)
	if err != nil {
		return nil, err
	}
	for _, x := range []struct {
		dst  *js.Value
		from js.Value
		name string
	}{
		{&h.kClone, transferable, "kClone"}, {&h.kDeserialize, transferable, "kDeserialize"},
		{&h.markTransferMode, transferable, "markTransferMode"}, {&h.binding, m.binding, "Histogram"},
		{&h.mapEntries, prim, "MapPrototypeEntries"}, {&h.fromEntries, prim, "ObjectFromEntries"},
	} {
		v, err := x.from.Get(x.name)
		if err != nil {
			return nil, err
		}
		*x.dst = v.Keep()
	}
	for _, l := range []struct {
		dst  *literal
		keys []string
	}{
		{&h.inspectLit, []string{"min", "max", "mean", "exceeds", "stddev", "count", "percentiles"}},
		{&h.jsonLit, []string{"count", "min", "max", "mean", "exceeds", "stddev", "percentiles"}},
		{&h.cloneLit, []string{"data", "deserializeInfo"}}, {&h.dataLit, []string{"handle"}},
	} {
		if *l.dst, err = m.literal(l.keys...); err != nil {
			return nil, err
		}
	}
	m.hist = h

	newHistogram := r.ConstructFrameSite("Histogram", histogramScript, 60, 13)
	if h.ctor, err = goutil.Class(r, "Histogram", 0, r.NewScopedFunction, func(c js.FunctionCall) (js.Value, error) {
		if !c.Argument(0).StrictEquals(h.kSkipThrow) {
			return js.Value{}, m.illegal(newHistogram, c.This)
		}
		return js.Value{}, nil
	}); err != nil {
		return nil, err
	}
	h.ctor = h.ctor.Keep()
	if h.proto, err = prototypeOf(h.ctor); err != nil {
		return nil, err
	}
	if err := m.histogramProto(at); err != nil {
		return nil, err
	}
	newRecordable := r.ConstructFrameSite("RecordableHistogram", histogramScript, 273, 13)
	if h.recCtor, err = goutil.Subclass(r, "RecordableHistogram", 0, h.ctor, r.NewScopedFunction, func(c js.FunctionCall) (js.Value, error) {
		if !c.Argument(0).StrictEquals(h.kSkipThrow) {
			return js.Value{}, m.illegal(newRecordable, js.Value{})
		}
		return r.Construct(h.ctor, c.NewTarget, c.Argument(0))
	}); err != nil {
		return nil, err
	}
	h.recCtor = h.recCtor.Keep()
	if h.recProto, err = prototypeOf(h.recCtor); err != nil {
		return nil, err
	}
	if err := m.recordableProto(at); err != nil {
		return nil, err
	}

	cloned, err := goutil.ScopedFunction(r, "ClonedHistogram", 1, func(c js.FunctionCall) (js.Value, error) {
		o, err := r.NewObjectWithPrototype(h.proto)
		if err != nil {
			return js.Value{}, err
		}
		return o, m.initClone(o, c.Argument(0), false)
	})
	if err != nil {
		return nil, err
	}
	if h.clonedRecordable, err = goutil.ScopedFunction(r, "ClonedRecordableHistogram", 1, func(c js.FunctionCall) (js.Value, error) {
		return m.newRecordable(c.Argument(0))
	}); err != nil {
		return nil, err
	}
	h.clonedRecordable = h.clonedRecordable.Keep()
	for _, f := range []js.Value{cloned, h.clonedRecordable} {
		p, err := prototypeOf(f)
		if err != nil {
			return nil, err
		}
		noop, err := r.NewScopedMethod("", 0, func(js.FunctionCall) (js.Value, error) { return js.Value{}, nil })
		if err != nil {
			return nil, err
		}
		if err := p.SetKeyValue(h.kDeserialize, noop); err != nil {
			return nil, err
		}
	}
	isHistogram, err := goutil.ScopedFunction(r, "isHistogram", 1, func(c js.FunctionCall) (js.Value, error) {
		is, err := m.isHistogram(c.Argument(0))
		if err != nil {
			return js.Value{}, err
		}
		return r.ToValue(is)
	})
	if err != nil {
		return nil, err
	}
	create, err := m.createHistogramFn()
	if err != nil {
		return nil, err
	}
	h.exports, err = m.exportsOf([]string{"Histogram", "RecordableHistogram", "ClonedHistogram", "ClonedRecordableHistogram",
		"isHistogram", "kDestroy", "kHandle", "kMap", "createHistogram"},
		h.ctor, h.recCtor, cloned, h.clonedRecordable, isHistogram, h.kDestroy, h.kHandle, h.kMap, create)
	if err != nil {
		return nil, err
	}
	return h, nil
}

// isHistogram is isHistogram(object): object?.[kHandle] !== undefined.
func (m *mod) isHistogram(obj js.Value) (bool, error) {
	if obj.IsNullish() {
		return false, nil
	}
	h := m.hist
	var v js.Value
	err := m.r.InFrame(h.isSite, js.Value{}, func() (err error) {
		v, err = obj.GetKey(h.kHandle)
		return err
	})
	return !v.IsUndefined(), err
}

// guard is `if (!isHistogram(this)) throw new ERR_INVALID_THIS('Histogram')`, in the frame at the
// isHistogram call, moved to throw for the throw.
func (m *mod) guard(this js.Value, throw js.FrameSite) error {
	is, err := m.isHistogram(this)
	if err != nil || is {
		return err
	}
	m.r.MoveFrame(throw)
	return nerrors.InvalidThis(m.r, "Histogram")
}

// handleCall is `this[kHandle]?.method(arg())`, with no argument for a nil arg.
func (m *mod) handleCall(at handleSite, this, method js.Value, arg func() (js.Value, error)) (js.Value, error) {
	r := m.r
	r.MoveFrame(at.read)
	handle, err := goutil.Get(r, this, m.hist.kHandle)
	if err != nil || handle.IsNullish() {
		return js.Value{}, err
	}
	r.MoveFrame(at.call)
	f, err := handle.GetKey(method)
	if err != nil {
		return js.Value{}, err
	}
	var args []js.Value
	if arg != nil {
		a, err := arg()
		if err != nil {
			return js.Value{}, err
		}
		args = []js.Value{a}
		r.MoveFrame(at.call)
	}
	if !f.IsFunction() {
		return js.Value{}, r.ThrowTypeError("this[kHandle]?.%s is not a function", method.String())
	}
	return r.Call(f, handle, args...)
}

// readAt is this[key] in the frame moved to site.
func (m *mod) readAt(site js.FrameSite, this, key js.Value) (js.Value, error) {
	m.r.MoveFrame(site)
	return goutil.Get(m.r, this, key)
}

func (m *mod) histogramProto(at func(string, int, int) js.FrameSite) error {
	r, h := m.r, m.hist
	handleGetter := func(name string, line int) error {
		fn := "get " + name
		check, throw, call, method := at(fn, line+1, 10), at(fn, line+2, 13), handleAt(at, fn, line+3, 27), m.key(name)
		return m.getter(h.proto, name, name, false, func(c js.FunctionCall) (js.Value, error) {
			var out js.Value
			return out, r.InFrame(check, c.This, func() (err error) {
				if err := m.guard(c.This, throw); err != nil {
					return err
				}
				out, err = m.handleCall(call, c.This, method, nil)
				return err
			})
		})
	}
	for _, g := range []struct {
		name string
		line int
	}{
		{"count", 88}, {"countBigInt", 98}, {"min", 108}, {"minBigInt", 118}, {"max", 128}, {"maxBigInt", 138},
		{"mean", 148}, {"exceeds", 158}, {"exceedsBigInt", 168}, {"stddev", 178},
	} {
		if err := handleGetter(g.name, g.line); err != nil {
			return err
		}
	}
	for _, p := range []struct {
		name string
		line int
	}{{"percentile", 188}, {"percentileBigInt", 202}} {
		check, throw, validate, outOfRange := at(p.name, p.line+1, 10), at(p.name, p.line+2, 13), at(p.name, p.line+3, 5), at(p.name, p.line+5, 13)
		call, method := handleAt(at, p.name, p.line+7, 27), m.key(p.name)
		if _, err := m.method(h.proto, p.name, p.name, 1, false, func(c js.FunctionCall) (js.Value, error) {
			var out js.Value
			return out, r.InFrame(check, c.This, func() (err error) {
				if err := m.guard(c.This, throw); err != nil {
					return err
				}
				v := c.Argument(0)
				r.MoveFrame(validate)
				if err := nerrors.ValidateNumber(r, v, "percentile", nil, nil); err != nil {
					return err
				}
				if f, err := v.ToNumber(); err != nil || math.IsNaN(f) || f <= 0 || f > 100 {
					if err != nil {
						return err
					}
					r.MoveFrame(outOfRange)
					return nerrors.OutOfRange(r, "percentile", "> 0 && <= 100", v, false)
				}
				out, err = m.handleCall(call, c.This, method, func() (js.Value, error) { return v, nil })
				return err
			})
		}); err != nil {
			return err
		}
	}
	for _, p := range []struct {
		name string
		line int
	}{{"percentiles", 216}, {"percentilesBigInt", 228}} {
		fn := "get " + p.name
		check, throw, mapRead, clear := at(fn, p.line+1, 10), at(fn, p.line+2, 13), at(fn, p.line+3, 9), at(fn, p.line+3, 16)
		call, mapArg, result, method := handleAt(at, fn, p.line+4, 20), at(fn, p.line+4, 25+len(p.name)), at(fn, p.line+5, 16), m.key(p.name)
		if err := m.getter(h.proto, p.name, p.name, false, func(c js.FunctionCall) (js.Value, error) {
			var out js.Value
			return out, r.InFrame(check, c.This, func() (err error) {
				if err := m.guard(c.This, throw); err != nil {
					return err
				}
				percentiles, err := m.readAt(mapRead, c.This, h.kMap)
				if err != nil {
					return err
				}
				r.MoveFrame(clear)
				if _, err := m.callMethod(percentiles, "clear"); err != nil {
					return err
				}
				if _, err := m.handleCall(call, c.This, method, func() (js.Value, error) { return m.readAt(mapArg, c.This, h.kMap) }); err != nil {
					return err
				}
				out, err = m.readAt(result, c.This, h.kMap)
				return err
			})
		}); err != nil {
			return err
		}
	}
	resetCheck, resetThrow, resetCall, reset := at("reset", 240, 10), at("reset", 241, 13), handleAt(at, "reset", 242, 20), m.key("reset")
	if _, err := m.method(h.proto, "reset", "reset", 0, false, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, r.InFrame(resetCheck, c.This, func() error {
			if err := m.guard(c.This, resetThrow); err != nil {
				return err
			}
			_, err := m.handleCall(resetCall, c.This, reset, nil)
			return err
		})
	}); err != nil {
		return err
	}
	if err := m.histogramJSON(at); err != nil {
		return err
	}
	const inspect = "[nodejs.util.inspect.custom]"
	inspectSites := inspectAt(at, 65, 69, 73, 25)
	var inspectReads [7]js.FrameSite
	for i, k := range []string{"min", "max", "mean", "exceeds", "stddev", "count", "percentiles"} {
		inspectReads[i] = at(inspect, 74+i, len(k)+14)
	}
	if _, err := m.method(h.proto, m.inspectCustom, inspect, 2, false, func(c js.FunctionCall) (js.Value, error) {
		this := c.This
		return m.customInspect(inspectSites, this, c.Argument(0), c.Argument(1), func() (string, error) { return "Histogram", nil },
			func() (js.Value, error) { return m.readInto(h.inspectLit, this, inspectReads[:]) })
	}); err != nil {
		return err
	}
	return m.cloneMethods(at, h.proto, 245, "internal/histogram:ClonedHistogram")
}

// readInto makes t's literal of this's properties of the same keys, each read at its site.
func (m *mod) readInto(l literal, this js.Value, sites []js.FrameSite) (js.Value, error) {
	vals := make([]js.Value, len(sites))
	for i, site := range sites {
		v, err := m.readAt(site, this, l.keys[i])
		if err != nil {
			return js.Value{}, err
		}
		vals[i] = v
	}
	return m.object(l.t, vals...)
}

// histogramJSON defines Histogram.prototype.toJSON: count to stddev, and the percentiles map's entries
// as an object.
func (m *mod) histogramJSON(at func(string, int, int) js.FrameSite) error {
	r, h := m.r, m.hist
	var reads [7]js.FrameSite
	for i, k := range []string{"count", "min", "max", "mean", "exceeds", "stddev"} {
		reads[i] = at("toJSON", 259+i, len(k)+14)
	}
	reads[6] = at("toJSON", 265, 63)
	entries, fromEntries := at("toJSON", 265, 38), at("toJSON", 265, 20)
	_, err := m.method(h.proto, "toJSON", "toJSON", 0, false, func(c js.FunctionCall) (js.Value, error) {
		var out js.Value
		return out, r.InFrame(reads[0], c.This, func() error {
			var vals [7]js.Value
			for i, site := range reads {
				v, err := m.readAt(site, c.This, h.jsonLit.keys[i])
				if err != nil {
					return err
				}
				vals[i] = v
			}
			r.MoveFrame(entries)
			it, err := h.mapEntries.Call(js.Value{}, vals[6])
			if err != nil {
				return err
			}
			r.MoveFrame(fromEntries)
			if vals[6], err = h.fromEntries.Call(js.Value{}, it); err != nil {
				return err
			}
			out, err = m.object(h.jsonLit.t, vals[:]...)
			return err
		})
	})
	return err
}

// cloneMethods defines proto's [kClone]() at line, returning { data: { handle }, deserializeInfo: info }
// of this[kHandle], and [kDeserialize]({ handle }) eight lines on, setting this[kHandle] to it.
func (m *mod) cloneMethods(at func(string, int, int) js.FrameSite, proto js.Value, line int, info string) error {
	r, h := m.r, m.hist
	const clone, deserialize = "[messaging_clone_symbol]", "[messaging_deserialize_symbol]"
	handleRead, pattern, assign := at(clone, line+1, 24), at(deserialize, line+8, 20), at(deserialize, line+9, 19)
	infoValue := m.key(info)
	if _, err := m.method(proto, h.kClone, clone, 0, false, func(c js.FunctionCall) (js.Value, error) {
		var out js.Value
		return out, r.InFrame(handleRead, c.This, func() error {
			handle, err := goutil.Get(r, c.This, h.kHandle)
			if err != nil {
				return err
			}
			data, err := m.object(h.dataLit.t, handle)
			if err != nil {
				return err
			}
			out, err = m.object(h.cloneLit.t, data, infoValue)
			return err
		})
	}); err != nil {
		return err
	}
	_, err := m.method(proto, h.kDeserialize, deserialize, 1, false, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, r.InFrame(pattern, c.This, func() error {
			handle, err := goutil.Destructure(r, c.Argument(0), "handle", "")
			if err != nil {
				return err
			}
			r.MoveFrame(assign)
			return goutil.Set(r, c.This, h.kHandle, handle)
		})
	})
	return err
}

func (m *mod) recordableProto(at func(string, int, int) js.FrameSite) error {
	r, h := m.r, m.hist
	// recordable is `if (this[kRecordable] === undefined) throw new ERR_INVALID_THIS(...)` at line.
	recordable := func(this js.Value, read, throw js.FrameSite) error {
		v, err := m.readAt(read, this, h.kRecordable)
		if err != nil || !v.IsUndefined() {
			return err
		}
		r.MoveFrame(throw)
		return nerrors.InvalidThis(r, "RecordableHistogram")
	}
	recordRead, recordThrow, recordBig, recordValidate := at("record", 284, 13), at("record", 285, 13), handleAt(at, "record", 287, 22), at("record", 291, 5)
	recordCall, record := handleAt(at, "record", 293, 20), m.key("record")
	if _, err := m.method(h.recProto, "record", "record", 1, false, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, r.InFrame(recordRead, c.This, func() error {
			if err := recordable(c.This, recordRead, recordThrow); err != nil {
				return err
			}
			v := c.Argument(0)
			val := func() (js.Value, error) { return v, nil }
			if v.IsBigInt() {
				_, err := m.handleCall(recordBig, c.This, record, val)
				return err
			}
			r.MoveFrame(recordValidate)
			if err := nerrors.ValidateIntegerIn(r, v, "val", 1, maxSafeInteger); err != nil {
				return err
			}
			_, err := m.handleCall(recordCall, c.This, record, val)
			return err
		})
	}); err != nil {
		return err
	}
	deltaRead, deltaThrow, deltaCall, delta := at("recordDelta", 300, 13), at("recordDelta", 301, 13), handleAt(at, "recordDelta", 302, 20), m.key("recordDelta")
	if _, err := m.method(h.recProto, "recordDelta", "recordDelta", 0, false, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, r.InFrame(deltaRead, c.This, func() error {
			if err := recordable(c.This, deltaRead, deltaThrow); err != nil {
				return err
			}
			_, err := m.handleCall(deltaCall, c.This, delta, nil)
			return err
		})
	}); err != nil {
		return err
	}
	addRead, addThrow, otherRead, otherThrow := at("add", 309, 13), at("add", 310, 13), at("add", 311, 14), at("add", 312, 13)
	addCall, otherHandle, add := handleAt(at, "add", 313, 20), at("add", 313, 29), m.key("add")
	if _, err := m.method(h.recProto, "add", "add", 1, false, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, r.InFrame(addRead, c.This, func() error {
			if err := recordable(c.This, addRead, addThrow); err != nil {
				return err
			}
			other := c.Argument(0)
			v, err := m.readAt(otherRead, other, h.kRecordable)
			if err != nil {
				return err
			}
			if v.IsUndefined() {
				r.MoveFrame(otherThrow)
				return nerrors.ArgType(r, "other", []string{"RecordableHistogram"}, other)
			}
			_, err = m.handleCall(addCall, c.This, add, func() (js.Value, error) { return m.readAt(otherHandle, other, h.kHandle) })
			return err
		})
	}); err != nil {
		return err
	}
	return m.cloneMethods(at, h.recProto, 316, "internal/histogram:ClonedRecordableHistogram")
}

// initClone is the body ClonedHistogram constructs with, and ClonedRecordableHistogram's after its
// new RecordableHistogram: transferable, with handle and a new map.
func (m *mod) initClone(o, handle js.Value, recordable bool) error {
	h := m.hist
	if _, err := h.markTransferMode.Call(js.Value{}, o, m.r.Bool(true), m.r.Bool(false)); err != nil {
		return err
	}
	if recordable {
		if err := o.SetKeyValue(h.kRecordable, m.r.Bool(true)); err != nil {
			return err
		}
	}
	percentiles, err := m.r.New(m.safeMap)
	if err != nil {
		return err
	}
	if !recordable {
		if err := o.SetKeyValue(h.kHandle, handle); err != nil {
			return err
		}
		return o.SetKeyValue(h.kMap, percentiles)
	}
	if err := o.SetKeyValue(h.kMap, percentiles); err != nil {
		return err
	}
	if err := o.SetKeyValue(h.kHandle, handle); err != nil {
		return err
	}
	return o.SetKeyValue(m.str("constructor"), h.recCtor)
}

// newRecordable is ClonedRecordableHistogram(handle), createRecordableHistogram's.
func (m *mod) newRecordable(handle js.Value) (js.Value, error) {
	o, err := m.r.NewObjectWithPrototype(m.hist.recProto)
	if err != nil {
		return js.Value{}, err
	}
	return o, m.initClone(o, handle, true)
}

// createHistogramFn is createHistogram(options = kEmptyObject).
func (m *mod) createHistogramFn() (js.Value, error) {
	r, h := m.r, m.hist
	at := func(line, column int) js.FrameSite {
		return r.FrameSite("createHistogram", histogramScript, line, column)
	}
	validate, lowestCheck, highestTimes, highestCheck := at(367, 3), at(374, 5), at(377, 23), at(376, 5)
	bigTimes, highestInvalid, figuresCheck, newHandle, create := at(378, 27), at(379, 11), at(381, 3), at(382, 36), at(382, 10)
	reads := [3]js.FrameSite{at(369, 5), at(370, 5), at(371, 5)}
	keys := [3]js.Value{m.key("lowest"), m.key("highest"), m.key("figures")}
	defaults := [3]float64{1, maxSafeInteger, 3}
	two, err := r.NewBigInt(big.NewInt(2))
	if err != nil {
		return js.Value{}, err
	}
	two = two.Keep()
	return goutil.ScopedFunction(r, "createHistogram", 0, func(c js.FunctionCall) (js.Value, error) {
		var out js.Value
		return out, r.InFrame(validate, js.Value{}, func() error {
			options := c.Argument(0)
			if options.IsUndefined() {
				options = m.emptyObject
			}
			if err := nerrors.ValidateObject(r, options, "options", 0); err != nil {
				return err
			}
			var vals [3]js.Value
			for i, k := range keys {
				v, err := m.readAt(reads[i], options, k)
				if err != nil {
					return err
				}
				if v.IsUndefined() {
					v = r.Number(defaults[i])
				}
				vals[i] = v
			}
			lowest, highest, figures := vals[0], vals[1], vals[2]
			if !lowest.IsBigInt() {
				r.MoveFrame(lowestCheck)
				if err := nerrors.ValidateIntegerIn(r, lowest, "options.lowest", 1, maxSafeInteger); err != nil {
					return err
				}
			}
			if !highest.IsBigInt() {
				r.MoveFrame(highestTimes)
				min, err := goutil.Mul(r, r.Number(2), lowest)
				if err != nil {
					return err
				}
				n, err := min.ToNumber()
				if err != nil {
					return err
				}
				r.MoveFrame(highestCheck)
				if err := nerrors.ValidateIntegerIn(r, highest, "options.highest", n, maxSafeInteger); err != nil {
					return err
				}
			} else {
				r.MoveFrame(bigTimes)
				min, err := goutil.Mul(r, two, lowest)
				if err != nil {
					return err
				}
				less, err := r.LessThan(highest, min)
				if err != nil {
					return err
				}
				if less {
					r.MoveFrame(highestInvalid)
					return nerrors.ArgValueRange(r, "options.highest", highest, "")
				}
			}
			r.MoveFrame(figuresCheck)
			if err := nerrors.ValidateIntegerIn(r, figures, "options.figures", 1, 5); err != nil {
				return err
			}
			r.MoveFrame(newHandle)
			handle, err := r.New(h.binding, lowest, highest, figures)
			if err != nil {
				return err
			}
			r.MoveFrame(create)
			out, err = m.newRecordable(handle)
			return err
		})
	})
}
