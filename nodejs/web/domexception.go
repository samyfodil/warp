package web

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

func init() { builtin.RegisterInternal("internal/per_context/domexception", loadDOMException) }

// domExceptionCodes are the legacy codes of the error names that have one, in node's order: each is
// a constant of DOMException and of its prototype. A disused name keeps its constant, but its
// code is 0.
var domExceptionCodes = [...]struct {
	name, codeName string
	value          int
	disused        bool
}{
	{"IndexSizeError", "INDEX_SIZE_ERR", 1, false},
	{"DOMStringSizeError", "DOMSTRING_SIZE_ERR", 2, true},
	{"HierarchyRequestError", "HIERARCHY_REQUEST_ERR", 3, false},
	{"WrongDocumentError", "WRONG_DOCUMENT_ERR", 4, false},
	{"InvalidCharacterError", "INVALID_CHARACTER_ERR", 5, false},
	{"NoDataAllowedError", "NO_DATA_ALLOWED_ERR", 6, true},
	{"NoModificationAllowedError", "NO_MODIFICATION_ALLOWED_ERR", 7, false},
	{"NotFoundError", "NOT_FOUND_ERR", 8, false},
	{"NotSupportedError", "NOT_SUPPORTED_ERR", 9, false},
	{"InUseAttributeError", "INUSE_ATTRIBUTE_ERR", 10, false},
	{"InvalidStateError", "INVALID_STATE_ERR", 11, false},
	{"SyntaxError", "SYNTAX_ERR", 12, false},
	{"InvalidModificationError", "INVALID_MODIFICATION_ERR", 13, false},
	{"NamespaceError", "NAMESPACE_ERR", 14, false},
	{"InvalidAccessError", "INVALID_ACCESS_ERR", 15, false},
	{"ValidationError", "VALIDATION_ERR", 16, true},
	{"TypeMismatchError", "TYPE_MISMATCH_ERR", 17, false},
	{"SecurityError", "SECURITY_ERR", 18, false},
	{"NetworkError", "NETWORK_ERR", 19, false},
	{"AbortError", "ABORT_ERR", 20, false},
	{"URLMismatchError", "URL_MISMATCH_ERR", 21, false},
	{"QuotaExceededError", "QUOTA_EXCEEDED_ERR", 22, false},
	{"TimeoutError", "TIMEOUT_ERR", 23, false},
	{"InvalidNodeTypeError", "INVALID_NODE_TYPE_ERR", 24, false},
	{"DataCloneError", "DATA_CLONE_ERR", 25, false},
}

// domExceptionCode is a name's code; a name missing has code 0.
var domExceptionCode = func() map[string]int {
	m := map[string]int{}
	for _, c := range domExceptionCodes {
		if !c.disused {
			m[c.name] = c.value
		}
	}
	return m
}()

// A DOMException's message and name, node's internalsMap entry, are its private fields; having them
// is its brand.
var domMessage, domName = js.NewPrivate("DOMException message"), js.NewPrivate("DOMException name")

// domExceptionLib is node's internal/per_context/domexception: the DOMException class.
type domExceptionLib struct {
	r                            *js.Runtime
	l                            *goutil.Lib
	f                            *goutil.Frames
	captureStackTrace, typeError js.Value
}

func loadDOMException(r *js.Runtime, module js.Value) error {
	d := &domExceptionLib{r: r, l: goutil.NewLib(r), f: goutil.NewFrames(r, "node:internal/per_context/domexception")}
	var errorProto, toStringTag js.Value
	if err := builtin.Take(r, d.l,
		builtin.Prim(&d.captureStackTrace, "ErrorCaptureStackTrace"), builtin.Prim(&errorProto, "ErrorPrototype"),
		builtin.Prim(&d.typeError, "TypeError"), builtin.Prim(&toStringTag, "SymbolToStringTag"),
	); err != nil {
		return err
	}
	class, err := goutil.Class(r, "DOMException", 0, r.NewScopedFunction, d.construct)
	if err != nil {
		return err
	}
	proto, err := d.l.Get(class, "prototype")
	if err != nil {
		return err
	}
	if err := proto.SetPrototype(errorProto); err != nil {
		return err
	}
	// The class's getters, which node makes enumerable.
	for _, g := range [...]struct {
		name string
		fn   js.Func
	}{{"name", d.name}, {"message", d.message}, {"code", d.code}} {
		get, err := r.NewScopedMethod("get "+g.name, 0, g.fn)
		if err != nil {
			return err
		}
		if err := proto.DefineAccessorProperty(g.name, get, js.Value{}, true, true); err != nil {
			return err
		}
	}
	if err := proto.DefineDataProperty(toStringTag, d.l.Key("DOMException"), false, false, true); err != nil {
		return err
	}
	for _, c := range domExceptionCodes {
		v := r.Number(float64(c.value))
		if err := class.DefineDataProperty(c.codeName, v, false, true, false); err != nil {
			return err
		}
		if err := proto.DefineDataProperty(c.codeName, v, false, true, false); err != nil {
			return err
		}
	}
	exports, err := d.l.Scope("DOMException", class)
	if err != nil {
		return err
	}
	return module.Set("exports", exports)
}

