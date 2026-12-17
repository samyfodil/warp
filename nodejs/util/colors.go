package util

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// internal/util/colors, node 23.11.1's lib/internal/util/colors.js in Go: the escape codes the REPL
// and errors print with, set by refresh from whether stderr takes colors.

const colorsScript = "node:internal/util/colors"

func init() { builtin.RegisterInternal("internal/util/colors", loadColors) }

// colorCode is an export refresh sets: its value when stderr takes colors, and the column of the
// assignment's `=` on its line.
type colorCode struct {
	name string
	on   any
	off  any
	col  int
}

// colorCodes are in refresh's order of assignment; the literal leaves yellow out, which refresh adds
// last.
var colorCodes = [...]colorCode{
	{"blue", "\u001b[34m", "", 27},
	{"green", "\u001b[32m", "", 28},
	{"white", "\u001b[39m", "", 28},
	{"yellow", "\u001b[33m", "", 29},
	{"red", "\u001b[31m", "", 26},
	{"gray", "\u001b[90m", "", 27},
	{"clear", "\u001bc", "", 28},
	{"reset", "\u001b[0m", "", 28},
	{"hasColors", true, false, 32},
}

// colorsMod is internal/util/colors in a Runtime.
type colorsMod struct {
	r       *js.Runtime
	u       *internalUtil
	sites   map[siteKey]js.FrameSite
	exports js.Value
	tty     js.Value // internal/tty, required on first use
	keys    [len(colorCodes)]js.Value

	shouldColorizeFn, refreshFn js.Value
}

func (m *colorsMod) at(name string, line, col int) { m.r.MoveFrame(m.site(name, line, col)) }

func (m *colorsMod) site(name string, line, col int) js.FrameSite {
	k := siteKey{name, line, col}
	s, ok := m.sites[k]
	if !ok {
		s = m.r.FrameSite(name, colorsScript, line, col)
		m.sites[k] = s
	}
	return s
}

func loadColors(r *js.Runtime, module js.Value) error {
	u, err := of(r)
	if err != nil {
		return err
	}
	m := &colorsMod{r: r, u: u, sites: map[siteKey]js.FrameSite{}}
	if m.exports, err = r.NewObject(); err != nil {
		return err
	}
	m.exports = m.exports.Keep()
	for i, c := range colorCodes {
		k, err := r.Key(c.name)
		if err != nil {
			return err
		}
		m.keys[i] = k.Keep()
		if c.name == "yellow" {
			continue
		}
		v, err := r.ToValue(c.off)
		if err != nil {
			return err
		}
		if err := m.exports.Set(c.name, v); err != nil {
			return err
		}
	}
	if m.shouldColorizeFn, err = r.NewScopedMethod("shouldColorize", 1, func(c js.FunctionCall) (js.Value, error) {
		return m.shouldColorize(c.This, c.Argument(0))
	}); err != nil {
		return err
	}
	m.shouldColorizeFn = m.shouldColorizeFn.Keep()
	if m.refreshFn, err = r.NewScopedMethod("refresh", 0, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, m.refresh(c.This)
	}); err != nil {
		return err
	}
	m.refreshFn = m.refreshFn.Keep()
	if err := m.exports.Set("shouldColorize", m.shouldColorizeFn); err != nil {
		return err
	}
	if err := m.exports.Set("refresh", m.refreshFn); err != nil {
		return err
	}
	if err := module.Set("exports", m.exports); err != nil {
		return err
	}
	return m.refresh(m.exports)
}

// shouldColorize reports whether stream takes colors: FORCE_COLOR's depth when it is set, else a TTY
// stream's own depth (any TTY without getColorDepth takes them). A stream that is no TTY gives its
// isTTY back.
func (m *colorsMod) shouldColorize(this, stream js.Value) (js.Value, error) {
	const name = "shouldColorize"
	return m.u.inV(m.site(name, 19, 17), this, m.shouldColorizeFn, func() (js.Value, error) {
		env, err := m.u.processGet("env")
		if err != nil {
			return js.Value{}, err
		}
		m.at(name, 19, 21)
		if env.IsNullish() {
			return js.Value{}, m.r.ThrowTypeError("Cannot read properties of %s (reading 'FORCE_COLOR')", env.String())
		}
		force, err := env.Get("FORCE_COLOR")
		if err != nil {
			return js.Value{}, err
		}
		if !force.IsUndefined() {
			if m.tty.IsUndefined() {
				m.at(name, 20, 14)
				tty, err := builtin.Require(m.r, "internal/tty")
				if err != nil {
					return js.Value{}, err
				}
				m.tty = tty.Keep()
			}
			m.at(name, 20, 31)
			f, err := m.tty.Get("getColorDepth")
			if err != nil {
				return js.Value{}, err
			}
			m.at(name, 20, 32)
			if !f.IsFunction() {
				return js.Value{}, m.r.ThrowTypeError("lazyInternalTTY(...).getColorDepth is not a function")
			}
			d, err := m.r.Call(f, m.tty)
			if err != nil {
				return js.Value{}, err
			}
			m.at(name, 20, 48)
			gt, err := m.r.GreaterThan(d, m.r.Number(2))
			return m.r.Bool(gt), err
		}
		if stream.IsNullish() {
			return js.Value{}, nil
		}
		m.at(name, 22, 18)
		tty, err := stream.Get("isTTY")
		if err != nil || !tty.ToBoolean() {
			return tty, err
		}
		m.at(name, 23, 21)
		depth, err := stream.Get("getColorDepth")
		if err != nil {
			return js.Value{}, err
		}
		if !depth.IsFunction() {
			return m.r.Bool(true), nil
		}
		m.at(name, 24, 16)
		if depth, err = stream.Get("getColorDepth"); err != nil {
			return js.Value{}, err
		}
		if !depth.IsFunction() {
			return js.Value{}, m.r.ThrowTypeError("stream.getColorDepth is not a function")
		}
		d, err := m.r.Call(depth, stream)
		if err != nil {
			return js.Value{}, err
		}
		m.at(name, 24, 32)
		gt, err := m.r.GreaterThan(d, m.r.Number(2))
		return m.r.Bool(gt), err
	})
}

// refresh sets the codes from whether process.stderr takes colors, as module.exports.shouldColorize
// says.
func (m *colorsMod) refresh(this js.Value) error {
	const name = "refresh"
	return m.u.in(m.site(name, 27, 24), this, m.refreshFn, func() error {
		f, err := m.exports.Get("shouldColorize")
		if err != nil {
			return err
		}
		m.at(name, 27, 47)
		stderr, err := m.u.processGet("stderr")
		if err != nil {
			return err
		}
		m.at(name, 27, 24)
		if !f.IsFunction() {
			return m.r.ThrowTypeError("module.exports.shouldColorize is not a function")
		}
		on, err := m.r.Call(f, m.exports, stderr)
		if err != nil {
			return err
		}
		colored, line := on.ToBoolean(), 38
		if colored {
			line = 28
		}
		for i, c := range colorCodes {
			x := c.off
			if colored {
				x = c.on
			}
			v, err := m.r.ToValue(x)
			if err != nil {
				return err
			}
			m.at(name, line+i, c.col)
			if err := m.exports.SetKeyValue(m.keys[i], v); err != nil {
				return err
			}
		}
		return nil
	})
}
