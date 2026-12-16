package util

import (
	"fmt"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
)

// The coded errors of Go modules are internal/errors' own: an instance of the code's class, made as
// node's lib makes it.
func init() {
	nerrors.NodeError = func(r *js.Runtime, kind, code string, args ...js.Value) (js.Value, bool, error) {
		m, cls, ok, err := classOf(r, kind, code)
		if !ok || err != nil {
			return js.Value{}, ok, err
		}
		e, err := m.r.Construct(cls, cls, args...)
		return e, true, err
	}
	nerrors.NodeErrorMessage = func(r *js.Runtime, kind, code, message string) (js.Value, bool, error) {
		m, cls, ok, err := classOf(r, kind, code)
		if !ok || err != nil {
			return js.Value{}, ok, err
		}
		if m.messages[code].spec.base == kSystemError {
			return js.Value{}, true, fmt.Errorf("internal error: %s is a SystemError, made of its context", code)
		}
		m.preset, m.presetOn = m.str(message), true
		e, err := m.r.Construct(cls, cls)
		m.preset, m.presetOn = js.Value{}, false
		return e, true, err
	}
	nerrors.DetermineSpecificType = func(r *js.Runtime, v js.Value) (string, error) {
		m, err := errorsOf(r)
		if err != nil {
			return "", err
		}
		return m.determineSpecificType(js.Value{}, v)
	}
}

// classOf is internal/errors' codes[code], or its class of kind when kind names another of the
// code's classes (codes[code][kind]); ok is false for a code node's table lacks.
func classOf(r *js.Runtime, kind, code string) (*errMod, js.Value, bool, error) {
	m, err := errorsOf(r)
	if err != nil {
		return nil, js.Value{}, false, err
	}
	msg, ok := m.messages[code]
	if !ok || msg.spec == nil {
		return m, js.Value{}, false, nil
	}
	cls, err := m.codes.Get(code)
	if err != nil {
		return m, js.Value{}, true, err
	}
	if kind == "" || kind == kindNames[msg.spec.base] {
		return m, cls, true, nil
	}
	for _, o := range msg.spec.others {
		if kindNames[o] == kind {
			cls, err = cls.Get(kind)
			return m, cls, true, err
		}
	}
	return m, js.Value{}, true, fmt.Errorf("internal error: %s has no %s class", code, kind)
}
