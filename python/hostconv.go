package python

import (
	"errors"
	"fmt"
	"math"
	"math/big"
	"reflect"
	"strings"
	"unicode/utf8"

	"github.com/samyfodil/warp/hostmod"
	pyrt "github.com/samyfodil/warp/internal/py/runtime"
	"github.com/samyfodil/wazy/component"
)

// conv converts one call's values between Python objects and hostmod's canonical Go form, as
// componentize-py's runtime lowers and lifts them, with its unchecked extractions (which abort the
// component) raising the exception CPython raises for the same conversion instead.
type conv struct {
	hw    *hostWorld
	fn    *hostFunc
	moves []move
}

type move struct {
	obj pyrt.Value
	tag uint32
}

// shapeError is a value an implementation returned that is not of its declared type: a trap.
type shapeError struct{ msg string }

func (e *shapeError) Error() string { return e.msg }

func shapef(format string, args ...any) error { return &shapeError{fmt.Sprintf(format, args...)} }

func (c *conv) lift(err error) error {
	var se *shapeError
	if errors.As(err, &se) {
		return c.hw.trap(fmt.Errorf("%s: %s", c.fn.f.Name, se.msg))
	}
	return err
}

func typeErr(format string, args ...any) error {
	return pyrt.RaiseNew("TypeError", fmt.Sprintf(format, args...))
}

var intRange = map[string][2]*big.Int{
	"s8":  {big.NewInt(math.MinInt8), big.NewInt(math.MaxInt8)},
	"u8":  {big.NewInt(0), big.NewInt(math.MaxUint8)},
	"s16": {big.NewInt(math.MinInt16), big.NewInt(math.MaxInt16)},
	"u16": {big.NewInt(0), big.NewInt(math.MaxUint16)},
	"s32": {big.NewInt(math.MinInt32), big.NewInt(math.MaxInt32)},
	"u32": {big.NewInt(0), big.NewInt(math.MaxUint32)},
	"s64": {big.NewInt(math.MinInt64), big.NewInt(math.MaxInt64)},
	"u64": {big.NewInt(0), new(big.Int).SetUint64(math.MaxUint64)},
}

func (c *conv) desc(t component.TypeRef) component.TypeDesc {
	if t.TypeIndex == nil {
		return component.PrimitiveDesc{Prim: t.Primitive}
	}
	return c.fn.resolve(*t.TypeIndex)
}

func (c *conv) name(t component.TypeRef) string { return camelName(c.fn.f.Sig.TypeNames[*t.TypeIndex]) }

func (c *conv) typeName(v pyrt.Value) string { return c.hw.rt.r.TypeName(v) }

