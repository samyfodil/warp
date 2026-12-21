package builtin

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/require"
)

// ProcessEmitWarning is node's ProcessEmitWarningGeneric: process.emitWarning(warning, typ, code),
// typ and code left out when empty, and nothing when process.emitWarning is not a function.
func ProcessEmitWarning(r *js.Runtime, warning, typ, code string) error {
	proc, err := require.Require(r, "process")
	if err != nil {
		return err
	}
	emit, err := proc.Get("emitWarning")
	if err != nil || !emit.IsFunction() {
		return err
	}
	strs := []string{warning}
	if typ != "" {
		strs = append(strs, typ)
		if code != "" {
			strs = append(strs, code)
		}
	}
	args := make([]js.Value, len(strs))
	for i, s := range strs {
		if args[i], err = r.ToValue(s); err != nil {
			return err
		}
	}
	_, err = r.Call(emit, proc, args...)
	return err
}

type emitWarningSyncKey struct{}

// SetEmitWarningSync is the process binding's setEmitWarningSync: fn is what
// ProcessEmitWarningSync calls.
func SetEmitWarningSync(r *js.Runtime, fn js.Value) { r.SetData(emitWarningSyncKey{}, fn.Keep()) }

// ProcessEmitWarningSync is node's: the function setEmitWarningSync was given, which node's
// bootstrap makes internal/process/warning's emitWarningSync, called with message.
func ProcessEmitWarningSync(r *js.Runtime, message string) error {
	emit, ok := r.Data(emitWarningSyncKey{}).(js.Value)
	if !ok {
		w, err := Require(r, "internal/process/warning")
		if err != nil {
			return err
		}
		if emit, err = w.Get("emitWarningSync"); err != nil {
			return err
		}
	}
	m, err := r.ToValue(message)
	if err != nil {
		return err
	}
	_, err = r.Call(emit, js.Value{}, m)
	return err
}

type envWarningKey struct{}

// EmitProcessEnvWarning is node's Environment::EmitProcessEnvWarning: true the first time only.
// process.env's warning for a value other than a string, number or boolean (DEP0104) and
// Decipheriv's for a short GCM tag (DEP0182) share it.
func EmitProcessEnvWarning(r *js.Runtime) bool {
	if r.Data(envWarningKey{}) != nil {
		return false
	}
	r.SetData(envWarningKey{}, true)
	return true
}
