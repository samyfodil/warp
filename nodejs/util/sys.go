package util

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// loadSys is lib/sys.js: util under its old name, with a deprecation warning when first loaded.
func loadSys(r *js.Runtime, module js.Value) error {
	util, err := builtin.Require(r, "util")
	if err != nil {
		return err
	}
	if err := module.Set("exports", util); err != nil {
		return err
	}
	process, err := builtin.Require(r, "process")
	if err != nil {
		return err
	}
	emit, err := process.Get("emitWarning")
	if err != nil {
		return err
	}
	args := make([]js.Value, 3)
	for i, s := range []string{"sys is deprecated. Use util instead.", "DeprecationWarning", "DEP0025"} {
		if args[i], err = r.ToValue(s); err != nil {
			return err
		}
	}
	_, err = r.Call(emit, process, args...)
	return err
}

func init() {
	builtin.RegisterInternal("sys", loadSys)
	builtin.CoreModule("sys", "sys")
}
