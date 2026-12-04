package readline

import (
	"math"
	"strings"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/webidl"
)

// The cursor helpers of node's lib/internal/readline/callbacks.js, and the escapes both they and
// Readline (promises.go) write.
const (
	csi                  = "\x1b["
	clearToLineBeginning = csi + "1K"
	clearToLineEnd       = csi + "0K"
	clearLine            = csi + "2K"
	clearScreenDown      = csi + "0J"
)

// numberString is Number::toString of f.
func numberString(r *js.Runtime, f float64) (string, error) {
	v, err := r.ToValue(f)
	if err != nil {
		return "", err
	}
	return v.ToString()
}

// sign is the sign of v as `v < 0` and `v > 0` see it: -1, 0 (also for NaN), or 1.
func sign(v js.Value) (int, error) {
	if v.IsBigInt() {
		s, err := v.ToString()
		switch {
		case err != nil:
			return 0, err
		case strings.HasPrefix(s, "-"):
			return -1, nil
		case s == "0":
			return 0, nil
		}
		return 1, nil
	}
	f, err := v.ToNumber()
	switch {
	case err != nil:
		return 0, err
	case f < 0:
		return -1, nil
	case f > 0:
		return 1, nil
	}
	return 0, nil
}

// negated is the text of -v.
func negated(r *js.Runtime, v js.Value) (string, error) {
	if v.IsBigInt() {
		s, err := v.ToString()
		return strings.TrimPrefix(s, "-"), err
	}
	f, err := v.ToNumber()
	if err != nil {
		return "", err
	}
	return numberString(r, -f)
}

// plusOne is the text of v + 1 for a number v.
func plusOne(r *js.Runtime, v js.Value) (string, error) {
	f, err := v.ToNumber()
	if err != nil {
		return "", err
	}
	return numberString(r, f+1)
}

// nextTick is process.nextTick(fn, args...).
func nextTick(r *js.Runtime, fn js.Value, args ...js.Value) error {
	if loop := eventloop.Get(r); loop != nil {
		nt, err := loop.NextTick()
		if err != nil {
			return err
		}
		_, err = nt.Call(js.Value{}, append([]js.Value{fn}, args...)...)
		return err
	}
	job, err := r.NewFunction("", func(js.FunctionCall) (js.Value, error) {
		return fn.Call(js.Value{}, args...)
	})
	if err != nil {
		return err
	}
	return r.QueueJob(job)
}

// tickNull is `if (typeof callback === 'function') process.nextTick(callback, null)`.
func tickNull(r *js.Runtime, callback js.Value) error {
	if !callback.IsFunction() {
		return nil
	}
	null, err := r.ToValue(nil)
	if err != nil {
		return err
	}
	return nextTick(r, callback, null)
}

func validateCallback(r *js.Runtime, callback js.Value) error {
	if callback.IsUndefined() {
		return nil
	}
	return errors.ValidateFunction(r, callback, "callback")
}

// write is stream.write(data, callback).
func write(r *js.Runtime, stream js.Value, data string, callback js.Value) (js.Value, error) {
	fn, err := stream.Get("write")
	if err != nil {
		return js.Value{}, err
	}
	d, err := r.ToValue(data)
	if err != nil {
		return js.Value{}, err
	}
	return fn.Call(stream, d, callback)
}

func yes(r *js.Runtime) (js.Value, error) { return r.ToValue(true) }

func cursorTo(r *js.Runtime) js.Func {
	return func(call js.FunctionCall) (js.Value, error) {
		stream, x, y, callback := call.Argument(0), call.Argument(1), call.Argument(2), call.Argument(3)
		if err := validateCallback(r, callback); err != nil {
			return js.Value{}, err
		}
		if y.IsFunction() {
			callback, y = y, js.Value{}
		}
		for _, p := range []struct {
			name string
			v    js.Value
		}{{"x", x}, {"y", y}} {
			if p.v.IsNumber() {
				if f, _ := p.v.ToNumber(); math.IsNaN(f) {
					return js.Value{}, errors.ArgValue(r, p.name, p.v, "")
				}
			}
		}
		if stream.IsNullish() || !x.IsNumber() && !y.IsNumber() {
			if err := tickNull(r, callback); err != nil {
				return js.Value{}, err
			}
			return yes(r)
		}
		if !x.IsNumber() {
			return js.Value{}, webidl.Coded(r, "TypeError", "ERR_INVALID_CURSOR_POS", "Cannot set cursor row without setting its column")
		}
		data, err := cursorToData(r, x, y)
		if err != nil {
			return js.Value{}, err
		}
		return write(r, stream, data, callback)
	}
}