// construct is DOMException's constructor(message, options): message defaults to the empty string
// and options to 'Error'; options an object gives the name and the cause, anything else is the name.
func (d *domExceptionLib) construct(c js.FunctionCall) (js.Value, error) {
	this, message, options := c.This, c.Argument(0), c.Argument(1)
	x := &goutil.Run{L: d.l, F: d.f, Name: "DOMException", Ctor: true}
	err := d.f.Construct("DOMException", 53, 5, this, func() error {
		x.Prim(53, 5, d.captureStackTrace, this)
		if message.IsUndefined() {
			message = x.Str("")
		}
		var name js.Value
		object := options.ToBoolean() && options.TypeOf() == "object"
		if object {
			nameOption := x.Get(56, 15, options, "name")
			message = x.ToStr(58, 21, message)
			name = x.ToStr(59, 18, nameOption)
		} else {
			if options.IsUndefined() {
				options = x.Str("Error")
			}
			message = x.ToStr(73, 21, message)
			name = x.ToStr(74, 18, options)
		}
		if x.Err != nil {
			return x.Err
		}
		if err := this.SetPrivate(domMessage, message); err != nil {
			return err
		}
		if err := this.SetPrivate(domName, name); err != nil {
			return err
		}
		if !object {
			return nil
		}
		has := x.Do(62, 19, func() (js.Value, error) {
			has, err := options.Has("cause")
			return d.r.Bool(has), err
		})
		if x.Err != nil || !has.ToBoolean() {
			return x.Err
		}
		cause := x.Get(65, 26, options, "cause")
		if x.Err != nil {
			return x.Err
		}
		return this.DefineDataProperty("cause", cause, true, false, true)
	})
	return this, err
}

func (d *domExceptionLib) name(c js.FunctionCall) (js.Value, error) {
	if v, ok := d.field(c.This, domName); ok {
		return v, nil
	}
	return d.invalidThis(c, "get name", 82)
}

func (d *domExceptionLib) message(c js.FunctionCall) (js.Value, error) {
	if v, ok := d.field(c.This, domMessage); ok {
		return v, nil
	}
	return d.invalidThis(c, "get message", 90)
}

func (d *domExceptionLib) code(c js.FunctionCall) (js.Value, error) {
	name, ok := d.field(c.This, domName)
	if !ok {
		return d.invalidThis(c, "get code", 98)
	}
	return d.r.Number(float64(domExceptionCode[name.String()])), nil
}

// field is a DOMException's private field p, false when this is no DOMException.
func (d *domExceptionLib) field(this js.Value, p js.Private) (js.Value, bool) {
	if !this.IsObject() {
		return js.Value{}, false
	}
	v, err := this.GetPrivate(p)
	if err != nil || v.IsUndefined() {
		return js.Value{}, false
	}
	return v, true
}

// invalidThis is the getter's throwInvalidThisError(TypeError, 'DOMException') at line:7: a
// TypeError with an ERR_INVALID_THIS code whose toString names the code.
func (d *domExceptionLib) invalidThis(c js.FunctionCall, getter string, line int) (js.Value, error) {
	return d.l.In(d.f, getter, line, 7, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		_, err := d.l.In(d.f, "throwInvalidThisError", 17, 15, js.Value{}, js.Value{}, func(y *goutil.Run) js.Value {
			e := y.Construct(17, 15, d.typeError)
			if y.Err != nil {
				return js.Value{}
			}
			// The descriptor's method, made by each call as the object literal makes it.
			toString, err := d.r.NewScopedMethod("value", 0, d.invalidThisToString)
			if err != nil {
				y.Fail(err)
				return js.Value{}
			}
			if err := e.DefineDataProperty("message", y.Str(`Value of "this" must be of DOMException`), true, false, true); err != nil {
				y.Fail(err)
				return js.Value{}
			}
			if err := e.DefineDataProperty("toString", toString, true, false, true); err != nil {
				y.Fail(err)
				return js.Value{}
			}
			y.Set(37, 7, e, "code", y.Str("ERR_INVALID_THIS"))
			return y.Do(38, 3, func() (js.Value, error) { return js.Value{}, d.r.Throw(e) })
		})
		x.Fail(err)
		return js.Value{}
	})
}

// invalidThisToString is the toString of throwInvalidThisError's errors:
// `${this.name} [${key}]: ${this.message}`.
func (d *domExceptionLib) invalidThisToString(c js.FunctionCall) (js.Value, error) {
	return d.l.In(d.f, "value", 30, 24, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		name := x.ToStr(30, 19, x.Get(30, 24, c.This, "name"))
		message := x.ToStr(30, 42, x.Get(30, 47, c.This, "message"))
		return x.Add(30, 16, x.Add(30, 16, name, x.Str(" [ERR_INVALID_THIS]: ")), message)
	})
}
