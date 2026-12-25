package builtin

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
)

// internal/test/binding (lib/internal/test/binding.js): internalBinding, but for the bindings named
// internal_only*, and primordials, for node's tests under --expose-internals. Loading it warns, and a
// preloaded one puts both on globalThis.

func init() { RegisterInternal("internal/test/binding", loadTestBinding) }

func loadTestBinding(r *js.Runtime, module js.Value) error {
	m, err := loaders(r)
	if err != nil {
		return err
	}
	l, f := goutil.NewLib(r), goutil.NewFrames(r, "node:internal/test/binding")
	var filtered js.Value
	filtered, err = l.Function("filteredInternalBinding", 1, func(c js.FunctionCall) (js.Value, error) {
		id := c.Argument(0)
		return l.In(f, "filteredInternalBinding", 17, 7, js.Value{}, filtered, func(x *goutil.Run) js.Value {
			if !m.startsWith(x, 17, 7, id, "internal_only") {
				return x.Do(25, 10, func() (js.Value, error) { return m.callInternalBinding(id) })
			}
			s := x.ToStr(21, 19, id)
			if x.Err != nil {
				return js.Value{}
			}
			e := x.Construct(21, 19, m.prim[pError], x.Text("No such binding: "+s.String()))
			x.Set(22, 11, e, "code", x.Str("ERR_INVALID_MODULE"))
			if x.Err == nil {
				x.At(23, 5)
				x.Fail(r.Throw(e))
			}
			return js.Value{}
		})
	})
	if err != nil {
		return err
	}
	filtered = filtered.Keep()
	_, err = l.In(f, "", 9, 9, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		x.Invoke(9, 9, m.process, "emitWarning", "process.emitWarning",
			x.Text("These APIs are for internal testing only. Do not use them."), x.Str("internal/test/binding"))
		if x.Get(28, 12, module, "isPreloading").ToBoolean() {
			global := x.Get(6, 3, m.primordials, "globalThis")
			x.Set(29, 14, global, "internalBinding", filtered)
			x.Set(30, 14, global, "primordials", m.primordials)
		}
		x.Set(33, 8, module, "exports", x.Object("internalBinding", filtered, "primordials", m.primordials))
		return js.Value{}
	})
	return err
}
