package readline

import (
	"math"
	"strings"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/require"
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

// numericSign is the sign of v as one `v < 0` or `v > 0` sees it: -1, 0 (also for NaN), or 1.
func numericSign(r *js.Runtime, v js.Value) (int, error) {
	n, err := r.ToNumeric(v)
	if err != nil {
		return 0, err
	}
	if n.IsBigInt() {
		return n.ToBigInt().Sign(), nil
	}
	f, err := n.ToNumber()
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

// sign is the sign of v as `v < 0` followed by `v > 0` see it: each converts v again.
func sign(r *js.Runtime, v js.Value) (int, error) {
	n, err := numericSign(r, v)
	if err != nil || n < 0 {
		return n, err
	}
	n, err = numericSign(r, v)
	if err != nil || n > 0 {
		return n, err
	}
	return 0, nil
}

// negated is the text of -v.
func negated(r *js.Runtime, v js.Value) (string, error) {
	n, err := r.ToNumeric(v)
	if err != nil {
		return "", err
	}
	if n.IsBigInt() {
		z := n.ToBigInt()
		return z.Neg(z).String(), nil
	}
	f, err := n.ToNumber()
	if err != nil {
		return "", err
	}
	return numberString(r, -f)
}

// defaultText is the text `” + v` appends for v.
func defaultText(r *js.Runtime, v js.Value) (string, error) {
	p, err := r.ToPrimitive(v)
	if err != nil {
		return "", err
	}
	return p.ToString()
}

// plusOne is the text of v + 1 for a number v.
func plusOne(r *js.Runtime, v js.Value) (string, error) {
	f, err := v.ToNumber()
	if err != nil {
		return "", err
	}
	return numberString(r, f+1)
}

// nextTick is process.nextTick(fn, args...), looked up on the process object when it is called.
func nextTick(r *js.Runtime, process, fn js.Value, args ...js.Value) error {
	tick, err := process.Get("nextTick")
	if err != nil {
		return err
	}
	if !tick.IsFunction() {
		return r.ThrowTypeError("process.nextTick is not a function")
	}
	_, err = tick.Call(process, append([]js.Value{fn}, args...)...)
	return err
}

// loadProcess is the realm's process object, which the module's functions schedule on.
func loadProcess(r *js.Runtime) (js.Value, error) {
	process, err := require.Require(r, "process")
	return process.Keep(), err
}

// tickNull is `if (typeof callback === 'function') process.nextTick(callback, null)`.
func tickNull(r *js.Runtime, process, callback js.Value) error {
	if !callback.IsFunction() {
		return nil
	}
	null, err := r.ToValue(nil)
	if err != nil {
		return err
	}
	return nextTick(r, process, callback, null)
}

func validateCallback(r *js.Runtime, callback js.Value) error {
	if callback.IsUndefined() {
		return nil
	}
	return errors.ValidateFunction(r, callback, "callback")
}

// write is callee(data(), args...), callee being stream.write as the caller's source names it: the
// method is read before data is made, and found to be no function only after.
func write(r *js.Runtime, stream js.Value, callee string, data func() string, args ...js.Value) (js.Value, error) {
	fn, err := stream.Get("write")
	if err != nil {
		return js.Value{}, err
	}
	d, err := r.ToValue(data())
	if err != nil {
		return js.Value{}, err
	}
	if !fn.IsFunction() {
		return js.Value{}, r.ThrowTypeError("%s is not a function", callee)
	}
	return fn.Call(stream, append([]js.Value{d}, args...)...)
}

// streamWrite is write for the callbacks helpers, whose source calls stream.write(data, callback).
func streamWrite(r *js.Runtime, stream js.Value, data string, callback js.Value) (js.Value, error) {
	return write(r, stream, "stream.write", func() string { return data }, callback)
}

func yes(r *js.Runtime) (js.Value, error) { return r.ToValue(true) }

func cursorTo(r *js.Runtime, process js.Value) js.Func {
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
			if err := tickNull(r, process, callback); err != nil {
				return js.Value{}, err
			}
			return yes(r)
		}
		if !x.IsNumber() {
			return js.Value{}, errors.Coded(r, "TypeError", "ERR_INVALID_CURSOR_POS", "Cannot set cursor row without setting its column")
		}
		data, err := cursorToData(r, x, y)
		if err != nil {
			return js.Value{}, err
		}
		return streamWrite(r, stream, data, callback)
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
		s, err := sign(r, a.d)
		if err != nil {
			return "", err
		}
		var text string
		switch {
		case s < 0:
			text, err = negated(r, a.d)
			text += a.neg
		case s > 0:
			text, err = defaultText(r, a.d)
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

func moveCursor(r *js.Runtime, process js.Value) js.Func {
	return func(call js.FunctionCall) (js.Value, error) {
		stream, dx, dy, callback := call.Argument(0), call.Argument(1), call.Argument(2), call.Argument(3)
		if err := validateCallback(r, callback); err != nil {
			return js.Value{}, err
		}
		if stream.IsNullish() || !dx.ToBoolean() && !dy.ToBoolean() {
			if err := tickNull(r, process, callback); err != nil {
				return js.Value{}, err
			}
			return yes(r)
		}
		data, err := moveCursorData(r, dx, dy)
		if err != nil {
			return js.Value{}, err
		}
		return streamWrite(r, stream, data, callback)
	}
}

// clearLineData is the escape for clearing left of the cursor (dir < 0), right of it, or the line.
func clearLineData(r *js.Runtime, dir js.Value) (string, error) {
	s, err := sign(r, dir)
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

func clearLineFn(r *js.Runtime, process js.Value) js.Func {
	return func(call js.FunctionCall) (js.Value, error) {
		stream, dir, callback := call.Argument(0), call.Argument(1), call.Argument(2)
		if err := validateCallback(r, callback); err != nil {
			return js.Value{}, err
		}
		if stream.IsNullish() {
			if err := tickNull(r, process, callback); err != nil {
				return js.Value{}, err
			}
			return yes(r)
		}
		data, err := clearLineData(r, dir)
		if err != nil {
			return js.Value{}, err
		}
		return streamWrite(r, stream, data, callback)
	}
}

func clearScreenDownFn(r *js.Runtime, process js.Value) js.Func {
	return func(call js.FunctionCall) (js.Value, error) {
		stream, callback := call.Argument(0), call.Argument(1)
		if err := validateCallback(r, callback); err != nil {
			return js.Value{}, err
		}
		if stream.IsNullish() {
			if err := tickNull(r, process, callback); err != nil {
				return js.Value{}, err
			}
			return yes(r)
		}
		return streamWrite(r, stream, clearScreenDown, callback)
	}
}

func loadCallbacks(r *js.Runtime, module js.Value) error {
	process, err := loadProcess(r)
	if err != nil {
		return err
	}
	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	for _, f := range []struct {
		name   string
		length int
		fn     js.Func
	}{
		{"clearLine", 3, clearLineFn(r, process)},
		{"clearScreenDown", 2, clearScreenDownFn(r, process)},
		{"cursorTo", 4, cursorTo(r, process)},
		{"moveCursor", 4, moveCursor(r, process)},
	} {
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

func init() { builtin.RegisterInternal("internal/readline/callbacks", loadCallbacks) }
