package stream

import (
	"math"
	"runtime"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// highWaterMarks is node's lib/internal/streams/state.js: a Runtime's default high water marks.
type highWaterMarks struct {
	r             *js.Runtime
	bytes, object float64
}

func (h *highWaterMarks) defaultFor(objectMode bool) float64 {
	if objectMode {
		return h.object
	}
	return h.bytes
}

func (h *highWaterMarks) getDefault(c js.FunctionCall) (js.Value, error) {
	return h.r.ToValue(h.defaultFor(c.Argument(0).ToBoolean()))
}

func (h *highWaterMarks) setDefault(c js.FunctionCall) (js.Value, error) {
	value := c.Argument(1)
	if err := errors.ValidateIntegerIn(h.r, value, "value", 0, 1<<53-1); err != nil {
		return js.Value{}, err
	}
	n, err := value.ToNumber()
	if err != nil {
		return js.Value{}, err
	}
	if c.Argument(0).ToBoolean() {
		h.object = n
	} else {
		h.bytes = n
	}
	return js.Value{}, nil
}

// get is getHighWaterMark(state, options, duplexKey, isDuplex).
func (h *highWaterMarks) get(c js.FunctionCall) (js.Value, error) {
	state, options, duplexKey, isDuplex := c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3).ToBoolean()
	n, err := h.compute(func() (bool, error) {
		om, err := state.Get("objectMode")
		return om.ToBoolean(), err
	}, options, duplexKey, isDuplex)
	if err != nil {
		return js.Value{}, err
	}
	return h.r.ToValue(n)
}

// compute is getHighWaterMark; objectMode is asked only when the options give no mark.
func (h *highWaterMarks) compute(objectMode func() (bool, error), options, duplexKey js.Value, isDuplex bool) (float64, error) {
	hwm, err := options.Get("highWaterMark")
	if err != nil {
		return 0, err
	}
	if hwm.IsNullish() {
		hwm = js.Value{}
		if isDuplex {
			if hwm, err = options.GetKey(duplexKey); err != nil {
				return 0, err
			}
		}
	}
	if !hwm.IsNullish() {
		n, _ := hwm.ToNumber()
		if !hwm.IsNumber() || n != math.Trunc(n) || math.IsInf(n, 0) || n < 0 {
			name := "options.highWaterMark"
			if isDuplex {
				name = "options." + duplexKey.String()
			}
			return 0, errors.ArgValue(h.r, name, hwm, "is invalid")
		}
		return math.Floor(n), nil
	}
	om, err := objectMode()
	if err != nil {
		return 0, err
	}
	return h.defaultFor(om), nil
}

type hwmKey struct{}

// defaultBytesHWM is lib/internal/streams/state.js's default: 16KiB on Windows, 64KiB elsewhere.
func defaultBytesHWM() float64 {
	if runtime.GOOS == "windows" {
		return 16 * 1024
	}
	return 64 * 1024
}

// DefaultHighWaterMark is getDefaultHighWaterMark(objectMode).
func DefaultHighWaterMark(r *js.Runtime, objectMode bool) float64 {
	return hwmOf(r).defaultFor(objectMode)
}

// hwmOf is r's default high water marks.
func hwmOf(r *js.Runtime) *highWaterMarks {
	if h, ok := r.Data(hwmKey{}).(*highWaterMarks); ok {
		return h
	}
	h := &highWaterMarks{r: r, bytes: defaultBytesHWM(), object: 16}
	r.SetData(hwmKey{}, h)
	return h
}

func loadState(r *js.Runtime, module js.Value) error {
	h := hwmOf(r)
	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	for _, f := range []struct {
		name   string
		length int
		fn     js.Func
	}{{"getHighWaterMark", 4, h.get}, {"getDefaultHighWaterMark", 1, h.getDefault}, {"setDefaultHighWaterMark", 2, h.setDefault}} {
		fn, err := goutil.ScopedFunction(r, f.name, f.length, f.fn)
		if err != nil {
			return err
		}
		if err := exports.Set(f.name, fn); err != nil {
			return err
		}
	}
	return module.Set("exports", exports)
}

func init() { builtin.RegisterInternal("internal/streams/state", loadState) }
