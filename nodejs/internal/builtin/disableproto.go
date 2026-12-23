package builtin

import (
	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
)

// disableProto is node's InitializeContextRuntime's --disable-proto for the context of global, as
// node makes each context: Object.prototype.__proto__ deleted ("delete"), or made an accessor whose
// getter and setter are one function, of the context, that throws ERR_PROTO_ACCESS ("throw").
func disableProto(r *js.Runtime, global js.Value) error {
	mode := OptionString(r, "--disable-proto")
	if mode == "" {
		return nil
	}
	return r.InContext(global, func() error {
		object, err := global.Get("Object")
		if err != nil {
			return err
		}
		proto, err := object.Get("prototype")
		if err != nil {
			return err
		}
		if mode == "delete" {
			return proto.Delete("__proto__")
		}
		thrower, err := r.NewFunction("", func(js.FunctionCall) (js.Value, error) {
			return js.Value{}, nerrors.Throw(nerrors.NewNativeError(r, "Error", "ERR_PROTO_ACCESS",
				"Accessing Object.prototype.__proto__ has been disallowed with --disable-proto=throw"))
		})
		if err != nil {
			return err
		}
		return proto.DefineAccessorProperty("__proto__", thrower, thrower, false, true)
	})
}
