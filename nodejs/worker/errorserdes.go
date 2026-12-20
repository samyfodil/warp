package worker

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

func init() { builtin.RegisterInternal("internal/error_serdes", loadErrorSerdes) }

// The first byte of a serialized error says how the rest encodes it.
const (
	kSerializedError = iota
	kSerializedObject
	kInspectedError
	kInspectedSymbol
	kCustomInspectedObject
)

// kSymbolStringLength is the length of 'Symbol(', which an inspected symbol starts with.
const kSymbolStringLength = 7

// errorNames are the keys of node's errors object: the constructors an error is serialized as.
var errorNames = [...]string{"Error", "TypeError", "RangeError", "URIError", "SyntaxError", "ReferenceError", "EvalError"}

// errorSerdes is node's internal/error_serdes: an error, or any value, as the bytes a worker posts
// to its parent, and back.
type errorSerdes struct {
	r *js.Runtime
	l *goutil.Lib
	f *goutil.Frames
	// errors is node's errors object, each name's constructor.
	errors                js.Value
	buffer, customInspect js.Value
	// serialize, deserialize and utilInspect are what the module reads on its first use of each.
	serialize, deserialize, utilInspect js.Value
	serializeFn, deserializeFn          js.Value

	forEach, objectAssign, objectCreate, defineProperty, getOwnPropertyDescriptor, getOwnPropertyNames,
	getPrototypeOf, objectToString, substring, symbolFor, toStringTag, taBuffer, taByteOffset, taByteLength js.Value

	eachT, customT *js.FunctionTemplate
}

func loadErrorSerdes(r *js.Runtime, module js.Value) error {
	s := &errorSerdes{r: r, l: goutil.NewLib(r), f: goutil.NewFrames(r, "node:internal/error_serdes")}
	var ctors [len(errorNames)]js.Value
	imports := []builtin.Import{
		builtin.Prim(&s.forEach, "ArrayPrototypeForEach"),
		builtin.Prim(&s.objectAssign, "ObjectAssign"), builtin.Prim(&s.objectCreate, "ObjectCreate"),
		builtin.Prim(&s.defineProperty, "ObjectDefineProperty"),
		builtin.Prim(&s.getOwnPropertyDescriptor, "ObjectGetOwnPropertyDescriptor"),
		builtin.Prim(&s.getOwnPropertyNames, "ObjectGetOwnPropertyNames"),
		builtin.Prim(&s.getPrototypeOf, "ObjectGetPrototypeOf"), builtin.Prim(&s.objectToString, "ObjectPrototypeToString"),
		builtin.Prim(&s.substring, "StringPrototypeSubstring"), builtin.Prim(&s.symbolFor, "SymbolFor"),
		builtin.Prim(&s.toStringTag, "SymbolToStringTag"), builtin.Prim(&s.taBuffer, "TypedArrayPrototypeGetBuffer"),
		builtin.Prim(&s.taByteOffset, "TypedArrayPrototypeGetByteOffset"),
		builtin.Prim(&s.taByteLength, "TypedArrayPrototypeGetByteLength"),
	}
	for i, name := range errorNames {
		imports = append(imports, builtin.Prim(&ctors[i], name))
	}
	imports = append(imports, builtin.Imp("buffer", &s.buffer, "Buffer"), builtin.Imp("util", &s.customInspect, "inspect", "custom"))
	if err := builtin.Take(r, s.l, imports...); err != nil {
		return err
	}
	kv := make([]any, 0, 2*len(errorNames))
	for i, name := range errorNames {
		kv = append(kv, name, ctors[i])
	}
	errors, err := s.l.Scope(kv...)
	if err != nil {
		return err
	}
	s.errors = errors.Keep()
	if err := s.l.Functions(
		goutil.Declare(&s.serializeFn, "serializeError", 1, s.serializeErrorJS),
		goutil.Declare(&s.deserializeFn, "deserializeError", 1, s.deserializeErrorJS),
	); err != nil {
		return err
	}
	exports, err := s.l.Scope("serializeError", s.serializeFn, "deserializeError", s.deserializeFn)
	if err != nil {
		return err
	}
	return module.Set("exports", exports)
}

