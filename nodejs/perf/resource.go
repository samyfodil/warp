package perf

import (
	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
)

const resourceScript = "node:internal/perf/resource_timing"

// resourceMod is internal/perf/resource_timing.
type resourceMod struct {
	kCacheMode, kRequestedUrl, kTimingInfo, kInitiatorType, kDeliveryType, kResponseStatus js.Value
	ctor, proto, mark, exports, resource, empty, local, validated                          js.Value
	// An entry's own keys, in the order createPerformanceResourceTiming assigns them.
	template *js.ObjectTemplate
	json     literal

	markSite, assert, enqueue, buffer js.FrameSite
}

func (m *mod) resourceExports() (js.Value, error) {
	rt, err := m.resourceTiming()
	if err != nil {
		return js.Value{}, err
	}
	return rt.exports, nil
}

func (m *mod) resourceTiming() (*resourceMod, error) {
	if m.resource != nil {
		return m.resource, nil
	}
	r := m.r
	e, err := m.entries()
	if err != nil {
		return nil, err
	}
	if _, err := m.observeExports(); err != nil {
		return nil, err
	}
	at := func(fn string, line, column int) js.FrameSite { return r.FrameSite(fn, resourceScript, line, column) }
	rt := &resourceMod{
		markSite: at("markResourceTiming", 245, 3), assert: r.FrameSite("assert", "node:internal/assert", 11, 11),
		enqueue: at("markResourceTiming", 259, 3), buffer: at("markResourceTiming", 260, 3),
	}
	if err := m.symbols([]*js.Value{&rt.kCacheMode, &rt.kRequestedUrl, &rt.kTimingInfo, &rt.kInitiatorType, &rt.kDeliveryType,
		&rt.kResponseStatus}, "kCacheMode", "kRequestedUrl", "kTimingInfo", "kInitiatorType", "kDeliveryType", "kResponseStatus"); err != nil {
		return nil, err
	}
	rt.resource, rt.empty, rt.local, rt.validated = m.key("resource"), m.key(""), m.key("local"), m.key("validated")
	rt.template = r.NewObjectTemplate()
	for _, k := range []js.Value{e.kName, e.kEntryType, e.kStartTime, e.kDuration, rt.kInitiatorType, rt.kRequestedUrl,
		rt.kTimingInfo, rt.kCacheMode, rt.kDeliveryType, rt.kResponseStatus} {
		if err := rt.template.Set(k, js.Value{}); err != nil {
			return nil, err
		}
	}
	if rt.json, err = m.literal("name", "entryType", "startTime", "duration", "initiatorType", "nextHopProtocol", "workerStart",
		"redirectStart", "redirectEnd", "fetchStart", "domainLookupStart", "domainLookupEnd", "connectStart", "connectEnd",
		"secureConnectionStart", "requestStart", "responseStart", "responseEnd", "transferSize", "encodedBodySize",
		"decodedBodySize", "deliveryType", "responseStatus"); err != nil {
		return nil, err
	}
	m.resource = rt
	newResource := r.ConstructFrameSite("PerformanceResourceTiming", resourceScript, 30, 13)
	if rt.ctor, err = goutil.Subclass(r, "PerformanceResourceTiming", 0, e.ctor, r.NewScopedFunction, func(c js.FunctionCall) (js.Value, error) {
		if !c.Argument(0).StrictEquals(e.kSkipThrow) {
			return js.Value{}, m.illegal(newResource, js.Value{})
		}
		return r.Construct(e.ctor, c.NewTarget, c.Argument(0), c.Argument(1), c.Argument(2))
	}); err != nil {
		return nil, err
	}
	rt.ctor = rt.ctor.Keep()
	if rt.proto, err = prototypeOf(rt.ctor); err != nil {
		return nil, err
	}
	if err := m.resourceProto(at); err != nil {
		return nil, err
	}
	if rt.mark, err = goutil.ScopedFunction(r, "markResourceTiming", 7, func(c js.FunctionCall) (js.Value, error) {
		var out js.Value
		return out, r.InFrame(rt.markSite, c.This, func() (err error) {
			out, err = m.markResourceTiming(c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(4), c.Argument(6), c.Argument(7))
			return err
		})
	}); err != nil {
		return nil, err
	}
	rt.mark = rt.mark.Keep()
	if rt.exports, err = m.exportsOf([]string{"PerformanceResourceTiming", "markResourceTiming"}, rt.ctor, rt.mark); err != nil {
		return nil, err
	}
	return rt, nil
}

