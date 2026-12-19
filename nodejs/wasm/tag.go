package wasm

import (
	"errors"
	"math"
	"strconv"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/wazy"
	wa "github.com/samyfodil/wazy/api"
	"github.com/samyfodil/wazy/binary"
)

const tExnref binary.ValueType = 0x69

// tagObj is a WebAssembly.Tag's Go data: wazy's tag and where it is registered.
type tagObj struct {
	tag wa.Tag
	src source
}

func (*tagObj) IsWasmModule() bool { return false }

// excObj is a WebAssembly.Exception's Go data: the wasm exception it is.
type excObj struct {
	exc wa.Exception
}

func (*excObj) IsWasmModule() bool { return false }

var tagTypes = map[string]binary.ValueType{
	"i32": tI32, "i64": tI64, "f32": tF32, "f64": tF64, "v128": tV128, "externref": tExternref, "anyfunc": tFuncref,
	"exnref": tExnref,
}

func (s *realm) tagOf(v js.Value) (*tagObj, bool) {
	d, _ := s.r.HostData(v)
	t, ok := d.(*tagObj)
	return t, ok
}

func (s *realm) exceptionOf(v js.Value) (*excObj, bool) {
	d, _ := s.r.HostData(v)
	e, ok := d.(*excObj)
	return e, ok
}

// hostTag makes a tag of params in a host module of its own.
func (s *realm) hostTag(params []binary.ValueType) (*tagObj, error) {
	types := make([]wa.ValueType, len(params))
	for i, p := range params {
		types[i] = wa.ValueType(p)
	}
	name := s.name("tag")
	mod, err := s.rt.NewHostModuleBuilder(name).ExportTag("t", types...).Instantiate(s.ctx)
	if err != nil {
		return nil, err
	}
	t := &tagObj{tag: mod.ExportedTag("t"), src: source{name, "t"}}
	if s.tags == nil {
		s.tags = map[wa.Tag]*tagObj{}
	}
	s.tags[t.tag] = t
	return t, nil
}

// defineJSTag makes WebAssembly.JSTag: the tag of JS exceptions in wasm, carrying the thrown value as
// an externref, one tag for every context.
func (s *realm) defineJSTag() error {
	if s.jsTag == nil {
		t, err := s.hostTag([]binary.ValueType{tExternref})
		if err != nil {
			return err
		}
		s.jsTag = t
	}
	o, err := s.r.NewHostObject(s.tag.proto, s.jsTag)
	if err != nil {
		return err
	}
	s.jsTagObj = o
	return s.ns.DefineDataProperty("JSTag", o, false, false, true)
}

func (s *realm) newTag(call js.FunctionCall) (js.Value, error) {
	const api = "WebAssembly.Tag()"
	typ := call.Argument(0)
	if !typ.IsObject() {
		return js.Value{}, s.typeError(api, "Argument 0 must be a tag type")
	}
	list, err := typ.Get("parameters")
	if err != nil {
		return js.Value{}, err
	}
	if !list.IsObject() {
		return js.Value{}, s.typeError(api, "Argument 0 must be a tag type with 'parameters'")
	}
	n, err := list.Get("length")
	if err != nil {
		return js.Value{}, err
	}
	f, err := n.ToNumber()
	if err != nil {
		return js.Value{}, err
	}
	if math.IsNaN(f) || f < 0 || f != math.Trunc(f) || f > math.MaxUint32 {
		return js.Value{}, s.typeError(api, "Argument 0 contains parameters without 'length'")
	}
	if f > maxParams {
		return js.Value{}, s.typeError(api, "Argument 0 contains too many parameters")
	}
	params := make([]binary.ValueType, int(f))
	for i := range params {
		v, err := list.Get(strconv.Itoa(i))
		if err != nil {
			return js.Value{}, err
		}
		name, err := v.ToString()
		if err != nil {
			return js.Value{}, err
		}
		t, ok := tagTypes[name]
		if !ok {
			return js.Value{}, s.typeError(api, "Argument 0 parameter type at index #"+strconv.Itoa(i)+" must be a value type")
		}
		params[i] = t
	}
	t, err := s.hostTag(params)
	if err != nil {
		return js.Value{}, s.typeError(api, wazyMessage(err))
	}
	if err := s.r.SetHostData(call.This, t); err != nil {
		return js.Value{}, err
	}
	return js.Value{}, s.keep("x:"+t.src.key(), call.This)
}

