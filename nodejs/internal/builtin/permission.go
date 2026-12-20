package builtin

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/buffer"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
)

func init() { RegisterInternal("internal/process/permission", loadPermission) }

// permissionScopes are the scopes node's permission model knows (src/permission/permission.h).
var permissionScopes = map[string]bool{"fs": true, "fs.read": true, "fs.write": true, "child": true, "worker": true,
	"wasi": true, "inspector": true}

// permissionBinding is internalBinding('permission'). warp runs as node does without --permission:
// a scope the model knows is granted, whatever the reference, and any other is not.
func permissionBinding(r *js.Runtime) (js.Value, error) {
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	err = goutil.SetFunc(r, o, "has", func(c js.FunctionCall) (js.Value, error) {
		scope := c.Argument(0)
		return r.Bool(scope.IsString() && permissionScopes[scope.String()]), nil
	})
	if err != nil {
		return js.Value{}, err
	}
	return o, frozenBinding(r, o)
}

// frozenBinding freezes binding o, made with Object.prototype, as an instance of its template, as
// node freezes the builtins and permission bindings once their template has made them.
func frozenBinding(r *js.Runtime, o js.Value) error {
	if err := templateInstance(r, o); err != nil {
		return err
	}
	return o.SetIntegrityLevel(true)
}

// loadPermission is node's internal/process/permission: a frozen object of no prototype whose
// isEnabled is --permission's value, read at its first call, and whose has validates scope and
// reference (a Buffer as a buffer, anything else as a string) and asks the binding.
func loadPermission(r *js.Runtime, module js.Value) error {
	l, f := goutil.NewLib(r), goutil.NewFrames(r, "node:internal/process/permission")
	binding, err := Binding(r, "permission")
	if err != nil {
		return err
	}
	bindingHas, err := binding.Get("has")
	if err != nil {
		return err
	}
	binding, bindingHas = binding.Keep(), bindingHas.Keep()
	var enabled js.Value
	isEnabled, err := r.NewMethod("isEnabled", 0, func(js.FunctionCall) (js.Value, error) {
		if enabled.IsUndefined() {
			v, err := r.ToValue(OptionValue("--permission"))
			if err != nil {
				return js.Value{}, err
			}
			enabled = v.Keep()
		}
		return enabled, nil
	})
	if err != nil {
		return err
	}
	has, err := r.NewMethod("has", 2, func(c js.FunctionCall) (js.Value, error) {
		scope, ref := c.Argument(0), c.Argument(1)
		return l.In(f, "has", 24, 5, c.This, js.Value{}, func(x *goutil.Run) js.Value {
			x.Do(24, 5, func() (js.Value, error) { return js.Value{}, nerrors.ValidateString(r, scope, "scope") })
			if !ref.IsNullish() {
				isBuffer := x.Do(27, 11, func() (js.Value, error) {
					ok, err := buffer.IsBuffer(r, ref)
					return r.Bool(ok), err
				})
				if isBuffer.ToBoolean() {
					x.Do(28, 9, func() (js.Value, error) { return js.Value{}, nerrors.ValidateBuffer(r, ref, "reference") })
				} else {
					x.Do(30, 9, func() (js.Value, error) { return js.Value{}, nerrors.ValidateString(r, ref, "reference") })
				}
			}
			return x.Call(34, 23, bindingHas, binding, "permission.has", scope, ref)
		})
	})
	if err != nil {
		return err
	}
	null, err := r.ToValue(nil)
	if err != nil {
		return err
	}
	keys := make([]js.PropKey, 2)
	for i, name := range []string{"isEnabled", "has"} {
		if keys[i], err = r.PropKey(name); err != nil {
			return err
		}
	}
	exports, err := r.NewObjectWith(null, keys, []js.Value{isEnabled, has})
	if err != nil {
		return err
	}
	if err := exports.SetIntegrityLevel(true); err != nil {
		return err
	}
	return module.Set("exports", exports)
}