// cursorToData is the escape for column x and, when y is a number, row y.
func cursorToData(r *js.Runtime, x, y js.Value) (string, error) {
	col, err := plusOne(r, x)
	if err != nil {
		return "", err
	}
	if !y.IsNumber() {
		return csi + col + "G", nil
	}
	row, err := plusOne(r, y)
	if err != nil {
		return "", err
	}
	return csi + row + ";" + col + "H", nil
}

// moveCursorData is the escape for moving by dx columns and dy rows.
func moveCursorData(r *js.Runtime, dx, dy js.Value) (string, error) {
	var data strings.Builder
	for _, a := range []struct {
		d        js.Value
		neg, pos string
	}{{dx, "D", "C"}, {dy, "A", "B"}} {
		s, err := sign(a.d)
		if err != nil {
			return "", err
		}
		var text string
		switch {
		case s < 0:
			text, err = negated(r, a.d)
			text += a.neg
		case s > 0:
			text, err = a.d.ToString()
			text += a.pos
		default:
			continue
		}
		if err != nil {
			return "", err
		}
		data.WriteString(csi + text)
	}
	return data.String(), nil
}

func moveCursor(r *js.Runtime) js.Func {
	return func(call js.FunctionCall) (js.Value, error) {
		stream, dx, dy, callback := call.Argument(0), call.Argument(1), call.Argument(2), call.Argument(3)
		if err := validateCallback(r, callback); err != nil {
			return js.Value{}, err
		}
		if stream.IsNullish() || !dx.ToBoolean() && !dy.ToBoolean() {
			if err := tickNull(r, callback); err != nil {
				return js.Value{}, err
			}
			return yes(r)
		}
		data, err := moveCursorData(r, dx, dy)
		if err != nil {
			return js.Value{}, err
		}
		return write(r, stream, data, callback)
	}
}

// clearLineData is the escape for clearing left of the cursor (dir < 0), right of it, or the line.
func clearLineData(dir js.Value) (string, error) {
	s, err := sign(dir)
	switch {
	case err != nil:
		return "", err
	case s < 0:
		return clearToLineBeginning, nil
	case s > 0:
		return clearToLineEnd, nil
	}
	return clearLine, nil
}

func clearLineFn(r *js.Runtime) js.Func {
	return func(call js.FunctionCall) (js.Value, error) {
		stream, dir, callback := call.Argument(0), call.Argument(1), call.Argument(2)
		if err := validateCallback(r, callback); err != nil {
			return js.Value{}, err
		}
		if stream.IsNullish() {
			if err := tickNull(r, callback); err != nil {
				return js.Value{}, err
			}
			return yes(r)
		}
		data, err := clearLineData(dir)
		if err != nil {
			return js.Value{}, err
		}
		return write(r, stream, data, callback)
	}
}

func clearScreenDownFn(r *js.Runtime) js.Func {
	return func(call js.FunctionCall) (js.Value, error) {
		stream, callback := call.Argument(0), call.Argument(1)
		if err := validateCallback(r, callback); err != nil {
			return js.Value{}, err
		}
		if stream.IsNullish() {
			if err := tickNull(r, callback); err != nil {
				return js.Value{}, err
			}
			return yes(r)
		}
		return write(r, stream, clearScreenDown, callback)
	}
}

func loadCallbacks(r *js.Runtime, module js.Value) error {
	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	for _, f := range []struct {
		name   string
		length int
		fn     js.Func
	}{
		{"clearLine", 3, clearLineFn(r)},
		{"clearScreenDown", 2, clearScreenDownFn(r)},
		{"cursorTo", 4, cursorTo(r)},
		{"moveCursor", 4, moveCursor(r)},
	} {
		fn, err := r.NewScopedMethod(f.name, f.length, f.fn)
		if err != nil {
			return err
		}
		if err := exports.Set(f.name, fn); err != nil {
			return err
		}
	}
	return module.Set("exports", exports)
}

func init() { builtin.RegisterInternal("internal/readline/callbacks", loadCallbacks) }