// markResourceTiming is markResourceTiming(timingInfo, requestedUrl, initiatorType, global, cacheMode,
// bodyInfo, responseStatus, deliveryType): a resource entry made, enqueued and buffered, its
// deliveryType the empty string when not given.
func (m *mod) markResourceTiming(timingInfo, url, initiatorType, cacheMode, responseStatus, deliveryType js.Value) (js.Value, error) {
	r, rt := m.r, m.resource
	if !cacheMode.StrictEquals(rt.empty) && !cacheMode.StrictEquals(rt.local) {
		return js.Value{}, r.InFrame(rt.assert, js.Value{}, func() error {
			return nerrors.ThrowNew(r, "", "ERR_INTERNAL_ASSERTION", "cache must be an empty string or 'local'")
		})
	}
	if deliveryType.IsUndefined() {
		deliveryType = rt.empty
	}
	entry, err := rt.template.NewInstanceWith(rt.proto, url, rt.resource, js.Value{}, js.Value{}, initiatorType, url, timingInfo,
		cacheMode, deliveryType, responseStatus)
	if err != nil {
		return js.Value{}, err
	}
	r.MoveFrame(rt.enqueue)
	if err := m.enqueue(entry); err != nil {
		return js.Value{}, err
	}
	r.MoveFrame(rt.buffer)
	return entry, m.bufferResourceTiming(entry)
}