// caught is a catch {} after the operations of a try: a JS throw is dropped. It reports whether
// the function goes on.
func caught(x *goutil.Run) bool {
	if _, ok := goutil.Thrown(x.Err); ok {
		x.Err = nil
	}
	return x.Err == nil
}

// has is `key in o`.
func (s *errorSerdes) has(x *goutil.Run, line, col int, o js.Value, key any) bool {
	return x.Do(line, col, func() (js.Value, error) {
		ok, err := o.Has(key)
		return s.r.Bool(ok), err
	}).ToBoolean()
}

// nullObject is { __proto__: null }.
func (s *errorSerdes) nullObject(x *goutil.Run, line, col int) js.Value {
	return x.Do(line, col, func() (js.Value, error) { return s.r.NewObjectWithPrototype(x.Null()) })
}

func (s *errorSerdes) serializeErrorJS(c js.FunctionCall) (js.Value, error) {
	return s.serializeError(c.This, c.Argument(0))
}

// serializeError(errValue): its own and inherited properties under the name of the first
// constructor of its chain that is one of errors', when it is an Error and v8.serialize takes
// that; else its custom inspection; else v8.serialize's bytes of it; else its inspection.
func (s *errorSerdes) serializeError(this, errValue js.Value) (js.Value, error) {
	return s.l.In(s.f, "serializeError", 112, 3, this, s.serializeFn, func(x *goutil.Run) js.Value {
		if s.serialize.IsNullish() {
			v8 := x.Do(112, 17, func() (js.Value, error) { return builtin.Require(s.r, "v8") })
			if v := x.Get(112, 31, v8, "serialize"); x.Err == nil {
				s.serialize = v.Keep()
			}
		}
		if errValue.TypeOf() == "symbol" {
			return s.inspected(x, 114, 19, 63, kInspectedSymbol, errValue)
		}
		if v, ok := s.serializedError(x, errValue); ok || !caught(x) {
			return v
		}
		if !errValue.IsNullish() && s.has(x, 135, 46, errValue, s.customInspect) {
			if v := s.inspected(x, 136, 21, 71, kCustomInspectedObject, errValue); x.Err == nil {
				return v
			}
		}
		if !caught(x) {
			return js.Value{}
		}
		serialized := x.Call(142, 24, s.serialize, js.Value{}, "serialize", errValue)
		if v := s.tagged(x, 143, 19, 34, kSerializedObject, serialized); x.Err == nil || !caught(x) {
			return v
		}
		return s.inspected(x, 147, 17, 60, kInspectedError, errValue)
	})
}

// serializedError is the first try of serializeError: errValue as its constructor's name and its
// properties, when it is an Error whose chain has one of errors' constructors.
func (s *errorSerdes) serializedError(x *goutil.Run, errValue js.Value) (js.Value, bool) {
	if errValue.TypeOf() != "object" || !goutil.Is(x.Prim(118, 9, s.objectToString, errValue), "[object Error]") {
		return js.Value{}, false
	}
	var constructors []js.Value
	x.Do(119, 28, func() (js.Value, error) {
		var err error
		constructors, err = s.getConstructors(errValue)
		return js.Value{}, err
	})
	for i := 0; x.Err == nil && i < len(constructors); i++ {
		name := x.Do(121, 22, func() (js.Value, error) { return s.getName(constructors[i]) })
		if !isErrorName(name) {
			continue
		}
		properties := x.Do(125, 25, func() (js.Value, error) { return s.tryGetAllProperties(errValue, errValue) })
		serialized := x.Call(123, 30, s.serialize, js.Value{}, "serialize", x.Object("constructor", name, "properties", properties))
		v := s.tagged(x, 127, 25, 40, kSerializedError, serialized)
		return v, x.Err == nil
	}
	return js.Value{}, false
}

