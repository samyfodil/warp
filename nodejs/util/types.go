package util

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// internal/util/types, node 23.11.1's lib/internal/util/types.js in Go: the types binding's
// predicates, ArrayBuffer.isView, the typed-array predicates on [[TypedArrayName]], and isKeyObject
// and isCryptoKey, which ask internal/crypto/keys.

const typesScript = "node:internal/util/types"

func init() { builtin.RegisterInternal("internal/util/types", loadTypes) }

// typedArrayPredicates are the module's function declarations in its order: isTypedArray answers any
// typed array, each other one the kind it names.
var typedArrayPredicates = [...]struct{ name, kind string }{
	{"isTypedArray", ""},
	{"isUint8Array", "Uint8Array"},
	{"isUint8ClampedArray", "Uint8ClampedArray"},
	{"isUint16Array", "Uint16Array"},
	{"isUint32Array", "Uint32Array"},
	{"isInt8Array", "Int8Array"},
	{"isInt16Array", "Int16Array"},
	{"isInt32Array", "Int32Array"},
	{"isFloat32Array", "Float32Array"},
	{"isFloat64Array", "Float64Array"},
	{"isBigInt64Array", "BigInt64Array"},
	{"isBigUint64Array", "BigUint64Array"},
}

// keyPredicate is isKeyObject or isCryptoKey: a method named value that answers false without
// OpenSSL, and else what internal/crypto/keys' function of its name answers, read once.
type keyPredicate struct {
	m    *typesMod
	name string
	line int // of its process.versions.openssl test; the require is 5 lines down, the call 8
	fn   js.Value
	self js.Value
}

type typesMod struct {
	r     *js.Runtime
	u     *internalUtil
	sites map[siteKey]js.FrameSite
}

func (m *typesMod) site(line, col int) js.FrameSite {
	k := siteKey{"value", line, col}
	s, ok := m.sites[k]
	if !ok {
		s = m.r.FrameSite("value", typesScript, line, col)
		m.sites[k] = s
	}
	return s
}

func loadTypes(r *js.Runtime, module js.Value) error {
	u, err := of(r)
	if err != nil {
		return err
	}
	m := &typesMod{r: r, u: u, sites: map[siteKey]js.FrameSite{}}
	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	binding, err := builtin.Binding(r, "types")
	if err != nil {
		return err
	}
	if err := exports.CopyDataProperties(binding); err != nil {
		return err
	}
	isView, err := u.primordial("ArrayBufferIsView")
	if err != nil {
		return err
	}
	if err := exports.Set("isArrayBufferView", isView); err != nil {
		return err
	}
	for _, p := range typedArrayPredicates {
		kind := p.kind
		f, err := goutil.RawFunction(r, p.name, 1, func(c js.RawCall) (js.Raw, error) {
			name := c.TypedArrayName(c.Arg(0))
			if kind == "" {
				return js.BoolRaw(name != ""), nil
			}
			return js.BoolRaw(name == kind), nil
		})
		if err != nil {
			return err
		}
		if err := exports.Set(p.name, f); err != nil {
			return err
		}
	}
	for _, k := range []*keyPredicate{{m: m, name: "isKeyObject", line: 83}, {m: m, name: "isCryptoKey", line: 99}} {
		f, err := r.NewScopedMethod("value", 1, func(c js.FunctionCall) (js.Value, error) {
			return k.call(c.This, c.Argument(0))
		})
		if err != nil {
			return err
		}
		k.self = f.Keep()
		if err := exports.DefineDataProperty(k.name, f, false, true, false); err != nil {
			return err
		}
	}
	return module.Set("exports", exports)
}

func (k *keyPredicate) call(this, obj js.Value) (js.Value, error) {
	m := k.m
	return m.u.inV(m.site(k.line, 20), this, k.self, func() (js.Value, error) {
		versions, err := m.u.processGet("versions")
		if err != nil {
			return js.Value{}, err
		}
		m.r.MoveFrame(m.site(k.line, 29))
		if versions.IsNullish() {
			return js.Value{}, m.r.ThrowTypeError("Cannot read properties of %s (reading 'openssl')", versions.String())
		}
		openssl, err := versions.Get("openssl")
		if err != nil {
			return js.Value{}, err
		}
		if !openssl.ToBoolean() {
			return m.r.Bool(false), nil
		}
		if !k.fn.ToBoolean() {
			m.r.MoveFrame(m.site(k.line+5, 28))
			keys, err := builtin.Require(m.r, "internal/crypto/keys")
			if err != nil {
				return js.Value{}, err
			}
			fn, err := keys.Get(k.name)
			if err != nil {
				return js.Value{}, err
			}
			k.fn = fn.Keep()
		}
		m.r.MoveFrame(m.site(k.line+8, 14))
		if !k.fn.IsFunction() {
			return js.Value{}, m.r.ThrowTypeError("%s is not a function", k.name)
		}
		return m.r.Call(k.fn, js.Value{}, obj)
	})
}