// toGo lowers v, of WIT type t.
func (c *conv) toGo(v pyrt.Value, t component.TypeRef) (hostmod.Value, error) {
	r := c.hw.rt.r
	switch d := c.desc(t).(type) {
	case component.PrimitiveDesc:
		return c.primToGo(v, d.Prim)
	case component.RecordDesc:
		out := make([]hostmod.Value, len(d.Fields))
		for i, f := range d.Fields {
			fv, err := r.GetAttr(v, snakeName(f.Name))
			if err != nil {
				return nil, err
			}
			if out[i], err = c.toGo(r.Hold(fv), f.Type); err != nil {
				return nil, err
			}
		}
		return out, nil
	case component.VariantDesc:
		typ := r.TypeOf(v)
		for i, cs := range d.Cases {
			cls, err := c.hw.class(c.fn.iface.module, c.name(t)+"_"+camelName(cs.Name))
			if err != nil {
				return nil, err
			}
			if cls != typ {
				continue
			}
			if cs.Type == nil {
				return hostmod.VariantValue{Disc: uint32(i)}, nil
			}
			pv, err := r.GetAttr(v, "value")
			if err != nil {
				return nil, err
			}
			p, err := c.toGo(r.Hold(pv), *cs.Type)
			if err != nil {
				return nil, err
			}
			return hostmod.VariantValue{Disc: uint32(i), Payload: p}, nil
		}
		return nil, typeErr("expected a case of %s, got '%s'", c.name(t), c.typeName(v))
	case component.EnumDesc:
		n, err := c.memberValue(v, "enum "+c.name(t))
		if err != nil {
			return nil, err
		}
		if n >= uint64(len(d.Cases)) {
			return nil, pyrt.RaiseNew("ValueError", fmt.Sprintf("%d is not a valid %s", n, c.name(t)))
		}
		return uint32(n), nil
	case component.FlagsDesc:
		n, err := c.memberValue(v, "flags "+c.name(t))
		if err != nil {
			return nil, err
		}
		if n>>len(d.Names) != 0 {
			return nil, pyrt.RaiseNew("ValueError", fmt.Sprintf("%d is not a valid %s", n, c.name(t)))
		}
		return uint32(n), nil
	case component.OptionDesc:
		if r.IsNone(v) {
			return nil, nil
		}
		if isOption(c.fn, d.Element) {
			pv, err := r.GetAttr(v, "value")
			if err != nil {
				return nil, err
			}
			if r.IsNone(pv) {
				// wazy's canonical form has no Some(None): an option's value is nil or the inner one.
				return nil, pyrt.RaiseNew("ValueError", "Some(None) of a nested option has no canonical Go form")
			}
			v = r.Hold(pv)
		}
		return c.toGo(v, d.Element)
	case component.ResultDesc:
		typ := r.TypeOf(v)
		ok, err := c.hw.class("componentize_py_types", "Ok")
		if err != nil {
			return nil, err
		}
		er, err := c.hw.class("componentize_py_types", "Err")
		if err != nil {
			return nil, err
		}
		var arm *component.TypeRef
		var rv hostmod.ResultValue
		switch typ {
		case ok:
			arm = d.Ok
		case er:
			arm, rv.IsErr = d.Err, true
		default:
			return nil, typeErr("expected Ok or Err, got '%s'", c.typeName(v))
		}
		if arm != nil {
			pv, err := r.GetAttr(v, "value")
			if err != nil {
				return nil, err
			}
			if rv.Payload, err = c.toGo(r.Hold(pv), *arm); err != nil {
				return nil, err
			}
		}
		return rv, nil
	case component.TupleDesc:
		if !r.IsTuple(v) {
			return nil, typeErr("'%s' object cannot be converted to 'PyTuple'", c.typeName(v))
		}
		items, err := r.Items(v)
		if err != nil {
			return nil, err
		}
		if len(items) != len(d.Elements) {
			return nil, typeErr("expected a tuple of %d elements, got %d", len(d.Elements), len(items))
		}
		out := make([]hostmod.Value, len(items))
		for i, e := range d.Elements {
			if out[i], err = c.toGo(items[i], e); err != nil {
				return nil, err
			}
		}
		return out, nil
	case component.ListDesc:
		return c.listToGo(v, d.Element, -1)
	case component.FixedListDesc:
		return c.listToGo(v, d.Element, int(d.Length))
	case component.MapDesc:
		if !r.IsDict(v) {
			return nil, typeErr("'%s' object cannot be converted to 'PyDict'", c.typeName(v))
		}
		keys, vals, err := r.DictItems(v)
		if err != nil {
			return nil, err
		}
		out := make([]hostmod.Value, len(keys))
		for i := range keys {
			k, err := c.toGo(keys[i], d.Key)
			if err != nil {
				return nil, err
			}
			x, err := c.toGo(vals[i], d.Value)
			if err != nil {
				return nil, err
			}
			out[i] = []hostmod.Value{k, x}
		}
		return out, nil
	case component.OwnDesc:
		rep, err := c.handle(v, d.ResourceType)
		if err == nil {
			c.moves = append(c.moves, move{obj: v, tag: d.ResourceType})
		}
		return rep, err
	case component.BorrowDesc:
		return c.handle(v, d.ResourceType)
	}
	return nil, typeErr("%s has no Python binding", c.desc(t).Kind())
}

func (c *conv) memberValue(v pyrt.Value, what string) (uint64, error) {
	r := c.hw.rt.r
	mv, err := r.GetAttr(v, "value")
	if err != nil {
		return 0, err
	}
	if !r.IsInt(mv) {
		return 0, typeErr("expected %s, got '%s'", what, c.typeName(v))
	}
	b := r.BigIntOf(mv)
	if b.Sign() < 0 || !b.IsUint64() {
		return 0, pyrt.RaiseNew("ValueError", fmt.Sprintf("%s is not a valid %s", b, what))
	}
	return b.Uint64(), nil
}

// handle is the representation resource object v holds.
func (c *conv) handle(v pyrt.Value, tag uint32) (uint32, error) {
	r := c.hw.rt.r
	hr := c.hw.res[tag]
	cls, err := c.hw.class(c.resourceModule(hr), hr.class)
	if err != nil {
		return 0, err
	}
	if r.TypeOf(v) != cls {
		return 0, typeErr("expected %s, got '%s'", hr.class, c.typeName(v))
	}
	h, err := r.GetAttr(v, "handle")
	if err != nil || !r.IsInt(h) {
		return 0, pyrt.RaiseNew("ValueError", hr.class+" resource was dropped or moved")
	}
	return uint32(r.BigIntOf(h).Uint64()), nil
}