// isErrorName is errorConstructorNames.has(name).
func isErrorName(name js.Value) bool {
	if !name.IsString() {
		return false
	}
	for _, n := range errorNames {
		if name.String() == n {
			return true
		}
	}
	return false
}

// tagged is Buffer.concat([Buffer.from([tag]), serialized]) at line.
func (s *errorSerdes) tagged(x *goutil.Run, line, concatCol, fromCol, tag int, serialized js.Value) js.Value {
	concat := x.Get(line, concatCol, s.buffer, "concat")
	from := x.Get(line, fromCol, s.buffer, "from")
	head := x.CallFn(line, fromCol, from, s.buffer, "Buffer.from", x.Array(x.Number(float64(tag))))
	return x.CallFn(line, concatCol, concat, s.buffer, "Buffer.concat", x.Array(head, serialized))
}

// inspected is Buffer.from(StringFromCharCode(tag) + inspect(v), 'utf8') at line.
func (s *errorSerdes) inspected(x *goutil.Run, line, fromCol, inspectCol, tag int, v js.Value) js.Value {
	from := x.Get(line, fromCol, s.buffer, "from")
	text := x.Do(line, inspectCol, func() (js.Value, error) { return s.inspect(v) })
	text = x.Add(line, inspectCol, x.Str(string(rune(tag))), text)
	return x.CallFn(line, fromCol, from, s.buffer, "Buffer.from", text, x.Str("utf8"))
}

// inspect(...args) is internal/util/inspect's inspect, required on first use.
func (s *errorSerdes) inspect(args ...js.Value) (js.Value, error) {
	return s.l.In(s.f, "inspect", 106, 3, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		if s.utilInspect.IsNullish() {
			if m := x.Do(106, 27, func() (js.Value, error) { return builtin.Require(s.r, "internal/util/inspect") }); x.Err == nil {
				s.utilInspect = m.Keep()
			}
		}
		fn := x.Get(107, 30, s.utilInspect, "inspect")
		return x.CallFn(107, 30, fn, s.utilInspect, "internalUtilInspect.inspect", x.Spread(107, 38, args)...)
	})
}

// getConstructors is GetConstructors(object): the truthy own constructor of each object of
// object's chain, object first.
func (s *errorSerdes) getConstructors(object js.Value) ([]js.Value, error) {
	var constructors []js.Value
	_, err := s.l.In(s.f, "GetConstructors", 82, 3, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		for current := object; x.Err == nil && !current.IsNull(); current = x.Prim(86, 15, s.getPrototypeOf, current) {
			desc := x.Prim(87, 18, s.getOwnPropertyDescriptor, current, x.Str("constructor"))
			if !desc.IsNullish() && x.Get(88, 15, desc, "value").ToBoolean() {
				if v := x.Get(91, 21, desc, "value"); x.Err == nil {
					constructors = append(constructors, v)
				}
			}
		}
		return js.Value{}
	})
	return constructors, err
}

// getName is GetName(object): object's own name, when it is a data property.
func (s *errorSerdes) getName(object js.Value) (js.Value, error) {
	return s.l.In(s.f, "GetName", 100, 3, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		desc := x.Prim(100, 16, s.getOwnPropertyDescriptor, object, x.Str("name"))
		if desc.IsNullish() {
			return js.Value{}
		}
		return x.Get(101, 16, desc, "value")
	})
}

// tryGetAllProperties is TryGetAllProperties(object, target): the descriptors of the properties of
// object's chain, the nearest holder's of each name, in a null-prototype object; a getter's is the
// value it gives target, a cause's value is serialized in turn, and a function's or a symbol's is
// left out.
func (s *errorSerdes) tryGetAllProperties(object, target js.Value) (js.Value, error) {
	return s.l.In(s.f, "TryGetAllProperties", 48, 3, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		all := s.nullObject(x, 48, 15)
		if object.IsNull() {
			return all
		}
		proto := x.Prim(52, 36, s.getPrototypeOf, object)
		inherited := x.Do(52, 16, func() (js.Value, error) { return s.tryGetAllProperties(proto, target) })
		x.Prim(51, 3, s.objectAssign, all, inherited)
		keys := x.Prim(53, 16, s.getOwnPropertyNames, object)
		each := x.Closure(&s.eachT, "", 1, s.eachProperty, x.Object("object", object, "target", target, "all", all), false)
		x.Prim(54, 3, s.forEach, keys, each)
		return all
	})
}

