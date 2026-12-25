package modules

import (
	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/util"
)

const assertScript = "node:internal/modules/esm/assert"

// kImplicitTypeAttribute is the type the HTML spec implies, which an import may not name.
const kImplicitTypeAttribute = "javascript"

func init() { register("internal/modules/esm/assert", (*mod).assertExports) }

// makeAssert makes assert's validateAttributes and its formatTypeMap, an object of null prototype
// that validateAttributes reads by the format, as a property key.
func (e *esmMod) makeAssert() error {
	var err error
	if e.formatTypeMap, err = e.m.object(e.m.null, "builtin", kImplicitTypeAttribute, "commonjs", kImplicitTypeAttribute,
		"json", "json", "module", kImplicitTypeAttribute, "wasm", kImplicitTypeAttribute); err != nil {
		return err
	}
	return e.function(&e.validateAttributesFn, "validateAttributes", 2, func(c js.FunctionCall) (out js.Value, err error) {
		err = e.assertF.Method("validateAttributes", 57, 16, c.This, e.validateAttributesFn, func() (err error) {
			out, err = e.validateAttributes(c.Argument(0), c.Argument(1), c.Argument(2))
			return err
		})
		return out, err
	})
}

func (m *mod) assertExports() (js.Value, error) {
	e, err := m.esmOf()
	if err != nil {
		return js.Value{}, err
	}
	return e.m.object(js.Value{}, "kImplicitTypeAttribute", kImplicitTypeAttribute, "validateAttributes", e.validateAttributesFn)
}

// validateAttributes is node's validateAttributes(url, format, importAttributes = { __proto__: null }):
// true when the import's attributes suit the module's format, or the error saying how they do not.
func (e *esmMod) validateAttributes(url, format, attrs js.Value) (js.Value, error) {
	const fn = "validateAttributes"
	r, f := e.m.r, e.assertF
	yes := r.Bool(true)
	if attrs.IsUndefined() {
		f.At(fn, 63, 34)
		validType, err := e.formatTypeMap.GetKey(format)
		if err != nil || !validType.IsString() || validType.EqualsString(kImplicitTypeAttribute) {
			return yes, err
		}
		f.At(fn, 88, 15)
		return js.Value{}, nerrors.ThrowNew(r, "", "ERR_IMPORT_ATTRIBUTE_MISSING", url, "type", validType)
	}
	keys, err := r.Call(e.objectKeys, js.Value{}, attrs)
	if err != nil {
		return js.Value{}, err
	}
	n, err := keys.Length()
	if err != nil {
		return js.Value{}, err
	}
	for i := range n {
		k, err := keys.GetIndex(i)
		if err != nil {
			return js.Value{}, err
		}
		if k.EqualsString("type") {
			continue
		}
		f.At(fn, 60, 75)
		v, err := attrs.GetKey(k)
		if err != nil {
			return js.Value{}, err
		}
		f.At(fn, 60, 13)
		return js.Value{}, nerrors.ThrowNew(r, "", "ERR_IMPORT_ATTRIBUTE_UNSUPPORTED", k, v)
	}
	f.At(fn, 63, 34)
	validType, err := e.formatTypeMap.GetKey(format)
	if err != nil || !validType.IsString() {
		return yes, err
	}
	hasType := func(line int) (bool, error) {
		f.At(fn, line, 12)
		has, err := r.Call(e.hasOwn, js.Value{}, attrs, e.m.str("type"))
		return has.ToBoolean(), err
	}
	invalid := func(line int) (js.Value, error) {
		f.At(fn, line, 54)
		typ, err := attrs.Get("type")
		if err != nil {
			return js.Value{}, err
		}
		f.At(fn, line, 14)
		return js.Value{}, e.invalidType(url, typ)
	}
	if validType.EqualsString(kImplicitTypeAttribute) {
		if has, err := hasType(74); err != nil || !has {
			return yes, err
		}
		return invalid(77)
	}
	f.At(fn, 79, 27)
	typ, err := attrs.Get("type")
	if err != nil || typ.StrictEquals(validType) {
		return yes, err
	}
	if has, err := hasType(86); err != nil || !has {
		if err != nil {
			return js.Value{}, err
		}
		f.At(fn, 88, 15)
		return js.Value{}, nerrors.ThrowNew(r, "", "ERR_IMPORT_ATTRIBUTE_MISSING", url, "type", validType)
	}
	return invalid(90)
}

// invalidType is node's handleInvalidType(url, type), in its frame: the error for a type attribute
// that is no string, no type node knows, or not this module's.
func (e *esmMod) invalidType(url, typ js.Value) error {
	const fn = "handleInvalidType"
	r, f := e.m.r, e.assertF
	return f.In(fn, 101, 3, func() error {
		if _, err := util.Validate(r, util.ValidateString, typ, e.m.str("type")); err != nil {
			return err
		}
		if !typ.EqualsString("json") {
			f.At(fn, 105, 11)
			return nerrors.ThrowNew(r, "", "ERR_IMPORT_ATTRIBUTE_UNSUPPORTED", "type", typ)
		}
		f.At(fn, 109, 9)
		return nerrors.ThrowNew(r, "", "ERR_IMPORT_ATTRIBUTE_TYPE_INCOMPATIBLE", url, typ)
	})
}