// maxParams is V8's kV8MaxWasmFunctionParams.
const maxParams = 1000

// tagObject is the Tag object of a tag wasm exports: one for one tag, a context's JSTag for the JS tag.
func (s *realm) tagObject(t wa.Tag, src source) (js.Value, error) {
	if s.jsTag != nil && t == s.jsTag.tag {
		return s.jsTagObj, nil
	}
	if first, ok := s.tags[t]; ok {
		if o, ok := s.stored("x:" + first.src.key()); ok {
			return o, nil
		}
	}
	to := &tagObj{tag: t, src: src}
	o, err := s.r.NewHostObject(s.tag.proto, to)
	if err != nil {
		return js.Value{}, err
	}
	if s.tags == nil {
		s.tags = map[wa.Tag]*tagObj{}
	}
	s.tags[t] = to
	return o, s.keep("x:"+src.key(), o)
}

// tagMatches reports whether a tag's parameters are an import's.
func tagMatches(t wa.Tag, ft *binary.FunctionType) bool {
	ps := t.ParamTypes()
	if len(ps) != len(ft.Params) || len(ft.Results) != 0 {
		return false
	}
	for i, p := range ps {
		if binary.ValueType(p) != ft.Params[i] {
			return false
		}
	}
	return true
}

func (s *realm) newException(call js.FunctionCall) (js.Value, error) {
	const api = "WebAssembly.Exception()"
	t, ok := s.tagOf(call.Argument(0))
	if !ok {
		return js.Value{}, s.typeError(api, "Argument 0 must be a WebAssembly tag")
	}
	if t.tag == s.jsTag.tag {
		return js.Value{}, s.typeError(api, "Argument 0 cannot be WebAssembly.JSTag")
	}
	payload := call.Argument(1)
	if !payload.IsObject() {
		return js.Value{}, s.typeError(api, "Exception values must be an iterable object")
	}
	vals, err := s.r.Iterate(payload)
	if err != nil {
		return js.Value{}, err
	}
	types := t.tag.ParamTypes()
	if len(vals) != len(types) {
		return js.Value{}, s.typeError(api, "Number of exception values does not match signature length")
	}
	var params []uint64
	for i, typ := range types {
		x, err := s.toWasm(vals[i], binary.ValueType(typ))
		if err != nil {
			return js.Value{}, err
		}
		params = append(params, x)
	}
	exc, err := wazy.NewException(t.tag, params...)
	if err != nil {
		return js.Value{}, s.typeError(api, err.Error())
	}
	if opts := call.Argument(2); opts.IsObject() {
		trace, err := opts.Get("traceStack")
		if err != nil {
			return js.Value{}, err
		}
		if trace.ToBoolean() {
			if _, err := s.captureStack.Call(js.Value{}, call.This); err != nil {
				return js.Value{}, err
			}
		}
	}
	if err := s.r.SetHostData(call.This, &excObj{exc}); err != nil {
		return js.Value{}, err
	}
	return js.Value{}, s.rememberException(exc, call.This)
}