// eachProperty is TryGetAllProperties' (key) => {...}: key's descriptor into all.
func (s *errorSerdes) eachProperty(c js.FunctionCall) (js.Value, error) {
	object, target, all := s.l.Var(c.Data, "object"), s.l.Var(c.Data, "target"), s.l.Var(c.Data, "all")
	key := c.Argument(0)
	return s.l.In(s.f, "", 58, 20, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		descriptor := x.Prim(58, 20, s.getOwnPropertyDescriptor, object, key)
		if x.Err != nil {
			caught(x)
			return js.Value{}
		}
		if getter := x.Get(60, 31, descriptor, "get"); x.Err == nil && getter.ToBoolean() && !goutil.Is(key, "__proto__") {
			v := x.Call(63, 28, getter, target, "getter")
			x.Set(63, 20, descriptor, "value", v)
			x.Do(64, 9, func() (js.Value, error) { return js.Value{}, descriptor.Delete("get") })
			x.Do(65, 9, func() (js.Value, error) { return js.Value{}, descriptor.Delete("set") })
			if !caught(x) {
				return js.Value{}
			}
		}
		if goutil.Is(key, "cause") {
			value := x.Get(71, 52, descriptor, "value")
			serialized := x.Do(71, 26, func() (js.Value, error) { return s.serializeError(js.Value{}, value) })
			x.Set(71, 18, descriptor, "value", serialized)
			x.SetK(72, 10, all, key, descriptor)
			return js.Value{}
		}
		if !s.has(x, 73, 24, descriptor, "value") {
			return js.Value{}
		}
		if t := x.Get(74, 31, descriptor, "value").TypeOf(); x.Err != nil || t == "function" {
			return js.Value{}
		}
		if t := x.Get(74, 73, descriptor, "value").TypeOf(); x.Err == nil && t != "symbol" {
			x.SetK(75, 10, all, key, descriptor)
		}
		return js.Value{}
	})
}

func (s *errorSerdes) deserializeErrorJS(c js.FunctionCall) (js.Value, error) {
	return s.deserializeError(c.This, c.Argument(0))
}

// deserializeError(errValue): the value serializeError's bytes stand for. An error is made anew of
// its constructor's prototype and its properties' descriptors, tagged as an Error.
func (s *errorSerdes) deserializeError(this, errValue js.Value) (js.Value, error) {
	return s.l.In(s.f, "deserializeError", 158, 3, this, s.deserializeFn, func(x *goutil.Run) js.Value {
		if s.deserialize.IsNullish() {
			v8 := x.Do(158, 19, func() (js.Value, error) { return builtin.Require(s.r, "v8") })
			if v := x.Get(158, 33, v8, "deserialize"); x.Err == nil {
				s.deserialize = v.Keep()
			}
		}
		tag := x.GetK(159, 16, errValue, x.Number(0))
		switch {
		case x.Err != nil:
			return js.Value{}
		case goutil.IsNumber(tag, kSerializedError):
			return s.deserializedError(x, errValue)
		case goutil.IsNumber(tag, kSerializedObject):
			rest := x.Invoke(174, 32, errValue, "subarray", "error.subarray", x.Number(1))
			return x.Call(174, 14, s.deserialize, js.Value{}, "deserialize", rest)
		case goutil.IsNumber(tag, kInspectedError):
			buf := x.Do(176, 14, func() (js.Value, error) { return s.fromBuffer(errValue) })
			return x.Invoke(176, 32, buf, "toString", "fromBuffer(...).toString", x.Str("utf8"))
		case goutil.IsNumber(tag, kInspectedSymbol):
			buf := x.Do(178, 19, func() (js.Value, error) { return s.fromBuffer(errValue) })
			text := x.Invoke(179, 53, buf, "toString", "buf.toString", x.Str("utf8"))
			end := x.Sub(179, 96, x.Get(179, 96, buf, "length"), x.Number(1))
			desc := x.Prim(179, 24, s.substring, text, x.Number(kSymbolStringLength), end)
			return x.Prim(179, 14, s.symbolFor, desc)
		case goutil.IsNumber(tag, kCustomInspectedObject):
			o := s.nullObject(x, 182, 14)
			fn := x.Closure(&s.customT, "[nodejs.util.inspect.custom]", 0, s.customInspected, errValue, false)
			x.SetK(184, 9, o, s.customInspect, fn)
			return o
		}
		assert := x.Do(187, 3, func() (js.Value, error) { return builtin.Require(s.r, "assert") })
		x.Invoke(187, 21, assert, "fail", "require(...).fail", x.Str("This should not happen"))
		return js.Value{}
	})
}