func (m *mod) resourceProto(at func(string, int, int) js.FrameSite) error {
	r, rt := m.r, m.resource
	const class = "PerformanceResourceTiming"
	// field is `validateInternalField(this, key, ...); return this[field]` at line.
	field := func(name string, line int, key, field js.Value, enumerable bool) error {
		fn := "get " + name
		validate, read := at(fn, line+1, 5), at(fn, line+2, 16)
		return m.getter(rt.proto, name, name, enumerable, func(c js.FunctionCall) (js.Value, error) {
			if err := m.internalField(validate, c.This, key, class); err != nil {
				return js.Value{}, err
			}
			var out js.Value
			return out, r.InFrame(read, c.This, func() (err error) {
				out, err = goutil.Get(r, c.This, field)
				return err
			})
		})
	}
	// timing is `validateInternalField(this, kTimingInfo, ...); return this[kTimingInfo].path[0]?.path[1]`
	// at line, the reads at columns, the chain one line on when split.
	timing := func(name string, line int, enumerable, split bool, path ...string) error {
		fn := "get " + name
		keys := make([]js.Value, len(path))
		reads := make([]js.FrameSite, len(path))
		for i, p := range path {
			keys[i] = m.key(p)
		}
		validate, infoRead := at(fn, line+1, 5), at(fn, line+2, 16)
		switch {
		case split:
			reads[0], reads[1] = at(fn, line+3, 8), at(fn, line+3, 35)
		case len(path) == 2:
			reads[0], reads[1] = at(fn, line+2, 30), at(fn, line+2, 57)
		default:
			reads[0] = at(fn, line+2, 30)
		}
		return m.getter(rt.proto, name, name, enumerable, func(c js.FunctionCall) (js.Value, error) {
			if err := m.internalField(validate, c.This, rt.kTimingInfo, class); err != nil {
				return js.Value{}, err
			}
			var out js.Value
			return out, r.InFrame(infoRead, c.This, func() error {
				v, err := m.readAt(infoRead, c.This, rt.kTimingInfo)
				if err != nil {
					return err
				}
				for i, k := range keys {
					if i > 0 && v.IsNullish() {
						return nil
					}
					if v, err = m.readAt(reads[i], v, k); err != nil {
						return err
					}
				}
				out = v
				return nil
			})
		})
	}
	if err := field("name", 36, rt.kRequestedUrl, rt.kRequestedUrl, false); err != nil {
		return err
	}
	if err := timing("startTime", 41, false, false, "startTime"); err != nil {
		return err
	}
	durationSites := [5]js.FrameSite{at("get duration", 47, 5), at("get duration", 48, 16), at("get duration", 48, 30),
		at("get duration", 48, 44), at("get duration", 48, 58)}
	endTime, startTime, minus := m.key("endTime"), m.key("startTime"), at("get duration", 48, 38)
	if err := m.getter(rt.proto, "duration", "duration", false, func(c js.FunctionCall) (js.Value, error) {
		if err := m.internalField(durationSites[0], c.This, rt.kTimingInfo, class); err != nil {
			return js.Value{}, err
		}
		var out js.Value
		return out, r.InFrame(durationSites[1], c.This, func() error {
			var vals [2]js.Value
			for i, k := range []js.Value{endTime, startTime} {
				info, err := m.readAt(durationSites[1+2*i], c.This, rt.kTimingInfo)
				if err != nil {
					return err
				}
				if vals[i], err = m.readAt(durationSites[2+2*i], info, k); err != nil {
					return err
				}
			}
			r.MoveFrame(minus)
			var err error
			out, err = goutil.Sub(r, vals[0], vals[1])
			return err
		})
	}); err != nil {
		return err
	}
	if err := field("initiatorType", 51, rt.kInitiatorType, rt.kInitiatorType, true); err != nil {
		return err
	}
	for _, g := range []struct {
		name  string
		line  int
		split bool
		path  []string
	}{
		{"workerStart", 56, false, []string{"finalServiceWorkerStartTime"}},
		{"redirectStart", 61, false, []string{"redirectStartTime"}},
		{"redirectEnd", 66, false, []string{"redirectEndTime"}},
		{"fetchStart", 71, false, []string{"postRedirectStartTime"}},
		{"domainLookupStart", 76, false, []string{"finalConnectionTimingInfo", "domainLookupStartTime"}},
		{"domainLookupEnd", 81, false, []string{"finalConnectionTimingInfo", "domainLookupEndTime"}},
		{"connectStart", 86, false, []string{"finalConnectionTimingInfo", "connectionStartTime"}},
		{"connectEnd", 91, false, []string{"finalConnectionTimingInfo", "connectionEndTime"}},
		{"secureConnectionStart", 96, true, []string{"finalConnectionTimingInfo", "secureConnectionStartTime"}},
		{"nextHopProtocol", 102, true, []string{"finalConnectionTimingInfo", "ALPNNegotiatedProtocol"}},
		{"requestStart", 108, false, []string{"finalNetworkRequestStartTime"}},
		{"responseStart", 113, false, []string{"finalNetworkResponseStartTime"}},
		{"responseEnd", 118, false, []string{"endTime"}},
		{"encodedBodySize", 123, false, []string{"encodedBodySize"}},
		{"decodedBodySize", 128, false, []string{"decodedBodySize"}},
	} {
		if err := timing(g.name, g.line, true, g.split, g.path...); err != nil {
			return err
		}
	}
	transferSites := [6]js.FrameSite{at("get transferSize", 134, 5), at("get transferSize", 135, 12), at("get transferSize", 136, 12),
		at("get transferSize", 138, 16), at("get transferSize", 138, 30), at("get transferSize", 138, 46)}
	encodedBodySize := m.key("encodedBodySize")
	if err := m.getter(rt.proto, "transferSize", "transferSize", true, func(c js.FunctionCall) (js.Value, error) {
		if err := m.internalField(transferSites[0], c.This, rt.kTimingInfo, class); err != nil {
			return js.Value{}, err
		}
		var out js.Value
		return out, r.InFrame(transferSites[1], c.This, func() error {
			for i, mode := range []js.Value{rt.local, rt.validated} {
				v, err := m.readAt(transferSites[1+i], c.This, rt.kCacheMode)
				if err != nil {
					return err
				}
				if v.StrictEquals(mode) {
					out = r.Number(float64(300 * i))
					return nil
				}
			}
			info, err := m.readAt(transferSites[3], c.This, rt.kTimingInfo)
			if err != nil {
				return err
			}
			size, err := m.readAt(transferSites[4], info, encodedBodySize)
			if err != nil {
				return err
			}
			r.MoveFrame(transferSites[5])
			out, err = goutil.Add(r, size, r.Number(300))
			return err
		})
	}); err != nil {
		return err
	}
	if err := field("deliveryType", 141, rt.kTimingInfo, rt.kDeliveryType, true); err != nil {
		return err
	}
	if err := field("responseStatus", 146, rt.kTimingInfo, rt.kResponseStatus, true); err != nil {
		return err
	}
	jsonValidate := at("toJSON", 152, 5)
	jsonReads := make([]js.FrameSite, len(rt.json.keys))
	for i, k := range rt.json.keys {
		col := len(k.String()) + 14
		if i == 4 {
			col = 26
		}
		jsonReads[i] = at("toJSON", 154+i, col)
	}
	if _, err := m.method(rt.proto, "toJSON", "toJSON", 0, true, func(c js.FunctionCall) (js.Value, error) {
		if err := m.internalField(jsonValidate, c.This, rt.kInitiatorType, class); err != nil {
			return js.Value{}, err
		}
		var out js.Value
		return out, r.InFrame(jsonReads[0], c.This, func() error {
			vals := make([]js.Value, len(jsonReads))
			for i, site := range jsonReads {
				key := rt.json.keys[i]
				if i == 4 {
					key = rt.kInitiatorType
				}
				v, err := m.readAt(site, c.This, key)
				if err != nil {
					return err
				}
				vals[i] = v
			}
			var err error
			out, err = m.object(rt.json.t, vals...)
			return err
		})
	}); err != nil {
		return err
	}
	return m.tag(rt.proto, class)
}