func (s *realm) defineExceptionProto() error {
	proto := s.exception.proto
	recv := func(api string, this js.Value) (*excObj, error) {
		e, ok := s.exceptionOf(this)
		if !ok {
			return nil, s.typeError(api, "Receiver is not a WebAssembly.Exception")
		}
		return e, nil
	}
	if err := s.method(proto, "getArg", 2, func(call js.FunctionCall) (js.Value, error) {
		const api = "WebAssembly.Exception.getArg()"
		e, err := recv(api, call.This)
		if err != nil {
			return js.Value{}, err
		}
		t, ok := s.tagOf(call.Argument(0))
		if !ok {
			return js.Value{}, s.typeError(api, "Argument 0 must be a WebAssembly.Tag")
		}
		if t.tag != e.exc.Tag() {
			return js.Value{}, s.typeError(api, "First argument does not match the exception tag")
		}
		f, err := call.Argument(1).ToNumber()
		if err != nil {
			return js.Value{}, err
		}
		switch {
		case math.IsNaN(f) || math.IsInf(f, 0):
			return js.Value{}, s.typeError(api, "Index must be convertible to a valid number")
		case f < 0:
			return js.Value{}, s.typeError(api, "Index must be non-negative")
		case f > math.MaxUint32:
			return js.Value{}, s.typeError(api, "Index must be in the unsigned long range")
		}
		types := t.tag.ParamTypes()
		i := int(f)
		if i >= len(types) {
			return js.Value{}, s.rangeError(api, "Index out of range")
		}
		slot := 0
		for _, typ := range types[:i] {
			slot++
			if binary.ValueType(typ) == tV128 {
				slot++
			}
		}
		return s.toJS(e.exc.Params()[slot], binary.ValueType(types[i]))
	}); err != nil {
		return err
	}
	return s.method(proto, "is", 1, func(call js.FunctionCall) (js.Value, error) {
		const api = "WebAssembly.Exception.is()"
		e, err := recv(api, call.This)
		if err != nil {
			return js.Value{}, err
		}
		t, ok := s.tagOf(call.Argument(0))
		if !ok {
			return js.Value{}, s.typeError(api, "Argument 0 must be a WebAssembly.Tag")
		}
		return s.val(t.tag == e.exc.Tag()), nil
	})
}

// rememberException keeps, weakly, the Exception object of a wasm exception, so that the exception
// escaping wasm again is the same object. Entries whose object died go when the table has doubled.
func (s *realm) rememberException(exc wa.Exception, o js.Value) error {
	g, err := s.r.NewGlobal(o)
	if err != nil {
		return err
	}
	g.SetWeak()
	if s.exceptions == nil {
		s.exceptions = map[wa.Exception]js.Global{}
	}
	if len(s.exceptions) >= 2*s.exceptionsLive && len(s.exceptions) >= 64 {
		for k, old := range s.exceptions {
			if _, ok := old.Value(); !ok {
				delete(s.exceptions, k)
			}
		}
		s.exceptionsLive = len(s.exceptions)
	}
	s.exceptions[exc] = g
	return nil
}

// thrown is a JS exception as wasm sees it, for a host function to panic with: a
// WebAssembly.Exception's own exception, or else one of the JS tag carrying the thrown value. What is
// no JS exception (termination, a full heap) unwinds wasm uncaught.
func (s *realm) thrown(err error) any {
	var ex *js.Exception
	if !errors.As(err, &ex) {
		return &jsThrow{err}
	}
	v := ex.Value()
	if e, ok := s.exceptionOf(v); ok {
		return e.exc
	}
	h, herr := s.externOf(v)
	if herr != nil {
		return &jsThrow{herr}
	}
	exc, nerr := wazy.NewException(s.jsTag.tag, h)
	if nerr != nil {
		return &jsThrow{nerr}
	}
	return exc
}

// escaped is what a wasm call's error throws in JS: a JS exception carried through, the value a JS
// tag exception carries, the WebAssembly.Exception of another one, or a trap's RuntimeError.
func (s *realm) escaped(err error) error {
	if t, ok := asThrow(err); ok {
		return t.err
	}
	var exc wa.Exception
	if !errors.As(err, &exc) {
		return s.trapError(err)
	}
	if exc.Tag() == s.jsTag.tag {
		v, err := s.externValue(exc.Params()[0])
		if err != nil {
			return err
		}
		return s.r.Throw(v)
	}
	if g, ok := s.exceptions[exc]; ok {
		if o, ok := g.Value(); ok {
			return s.r.Throw(o)
		}
	}
	o, oerr := s.r.NewHostObject(s.exception.proto, &excObj{exc})
	if oerr != nil {
		return oerr
	}
	if err := s.rememberException(exc, o); err != nil {
		return err
	}
	return s.r.Throw(o)
}
