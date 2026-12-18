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

const callbacksScript = "node:internal/readline/callbacks"

// callbacksMod is internal/readline/callbacks': the cursor helpers, each run in its frame of node's
// file, moved to each operation that can throw or run JavaScript.
type callbacksMod struct {
	r       *js.Runtime
	l       *rlLib
	f       *goutil.Frames
	process js.Value
	fns     map[string]js.Value // the helpers by name
	tmpl    map[string]js.Value // the template objects of CSI`${v}suffix`, by suffix
}

// run is the helper name's body fn, called as c is, in its frame at line:col.
func (m *callbacksMod) run(name string, line, col int, c js.FunctionCall, fn func() (js.Value, error)) (out js.Value, err error) {
	return out, m.f.Method(name, line, col, c.This, m.fns[name], func() error {
		out, err = fn()
		return err
	})
}

// done is a helper's early return: process.nextTick(callback, null) at line:col when callback is a
// function, then true.
func (m *callbacksMod) done(name string, line int, callback js.Value) (js.Value, error) {
	m.f.At(name, line, 49)
	if err := tickNull(m.r, m.process, callback); err != nil {
		return js.Value{}, err
	}
	return yes(m.r)
}

// write is stream.write(data, callback) at line:17.
func (m *callbacksMod) write(name string, line int, stream js.Value, data string, callback js.Value) (js.Value, error) {
	m.f.At(name, line, 17)
	return streamWrite(m.r, stream, data, callback)
}

func (m *callbacksMod) cursorTo(c js.FunctionCall) (js.Value, error) {
	r := m.r
	stream, x, y, callback := c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3)
	const name = "cursorTo"
	return m.run(name, 35, 5, c, func() (js.Value, error) {
		if err := validateCallback(r, callback); err != nil {
			return js.Value{}, err
		}
		if y.IsFunction() {
			callback, y = y, js.Value{}
		}
		for _, p := range []struct {
			name string
			v    js.Value
			line int
		}{{"x", x, 43}, {"y", y, 44}} {
			if p.v.IsNumber() {
				if f, _ := p.v.ToNumber(); math.IsNaN(f) {
					m.f.At(name, p.line, 29)
					return js.Value{}, errors.ArgValue(r, p.name, p.v, "")
				}
			}
		}
		if stream.IsNullish() || !x.IsNumber() && !y.IsNumber() {
			return m.done(name, 47, callback)
		}
		if !x.IsNumber() {
			m.f.At(name, 51, 36)
			return js.Value{}, errors.Coded(r, "TypeError", "ERR_INVALID_CURSOR_POS", "Cannot set cursor row without setting its column")
		}
		data, err := cursorToData(r, x, y)
		if err != nil {
			return js.Value{}, err
		}
		return m.write(name, 54, stream, data, callback)
	})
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

func (m *callbacksMod) moveCursor(c js.FunctionCall) (js.Value, error) {
	r := m.r
	stream, dx, dy, callback := c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3)
	const name = "moveCursor"
	return m.run(name, 63, 5, c, func() (js.Value, error) {
		if err := validateCallback(r, callback); err != nil {
			return js.Value{}, err
		}
		if stream.IsNullish() || !dx.ToBoolean() && !dy.ToBoolean() {
			return m.done(name, 67, callback)
		}
		var data strings.Builder
		for _, a := range []struct {
			d        js.Value
			line     int
			neg, pos string
		}{{dx, 73, "D", "C"}, {dy, 79, "A", "B"}} {
			m.f.At(name, a.line, 10)
			s, err := numericSign(r, a.d)
			if err != nil {
				return js.Value{}, err
			}
			if s < 0 {
				m.f.At(name, a.line+1, 19)
				text, err := negated(r, a.d)
				if err != nil {
					return js.Value{}, err
				}
				data.WriteString(csi + text + a.neg)
				continue
			}
			m.f.At(name, a.line+2, 17)
			if s, err = numericSign(r, a.d); err != nil {
				return js.Value{}, err
			}
			if s > 0 {
				text, err := m.csiOf(name, a.line+3, a.d, a.pos)
				if err != nil {
					return js.Value{}, err
				}
				data.WriteString(text)
			}
		}
		return m.write(name, 85, stream, data.String(), callback)
	})
}

// csiOf is CSI`${v}suffix` at line:16, which converts v in CSI's frame.
func (m *callbacksMod) csiOf(name string, line int, v js.Value, suffix string) (string, error) {
	if v.IsNumber() {
		f, _ := v.ToNumber()
		s, err := numberString(m.r, f)
		return csi + s + suffix, err
	}
	strs, ok := m.tmpl[suffix]
	if !ok {
		var err error
		if strs, err = m.r.NewArray(m.l.key(""), m.l.key(suffix)); err != nil {
			return "", err
		}
		strs = strs.Keep()
		m.tmpl[suffix] = strs
	}
	m.f.At(name, line, 16)
	out, err := m.l.csiFn(js.FunctionCall{Arguments: []js.Value{strs, v}})
	if err != nil {
		return "", err
	}
	return out.ToString()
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

func (m *callbacksMod) clearLine(c js.FunctionCall) (js.Value, error) {
	r := m.r
	stream, dir, callback := c.Argument(0), c.Argument(1), c.Argument(2)
	const name = "clearLine"
	return m.run(name, 97, 5, c, func() (js.Value, error) {
		if err := validateCallback(r, callback); err != nil {
			return js.Value{}, err
		}
		if stream.IsNullish() {
			return m.done(name, 101, callback)
		}
		m.f.At(name, 106, 9)
		s, err := numericSign(r, dir)
		if err != nil {
			return js.Value{}, err
		}
		data := clearToLineBeginning
		if s >= 0 {
			m.f.At(name, 106, 43)
			if s, err = numericSign(r, dir); err != nil {
				return js.Value{}, err
			}
			data = clearLine
			if s > 0 {
				data = clearToLineEnd
			}
		}
		return m.write(name, 107, stream, data, callback)
	})
}

func (m *callbacksMod) clearScreenDown(c js.FunctionCall) (js.Value, error) {
	stream, callback := c.Argument(0), c.Argument(1)
	const name = "clearScreenDown"
	return m.run(name, 116, 5, c, func() (js.Value, error) {
		if err := validateCallback(m.r, callback); err != nil {
			return js.Value{}, err
		}
		if stream.IsNullish() {
			return m.done(name, 120, callback)
		}
		return m.write(name, 124, stream, clearScreenDown, callback)
	})
}

func loadCallbacks(r *js.Runtime, module js.Value) error {
	l, err := libOf(r)
	if err != nil {
		return err
	}
	if _, err := builtin.Require(r, "internal/readline/utils"); err != nil {
		return err
	}
	process, err := loadProcess(r)
	if err != nil {
		return err
	}
	m := &callbacksMod{r: r, l: l, f: goutil.NewFrames(r, callbacksScript), process: process, fns: map[string]js.Value{}, tmpl: map[string]js.Value{}}
	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	for _, f := range []struct {
		name   string
		length int
		fn     js.Func
	}{
		{"clearLine", 3, m.clearLine},
		{"clearScreenDown", 2, m.clearScreenDown},
		{"cursorTo", 4, m.cursorTo},
		{"moveCursor", 4, m.moveCursor},
	} {
		fn, err := goutil.ScopedFunction(r, f.name, f.length, f.fn)
		if err != nil {
			return err
		}
		m.fns[f.name] = fn.Keep()
		if err := exports.Set(f.name, fn); err != nil {
			return err
		}
	}
	return module.Set("exports", exports)
}

func init() { builtin.RegisterInternal("internal/readline/callbacks", loadCallbacks) }
