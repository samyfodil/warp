package util

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// internal/util/diff, node 23.11.1's lib/internal/util/diff.js in Go: util.diff, the edit script
// between two strings or two string arrays.

const diffScript = "node:internal/util/diff"

func init() { builtin.RegisterInternal("internal/util/diff", loadDiff) }

// diffMod is internal/util/diff in a Runtime.
type diffMod struct {
	r     *js.Runtime
	u     *internalUtil
	sites map[siteKey]js.FrameSite

	myersDiff, diffFn, validateInputFn js.Value
}

func (m *diffMod) at(name string, line, col int) { m.r.MoveFrame(m.site(name, line, col)) }

func (m *diffMod) site(name string, line, col int) js.FrameSite {
	k := siteKey{name, line, col}
	s, ok := m.sites[k]
	if !ok {
		s = m.r.FrameSite(name, diffScript, line, col)
		m.sites[k] = s
	}
	return s
}

func loadDiff(r *js.Runtime, module js.Value) error {
	u, err := of(r)
	if err != nil {
		return err
	}
	if _, err := builtin.Require(r, "internal/validators"); err != nil {
		return err
	}
	myers, err := builtin.Require(r, "internal/assert/myers_diff")
	if err != nil {
		return err
	}
	myersDiff, err := myers.Get("myersDiff")
	if err != nil {
		return err
	}
	m := &diffMod{r: r, u: u, sites: map[siteKey]js.FrameSite{}, myersDiff: myersDiff.Keep()}
	if m.validateInputFn, err = goutil.ScopedFunction(r, "validateInput", 2, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, m.validateInput(c.This, c.Argument(0), c.Argument(1))
	}); err != nil {
		return err
	}
	m.validateInputFn = m.validateInputFn.Keep()
	if m.diffFn, err = goutil.ScopedFunction(r, "diff", 2, func(c js.FunctionCall) (js.Value, error) {
		return m.diff(c.This, c.Argument(0), c.Argument(1))
	}); err != nil {
		return err
	}
	m.diffFn = m.diffFn.Keep()
	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	if err := exports.Set("diff", m.diffFn); err != nil {
		return err
	}
	return module.Set("exports", exports)
}

// validateInput throws unless value is a string or an array of strings.
func (m *diffMod) validateInput(this, value, name js.Value) error {
	const fn = "validateInput"
	return m.u.in(m.site(fn, 12, 7), this, m.validateInputFn, func() error {
		m.at(fn, 12, 8)
		is, err := m.u.callPrimordial("ArrayIsArray", value)
		if err != nil {
			return err
		}
		v := ValidateString
		if is.ToBoolean() {
			v = ValidateStringArray
			m.at(fn, 17, 3)
		} else {
			m.at(fn, 13, 5)
		}
		_, err = Validate(m.r, v, value, name)
		return err
	})
}

// diff is the function of that name: the edits from actual to expected, first edit first, as pairs of
// an operation (-1 delete, 0 keep, 1 insert) and the line or character.
func (m *diffMod) diff(this, actual, expected js.Value) (js.Value, error) {
	const fn = "diff"
	return m.u.inV(m.site(fn, 29, 7), this, m.diffFn, func() (js.Value, error) {
		if actual.StrictEquals(expected) {
			return m.r.NewArray()
		}
		for i, arg := range [2]js.Value{actual, expected} {
			m.at(fn, 34+i, 3)
			if err := m.validateInput(js.Value{}, arg, m.u.str([2]string{"actual", "expected"}[i])); err != nil {
				return js.Value{}, err
			}
		}
		m.at(fn, 37, 32)
		script, err := m.r.Call(m.myersDiff, js.Value{}, actual, expected)
		if err != nil {
			return js.Value{}, err
		}
		m.at(fn, 37, 10)
		return m.u.callPrimordial("ArrayPrototypeReverse", script)
	})
}