// deserializedError is deserializeError's case kSerializedError.
func (s *errorSerdes) deserializedError(x *goutil.Run, errValue js.Value) js.Value {
	rest := x.Invoke(161, 61, errValue, "subarray", "error.subarray", x.Number(1))
	parts := x.Call(161, 43, s.deserialize, js.Value{}, "deserialize", rest)
	constructor := x.Do(161, 15, func() (js.Value, error) {
		return goutil.Destructure(s.r, parts, "constructor", "deserialize(...)")
	})
	properties := x.Do(161, 28, func() (js.Value, error) {
		return goutil.Destructure(s.r, parts, "properties", "deserialize(...)")
	})
	ctor := x.GetK(162, 26, s.errors, constructor)
	inner := s.nullObject(x, 165, 14)
	x.Set(165, 32, inner, "value", x.Str("Error"))
	x.Set(165, 48, inner, "configurable", x.Bool(true))
	desc := s.nullObject(x, 163, 41)
	x.Set(165, 7, desc, "value", inner)
	x.Set(166, 7, desc, "enumerable", x.Bool(true))
	x.Prim(163, 7, s.defineProperty, properties, s.toStringTag, desc)
	if s.has(x, 168, 19, properties, "cause") && s.has(x, 168, 44, x.Get(168, 58, properties, "cause"), "value") {
		holder := x.Get(169, 20, properties, "cause")
		value := x.Get(169, 68, x.Get(169, 62, properties, "cause"), "value")
		value = x.Do(169, 34, func() (js.Value, error) { return s.deserializeError(js.Value{}, value) })
		x.Set(169, 26, holder, "value", value)
	}
	return x.Prim(171, 14, s.objectCreate, x.Get(171, 32, ctor, "prototype"), properties)
}

// fromBuffer(errValue) is the buffer of errValue's bytes after the first.
func (s *errorSerdes) fromBuffer(errValue js.Value) (js.Value, error) {
	return s.l.In(s.f, "fromBuffer", 151, 3, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		from := x.Get(151, 17, s.buffer, "from")
		ab := x.Prim(151, 22, s.taBuffer, errValue)
		offset := x.Add(152, 22, x.Prim(152, 22, s.taByteOffset, errValue), x.Number(1))
		length := x.Sub(153, 22, x.Prim(153, 22, s.taByteLength, errValue), x.Number(1))
		return x.CallFn(151, 17, from, s.buffer, "Buffer.from", ab, offset, length)
	})
}

// customInspected is a custom-inspected object's [customInspectSymbol]: () => the inspection it
// holds, its scope's error.
func (s *errorSerdes) customInspected(c js.FunctionCall) (js.Value, error) {
	errValue := c.Data
	return s.l.In(s.f, "[nodejs.util.inspect.custom]", 184, 38, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		buf := x.Do(184, 38, func() (js.Value, error) { return s.fromBuffer(errValue) })
		return x.Invoke(184, 56, buf, "toString", "fromBuffer(...).toString", x.Str("utf8"))
	})
}