func (c *conv) resourceModule(hr *hostRes) string {
	if hr.owner != nil {
		return hr.owner.module
	}
	return c.fn.iface.module
}

func (c *conv) primToGo(v pyrt.Value, prim string) (hostmod.Value, error) {
	r := c.hw.rt.r
	switch prim {
	case "bool":
		return r.Truth(v)
	case "f32", "f64":
		var f float64
		switch {
		case r.IsFloat(v):
			f = r.FloatOf(v)
		case r.IsInt(v):
			f, _ = new(big.Float).SetInt(r.BigIntOf(v)).Float64()
			if math.IsInf(f, 0) {
				return nil, pyrt.RaiseNew("OverflowError", "int too large to convert to float")
			}
		default:
			return nil, typeErr("must be real number, not %s", c.typeName(v))
		}
		if prim == "f32" {
			return float32(f), nil
		}
		return f, nil
	case "char", "string":
		if !r.IsStr(v) {
			return nil, typeErr("'%s' object cannot be converted to 'PyString'", c.typeName(v))
		}
		s := r.StrOf(v)
		if !utf8.ValidString(s) {
			// A lone surrogate: encoding it raises CPython's UnicodeEncodeError.
			enc, err := r.GetAttr(v, "encode")
			if err != nil {
				return nil, err
			}
			u, err := r.NewStr("utf-8")
			if err != nil {
				return nil, err
			}
			if _, err := r.Call(enc, []pyrt.Value{u}, nil, nil); err != nil {
				return nil, err
			}
			return nil, pyrt.RaiseNew("UnicodeEncodeError", "surrogates not allowed")
		}
		if prim == "string" {
			return s, nil
		}
		if n := utf8.RuneCountInString(s); n != 1 {
			return nil, pyrt.RaiseNew("ValueError", fmt.Sprintf("expected a character, got a string of length %d", n))
		}
		ch, _ := utf8.DecodeRuneInString(s)
		return ch, nil
	}
	rg, ok := intRange[prim]
	if !ok {
		return nil, typeErr("%s has no Python binding", prim)
	}
	if !r.IsInt(v) {
		return nil, typeErr("'%s' object cannot be interpreted as an integer", c.typeName(v))
	}
	b := r.BigIntOf(v)
	if b.Cmp(rg[0]) < 0 || b.Cmp(rg[1]) > 0 {
		return nil, pyrt.RaiseNew("OverflowError", "out of range integral type conversion attempted")
	}
	switch prim {
	case "s8", "s16", "s32":
		return int32(b.Int64()), nil
	case "u8", "u16", "u32":
		return uint32(b.Uint64()), nil
	case "s64":
		return b.Int64(), nil
	}
	return b.Uint64(), nil
}

// scalarSlice is the Go slice type a list of a fixed-width primitive lowers to.
var scalarSlice = map[string]reflect.Type{
	"bool": reflect.TypeFor[[]bool](), "s8": reflect.TypeFor[[]int8](), "u8": reflect.TypeFor[[]byte](),
	"s16": reflect.TypeFor[[]int16](), "u16": reflect.TypeFor[[]uint16](),
	"s32": reflect.TypeFor[[]int32](), "u32": reflect.TypeFor[[]uint32](),
	"s64": reflect.TypeFor[[]int64](), "u64": reflect.TypeFor[[]uint64](),
	"f32": reflect.TypeFor[[]float32](), "f64": reflect.TypeFor[[]float64](), "char": reflect.TypeFor[[]rune](),
}

