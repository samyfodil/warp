// Package warning raises node's process warnings from Go modules.
package warning

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/require"
)

type stateKey struct{}

// ExperimentalWarnings is internal/util's experimentalWarnings, the Set of the features warned on.
func ExperimentalWarnings(r *js.Runtime) (js.Value, error) {
	if s, ok := r.Data(stateKey{}).(js.Value); ok {
		return s, nil
	}
	s, err := r.NewSet()
	if err != nil {
		return js.Value{}, err
	}
	s = s.Keep()
	r.SetData(stateKey{}, s)
	return s, nil
}

// Experimental is node's emitExperimentalWarning: process.emitWarning("<feature> is an experimental
// feature and might change at any time", "ExperimentalWarning"), once per feature per runtime.
func Experimental(r *js.Runtime, feature string) error {
	seen, err := ExperimentalWarnings(r)
	if err != nil {
		return err
	}
	name, err := r.ToValue(feature)
	if err != nil {
		return err
	}
	if has, err := seen.SetHas(name); err != nil || has {
		return err
	}
	if err := seen.SetAdd(name); err != nil {
		return err
	}
	process, err := require.Require(r, "process")
	if err != nil {
		return err
	}
	emit, err := process.Get("emitWarning")
	if err != nil {
		return err
	}
	msg, err := r.ToValue(feature + " is an experimental feature and might change at any time")
	if err != nil {
		return err
	}
	kind, err := r.ToValue("ExperimentalWarning")
	if err != nil {
		return err
	}
	_, err = emit.Call(process, msg, kind)
	return err
}

// Plain is node's ProcessEmitWarning: process.emitWarning(msg).
func Plain(r *js.Runtime, msg string) error {
	process, err := require.Require(r, "process")
	if err != nil {
		return err
	}
	emit, err := process.Get("emitWarning")
	if err != nil {
		return err
	}
	m, err := r.ToValue(msg)
	if err != nil {
		return err
	}
	_, err = emit.Call(process, m)
	return err
}

// Emit is process.emitWarning(msg, kind, code), or process.emitWarning(msg, kind) for code "".
func Emit(r *js.Runtime, msg, kind, code string) error {
	process, err := require.Require(r, "process")
	if err != nil {
		return err
	}
	emit, err := process.Get("emitWarning")
	if err != nil {
		return err
	}
	strs := []string{msg, kind, code}
	if code == "" {
		strs = strs[:2]
	}
	args := make([]js.Value, len(strs))
	for i, s := range strs {
		if args[i], err = r.ToValue(s); err != nil {
			return err
		}
	}
	_, err = emit.Call(process, args...)
	return err
}
