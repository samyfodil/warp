package require

import (
	"slices"

	"github.com/samyfodil/warp/hostmod"
	"github.com/samyfodil/warp/js"
)

// RegisterHostModules makes each interface reg provides a native module, under the names
// js.HostModuleSpecifiers gives it: require() of one returns an object of the functions and
// classes its ES module exports (the same values, so instances and identity are shared). Enable
// installs reg on its runtime (js.Runtime.SetHostModules), which then imports the same modules
// as ES modules.
func (r *Registry) RegisterHostModules(reg *hostmod.Registry) error {
	names, err := js.HostModuleSpecifiers(reg)
	if err != nil {
		return err
	}
	r.Lock()
	r.hostmods = reg
	r.Unlock()
	for name := range names {
		r.RegisterNativeModule(name, func(rt *js.Runtime, module js.Value) error {
			exports, err := rt.HostModuleExports(name)
			if err != nil {
				return err
			}
			obj, err := rt.NewObject()
			if err != nil {
				return err
			}
			keys := make([]string, 0, len(exports))
			for k := range exports {
				keys = append(keys, k)
			}
			slices.Sort(keys)
			for _, k := range keys {
				if err := obj.Set(k, exports[k]); err != nil {
					return err
				}
			}
			return module.Set("exports", obj)
		})
	}
	return nil
}
