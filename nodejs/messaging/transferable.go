package messaging

import (
	"strings"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// node 23.11.1's lib/internal/worker/js_transferable.js in Go: markTransferMode, setup (which gives
// the binding the function that makes a JS transferable from its deserializeInfo), and
// structuredClone over webidl's StructuredSerializeOptions converter. Its functions run in node's
// frames.

func init() { builtin.RegisterInternal("internal/worker/js_transferable", loadTransferable) }

// transferableMod is internal/worker/js_transferable in a Runtime.
type transferableMod struct {
	r *js.Runtime
	b *state
	l *goutil.Lib
	f *goutil.Frames

	errorCtor, converters, convert, clone, options js.Value
}

type transferableKey struct{}

func loadTransferable(r *js.Runtime, module js.Value) error {
	if _, err := builtin.Require(r, "internal/errors"); err != nil {
		return err
	}
	webidl, err := builtin.Require(r, "internal/webidl")
	if err != nil {
		return err
	}
	b, err := stateOf(r)
	if err != nil {
		return err
	}
	t := &transferableMod{r: r, b: b, l: goutil.NewLib(r), f: goutil.NewFrames(r, "node:internal/worker/js_transferable")}
	prims, err := builtin.Primordials(r)
	if err != nil {
		return err
	}
	errorCtor, err := prims.Get("Error")
	if err := keep(&t.errorCtor, errorCtor, err); err != nil {
		return err
	}
	converters, err := t.l.Get(webidl, "converters")
	if err := keep(&t.converters, converters, err); err != nil {
		return err
	}
	seq, err := t.l.Get(t.converters, "sequence<object>")
	if err != nil {
		return err
	}
	def, err := r.NewScopedMethod("defaultValue", 0, t.defaultValue)
	if err != nil {
		return err
	}
	member, err := t.l.Scope("key", t.l.Key("transfer"), "converter", seq, "defaultValue", def)
	if err != nil {
		return err
	}
	members, err := r.NewArray(member)
	if err != nil {
		return err
	}
	convert, err := t.l.Invoke(webidl, "createDictionaryConverter", "webidl.createDictionaryConverter", members)
	if err := keep(&t.convert, convert, err); err != nil {
		return err
	}
	if err := t.l.Set(t.converters, "StructuredSerializeOptions", t.convert); err != nil {
		return err
	}
	null, err := r.ToValue(nil)
	if err != nil {
		return err
	}
	// structuredClone's { __proto__: null, prefix, context }, which the converter only reads.
	options, err := r.NewObjectWithPrototype(null)
	if err := keep(&t.options, options, err); err != nil {
		return err
	}
	if err := t.l.Define(t.options, "prefix", t.l.Key("Failed to execute 'structuredClone'")); err != nil {
		return err
	}
	if err := t.l.Define(t.options, "context", t.l.Key("Options")); err != nil {
		return err
	}
	mark, err := t.l.Function("markTransferMode", 1, t.markTransferMode)
	if err != nil {
		return err
	}
	setup, err := t.l.Function("setup", 0, t.setupFn)
	if err != nil {
		return err
	}
	clone, err := t.l.Function("structuredClone", 2, t.structuredClone)
	if err := keep(&t.clone, clone, err); err != nil {
		return err
	}
	exports, err := t.l.Scope("markTransferMode", mark, "setup", setup, "structuredClone", t.clone,
		"kClone", b.kClone, "kDeserialize", b.kDeserialize, "kTransfer", b.kTransfer, "kTransferList", b.kTransferLst)
	if err != nil {
		return err
	}
	r.SetData(transferableKey{}, t)
	return module.Set("exports", exports)
}

// transferableOf is r's js_transferable, loaded first when r has not loaded it.
func transferableOf(r *js.Runtime) (*transferableMod, error) {
	if t, ok := r.Data(transferableKey{}).(*transferableMod); ok {
		return t, nil
	}
	if _, err := builtin.Require(r, "internal/worker/js_transferable"); err != nil {
		return nil, err
	}
	return r.Data(transferableKey{}).(*transferableMod), nil
}

// defaultValue is StructuredSerializeOptions' transfer default: () => [].
func (t *transferableMod) defaultValue(js.FunctionCall) (js.Value, error) { return t.r.NewArray() }

// markTransferMode(obj, cloneable = false, transferable = false) marks obj's transfer mode; a
// primitive is untransferable already.
func (t *transferableMod) markTransferMode(c js.FunctionCall) (js.Value, error) {
	return js.Value{}, t.mark(c.Argument(0), c.Argument(1).ToBoolean(), c.Argument(2).ToBoolean())
}

func (t *transferableMod) mark(obj js.Value, cloneable, transferable bool) error {
	if !obj.IsObject() {
		return nil
	}
	mode := modeDisallow
	if cloneable {
		mode |= modeCloneable
	}
	if transferable {
		mode |= modeTransferable
	}
	return obj.SetKey(t.b.transferMode, mode)
}

// A Marker is js_transferable's markTransferMode in one Runtime, for a Go module's classes.
type Marker struct{ t *transferableMod }

// MarkerOf is r's Marker.
func MarkerOf(r *js.Runtime) (Marker, error) {
	t, err := transferableOf(r)
	return Marker{t}, err
}

// Mark is markTransferMode(obj, cloneable, transferable).
func (k Marker) Mark(obj js.Value, cloneable, transferable bool) error {
	return k.t.mark(obj, cloneable, transferable)
}

// setupFn is setup(): the binding's create-object function set.
func (t *transferableMod) setupFn(js.FunctionCall) (js.Value, error) { return js.Value{}, t.setup() }

func (t *transferableMod) setup() error {
	fn, err := t.r.NewScopedMethod("", 1, t.createObject)
	if err == nil {
		t.b.createObject = fn.Keep()
	}
	return err
}

// createObject is setup's (deserializeInfo) => new Ctor(), deserializeInfo "module:Constructor"
// ("internal/fs/promises:FileHandle").
func (t *transferableMod) createObject(c js.FunctionCall) (js.Value, error) {
	info := c.Argument(0)
	return t.l.In(t.f, "", 38, 36, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		s := x.ToStr(38, 36, info)
		if x.Err != nil {
			return js.Value{}
		}
		parts := strings.SplitN(s.String(), ":", 3)
		module := parts[0]
		ctor := js.Value{}
		if len(parts) > 1 {
			ctor = x.Text(parts[1])
		}
		mod := x.Do(39, 18, func() (js.Value, error) { return builtin.Require(t.r, module) })
		Ctor := x.GetK(39, 33, mod, ctor)
		if x.Err != nil {
			return js.Value{}
		}
		if !Ctor.IsFunction() || !x.GetK(41, 30, x.Get(41, 21, Ctor, "prototype"), t.b.kDeserialize).IsFunction() {
			if x.Err != nil {
				return js.Value{}
			}
			e := x.Construct(45, 13, t.errorCtor, x.Text("Unknown deserialize spec "+s.String()))
			if x.Err == nil {
				x.Fail(t.r.Throw(e))
			}
			return js.Value{}
		}
		return x.Construct(48, 12, Ctor)
	})
}

// structuredClone(value, options) is the global structuredClone: the options webidl converts, then
// the binding's clone.
func (t *transferableMod) structuredClone(c js.FunctionCall) (js.Value, error) {
	value, options := c.Argument(0), c.Argument(1)
	return t.l.In(t.f, "structuredClone", 113, 3, c.This, t.clone, func(x *goutil.Run) js.Value {
		if len(c.Arguments) == 0 {
			e := x.Do(114, 11, func() (js.Value, error) {
				return nerrors.New(t.r, "", "ERR_MISSING_ARGS", x.Str("The value argument must be specified"))
			})
			if x.Err == nil {
				x.Fail(t.r.Throw(e))
			}
			return js.Value{}
		}
		idl := x.Call(117, 40, t.convert, t.converters, "webidl.converters.StructuredSerializeOptions", options, t.options)
		if x.Err != nil {
			return js.Value{}
		}
		return x.Do(126, 26, func() (js.Value, error) { return t.b.structuredClone(value, idl) })
	})
}

// keep stores v, kept, in dst when err is nil.
func keep(dst *js.Value, v js.Value, err error) error {
	if err == nil {
		*dst = v.Keep()
	}
	return err
}