func (c *conv) listToGo(v pyrt.Value, elem component.TypeRef, length int) (hostmod.Value, error) {
	r := c.hw.rt.r
	if isByteElem(elem) {
		if !r.IsBytes(v) || c.typeName(v) == "bytearray" {
			return nil, typeErr("'%s' object cannot be converted to 'PyBytes'", c.typeName(v))
		}
		b := r.BytesOf(v)
		if length >= 0 && len(b) != length {
			return nil, pyrt.RaiseNew("ValueError", fmt.Sprintf("expected %d bytes, got %d", length, len(b)))
		}
		if elem.Primitive == "s8" {
			out := make([]int8, len(b))
			for i, x := range b {
				out[i] = int8(x)
			}
			return out, nil
		}
		return b, nil
	}
	if !r.IsList(v) {
		return nil, typeErr("'%s' object cannot be converted to 'PyList'", c.typeName(v))
	}
	items, err := r.Items(v)
	if err != nil {
		return nil, err
	}
	if length >= 0 && len(items) != length {
		return nil, pyrt.RaiseNew("ValueError", fmt.Sprintf("expected a list of %d elements, got %d", length, len(items)))
	}
	if st, ok := scalarSlice[elem.Primitive]; ok {
		out := reflect.MakeSlice(st, len(items), len(items))
		for i, it := range items {
			x, err := c.primToGo(it, elem.Primitive)
			if err != nil {
				return nil, err
			}
			out.Index(i).Set(reflect.ValueOf(x).Convert(st.Elem()))
		}
		return out.Interface(), nil
	}
	out := make([]hostmod.Value, len(items))
	for i, it := range items {
		if out[i], err = c.toGo(it, elem); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// toPy lifts x, of WIT type t; a value not of that type is a shapeError.
func (c *conv) toPy(x hostmod.Value, t component.TypeRef) (pyrt.Value, error) {
	r := c.hw.rt.r
	switch d := c.desc(t).(type) {
	case component.PrimitiveDesc:
		return c.primToPy(x, d.Prim)
	case component.RecordDesc:
		fields, ok := x.([]hostmod.Value)
		if !ok || len(fields) != len(d.Fields) {
			return pyrt.Value{}, shapef("%T is not a record of %d fields", x, len(d.Fields))
		}
		args := make([]pyrt.Value, len(fields))
		for i, f := range d.Fields {
			v, err := c.toPy(fields[i], f.Type)
			if err != nil {
				return pyrt.Value{}, err
			}
			args[i] = r.Hold(v)
		}
		return c.construct(c.fn.iface.module, c.name(t), args...)
	case component.VariantDesc:
		vv, ok := x.(hostmod.VariantValue)
		if !ok || int(vv.Disc) >= len(d.Cases) {
			return pyrt.Value{}, shapef("%#v is not a case of %s", x, c.name(t))
		}
		cs := d.Cases[vv.Disc]
		var args []pyrt.Value
		if cs.Type != nil {
			v, err := c.toPy(vv.Payload, *cs.Type)
			if err != nil {
				return pyrt.Value{}, err
			}
			args = append(args, r.Hold(v))
		}
		return c.construct(c.fn.iface.module, c.name(t)+"_"+camelName(cs.Name), args...)
	case component.EnumDesc:
		n, ok := x.(uint32)
		if !ok || int(n) >= len(d.Cases) {
			return pyrt.Value{}, shapef("%#v is not a case of %s", x, c.name(t))
		}
		return c.construct(c.fn.iface.module, c.name(t), pyrt.Int(int64(n)))
	case component.FlagsDesc:
		n, ok := x.(uint32)
		if !ok || uint64(n)>>len(d.Names) != 0 {
			return pyrt.Value{}, shapef("%#v is not a set of %s", x, c.name(t))
		}
		return c.construct(c.fn.iface.module, c.name(t), pyrt.Int(int64(n)))
	case component.OptionDesc:
		if x == nil {
			return pyrt.None, nil
		}
		v, err := c.toPy(x, d.Element)
		if err != nil || !isOption(c.fn, d.Element) {
			return v, err
		}
		return c.construct("componentize_py_types", "Some", r.Hold(v))
	case component.ResultDesc:
		rv, ok := x.(hostmod.ResultValue)
		if !ok {
			return pyrt.Value{}, shapef("%T is not a result", x)
		}
		arm, cls := d.Ok, "Ok"
		if rv.IsErr {
			arm, cls = d.Err, "Err"
		}
		v := pyrt.None
		if arm != nil {
			var err error
			if v, err = c.toPy(rv.Payload, *arm); err != nil {
				return pyrt.Value{}, err
			}
			r.Hold(v)
		} else if rv.Payload != nil {
			return pyrt.Value{}, shapef("%s has no payload, got %T", strings.ToLower(cls), rv.Payload)
		}
		return c.construct("componentize_py_types", cls, v)
	case component.TupleDesc:
		elems, ok := x.([]hostmod.Value)
		if !ok || len(elems) != len(d.Elements) {
			return pyrt.Value{}, shapef("%T is not a tuple of %d elements", x, len(d.Elements))
		}
		items := make([]pyrt.Value, len(elems))
		for i, e := range d.Elements {
			v, err := c.toPy(elems[i], e)
			if err != nil {
				return pyrt.Value{}, err
			}
			items[i] = r.Hold(v)
		}
		return r.NewTuple(items)
	case component.ListDesc:
		return c.listToPy(x, d.Element, -1)
	case component.FixedListDesc:
		return c.listToPy(x, d.Element, int(d.Length))
	case component.MapDesc:
		pairs, ok := x.([]hostmod.Value)
		if !ok {
			return pyrt.Value{}, shapef("%T is not a map", x)
		}
		m, err := r.NewDict()
		if err != nil {
			return pyrt.Value{}, err
		}
		for _, p := range pairs {
			kv, ok := p.([]hostmod.Value)
			if !ok || len(kv) != 2 {
				return pyrt.Value{}, shapef("%T is not a map entry", p)
			}
			k, err := c.toPy(kv[0], d.Key)
			if err != nil {
				return pyrt.Value{}, err
			}
			r.Hold(k)
			v, err := c.toPy(kv[1], d.Value)
			if err != nil {
				return pyrt.Value{}, err
			}
			if err := r.DictSet(m, k, v); err != nil {
				return pyrt.Value{}, err
			}
		}
		return m, nil
	case component.OwnDesc:
		rep, ok := x.(uint32)
		if !ok {
			return pyrt.Value{}, shapef("%T is not a resource representation", x)
		}
		hr := c.hw.res[d.ResourceType]
		cls, err := c.hw.class(c.resourceModule(hr), hr.class)
		if err != nil {
			return pyrt.Value{}, err
		}
		wrap, err := r.GetAttr(c.hw.host, "_wrap")
		if err != nil {
			return pyrt.Value{}, err
		}
		return r.Call(wrap, []pyrt.Value{cls, pyrt.Int(int64(d.ResourceType)), pyrt.Int(int64(rep))}, nil, nil)
	}
	return pyrt.Value{}, shapef("%s has no Python binding", c.desc(t).Kind())
}

func (c *conv) construct(module, class string, args ...pyrt.Value) (pyrt.Value, error) {
	cls, err := c.hw.class(module, class)
	if err != nil {
		return pyrt.Value{}, err
	}
	return c.hw.rt.r.Call(cls, args, nil, nil)
}

func (c *conv) primToPy(x hostmod.Value, prim string) (pyrt.Value, error) {
	r := c.hw.rt.r
	switch prim {
	case "bool":
		if b, ok := x.(bool); ok {
			return pyrt.Bool(b), nil
		}
	case "f32", "f64":
		switch f := x.(type) {
		case float32:
			return pyrt.Float(float64(f)), nil
		case float64:
			if prim == "f32" {
				f = float64(float32(f))
			}
			return pyrt.Float(f), nil
		}
	case "string":
		if s, ok := x.(string); ok {
			return r.NewStr(strings.ToValidUTF8(s, "�"))
		}
	case "char":
		if ch, ok := x.(rune); ok && utf8.ValidRune(ch) {
			return r.NewStr(string(ch))
		}
	default:
		rg, ok := intRange[prim]
		if !ok {
			break
		}
		rv := reflect.ValueOf(x)
		var b *big.Int
		switch {
		case rv.CanInt():
			b = big.NewInt(rv.Int())
		case rv.CanUint():
			b = new(big.Int).SetUint64(rv.Uint())
		}
		if b == nil || b.Cmp(rg[0]) < 0 || b.Cmp(rg[1]) > 0 {
			break
		}
		if b.IsInt64() {
			return pyrt.Int(b.Int64()), nil
		}
		return r.NewBigInt(b)
	}
	return pyrt.Value{}, shapef("%#v is not a %s", x, prim)
}

func (c *conv) listToPy(x hostmod.Value, elem component.TypeRef, length int) (pyrt.Value, error) {
	r := c.hw.rt.r
	rv := reflect.ValueOf(x)
	if x == nil || rv.Kind() != reflect.Slice {
		return pyrt.Value{}, shapef("%T is not a list", x)
	}
	if length >= 0 && rv.Len() != length {
		return pyrt.Value{}, shapef("a list of %d elements, not %d", rv.Len(), length)
	}
	if isByteElem(elem) {
		switch b := x.(type) {
		case []byte:
			return r.NewBytes(b)
		case []int8:
			out := make([]byte, len(b))
			for i, v := range b {
				out[i] = byte(v)
			}
			return r.NewBytes(out)
		}
	}
	items := make([]pyrt.Value, rv.Len())
	for i := range items {
		v, err := c.toPy(rv.Index(i).Interface(), elem)
		if err != nil {
			return pyrt.Value{}, err
		}
		items[i] = r.Hold(v)
	}
	if isByteElem(elem) {
		out := make([]byte, len(items))
		for i, it := range items {
			out[i] = byte(r.BigIntOf(it).Int64())
		}
		return r.NewBytes(out)
	}
	return r.NewList(items)
}
