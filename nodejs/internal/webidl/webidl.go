// Package webidl builds the web-platform interfaces warp implements in Go: a class whose
// constructor, operations and attributes are Go functions (WebIDL's interface object and
// prototype), brand checks on the Go data an instance carries, and WebIDL's conversions of JS
// values.
package webidl

import (
	"math"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/samyfodil/warp/internal/wtf8"
	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
)

// Class is an interface object and its prototype.
type Class struct {
	r     *js.Runtime
	Name  string
	Ctor  js.Value
	Proto js.Value
	// Scoped makes the operations and attributes defined after it scoped host functions
	// (js.Runtime.NewScopedFunction): for an interface whose methods keep no Value in Go past a call.
	Scoped bool
	// Lent makes them lent host functions instead (js.Runtime.NewLentFunction).
	Lent bool
}

// NewClass makes the interface name. construct runs for `new`, with This an object whose prototype
// is new.target's, so a JS subclass of the interface gets its own prototype; it returns the Go data
// the instance carries (nil for none). A nil construct makes the interface not constructible
// ("Illegal constructor"); calling it without new throws, as for every WebIDL interface.
func NewClass(r *js.Runtime, name string, length int, construct func(call js.FunctionCall) (any, error), opts ...ClassOption) (*Class, error) {
	return newClass(r, name, length, construct, false, opts)
}

// NewScopedClass is NewClass for an interface whose constructor, operations and attributes keep no
// Value in Go past a call: all of them are scoped host functions (Scoped).
func NewScopedClass(r *js.Runtime, name string, length int, construct func(call js.FunctionCall) (any, error), opts ...ClassOption) (*Class, error) {
	return newClass(r, name, length, construct, true, opts)
}

// NewScopedClassAs is NewScopedClass for an interface whose class reports shell, not name, in "Class
// constructor shell cannot be invoked without 'new'" (undici's bundled classes are _Headers and the
// like).
func NewScopedClassAs(r *js.Runtime, shell, name string, length int, construct func(call js.FunctionCall) (any, error)) (*Class, error) {
	c, err := newClass(r, shell, length, construct, true, nil)
	if err != nil {
		return nil, err
	}
	n, err := r.ToValue(name)
	if err != nil {
		return nil, err
	}
	c.Name = name
	if err := c.Ctor.DefineDataProperty("name", n, false, false, true); err != nil {
		return nil, err
	}
	return c, c.setTag()
}

// NewLentClass is NewScopedClass with lent host functions (js.Runtime.NewLentFunction), for an
// interface on a hot path.
func NewLentClass(r *js.Runtime, name string, length int, construct func(call js.FunctionCall) (any, error), opts ...ClassOption) (*Class, error) {
	c := &Class{r: r, Name: name, Scoped: true, Lent: true}
	ctor, err := goutil.Class(r, name, length, r.NewLentFunction, interfaceConstructor(r, construct))
	if err != nil {
		return nil, err
	}
	return c, c.init(ctor, opts)
}

// NewRawClass is NewLentClass with a raw constructor (js.RawFunc), for an interface constructed on a
// hot path: construct returns the instance's host data, if any.
func NewRawClass(r *js.Runtime, name string, length int, construct func(c js.RawCall) (any, error), opts ...ClassOption) (*Class, error) {
	c := &Class{r: r, Name: name, Scoped: true, Lent: true}
	ctor, err := goutil.RawClass(r, name, length, func(call js.RawCall) (js.Raw, error) {
		data, err := construct(call)
		if err != nil || data == nil {
			return js.Raw{}, err
		}
		return js.Raw{}, call.SetHostData(call.This(), data)
	})
	if err != nil {
		return nil, err
	}
	return c, c.init(ctor, opts)
}

// interfaceConstructor is the constructor body running construct.
func interfaceConstructor(r *js.Runtime, construct func(call js.FunctionCall) (any, error)) js.Func {
	return func(call js.FunctionCall) (js.Value, error) {
		if construct == nil {
			return js.Value{}, Throw(r, "TypeError", "Illegal constructor")
		}
		data, err := construct(call)
		if err != nil {
			return js.Value{}, err
		}
		if data != nil {
			return js.Value{}, r.SetHostData(call.This, data)
		}
		return js.Value{}, nil
	}
}

// NewSubclass makes the interface name inheriting from parent, a JS class whose constructor must
// make the instance (one with private fields, say): construct runs for `new` and returns the
// instance, typically from Runtime.Construct(parent, call.NewTarget, ...). A plain call throws with
// className, the name the class itself reports.
func NewSubclass(r *js.Runtime, name, className string, length int, parent js.Value, construct js.Func) (*Class, error) {
	ctor, err := goutil.ClassWithNewTarget(r, className, length, r.NewFunction, construct)
	if err != nil {
		return nil, err
	}
	n, err := r.ToValue(name)
	if err != nil {
		return nil, err
	}
	if err := ctor.DefineDataProperty("name", n, false, false, true); err != nil {
		return nil, err
	}
	c := &Class{r: r, Name: name}
	if err := c.init(ctor, nil); err != nil {
		return nil, err
	}
	return c, c.Extends(parent)
}

func newClass(r *js.Runtime, name string, length int, construct func(call js.FunctionCall) (any, error), scoped bool, opts []ClassOption) (*Class, error) {
	mk := r.NewFunction
	if scoped {
		mk = r.NewScopedFunction
	}
	ctor, err := goutil.Class(r, name, length, mk, interfaceConstructor(r, construct))
	if err != nil {
		return nil, err
	}
	c := &Class{r: r, Name: name, Scoped: scoped}
	return c, c.init(ctor, opts)
}

// ClassOption changes how a class is made.
type ClassOption int

// TagLater leaves the prototype's toStringTag to Tag, for a node class whose JS defines it after its
// members (TextEncoder, TextDecoder). Moving it there afterwards would delete an entry that is not
// the prototype's last, which takes the prototype's shape away.
const TagLater ClassOption = 1

// init makes ctor c's interface object.
func (c *Class) init(ctor js.Value, opts []ClassOption) error {
	c.Ctor = ctor
	var err error
	if c.Proto, err = ctor.Get("prototype"); err != nil {
		return err
	}
	if err := ctor.DefineDataProperty("prototype", c.Proto, false, false, false); err != nil {
		return err
	}
	for _, o := range opts {
		if o == TagLater {
			return nil
		}
	}
	return c.setTag()
}

// setTag gives the prototype its toStringTag, the interface's name.
func (c *Class) setTag() error {
	tag, err := c.r.Symbol("toStringTag")
	if err != nil {
		return err
	}
	n, err := c.r.ToValue(c.Name)
	if err != nil {
		return err
	}
	return c.Proto.DefineDataProperty(tag, n, false, false, true)
}

// Tag defines the prototype's toStringTag of a class made with TagLater.
func (c *Class) Tag() error { return c.setTag() }

// Extends makes c inherit from parent: c's prototype from parent's, c from parent.
func (c *Class) Extends(parent js.Value) error {
	pp, err := parent.Get("prototype")
	if err != nil {
		return err
	}
	if err := c.Proto.SetPrototype(pp); err != nil {
		return err
	}
	return c.Ctor.SetPrototype(parent)
}

// New makes an instance of c carrying data without running its constructor (an object the platform
// creates itself, a ReadableStreamDefaultController, say).
func (c *Class) New(data any) (js.Value, error) { return c.r.NewHostObject(c.Proto, data) }

// NewInstance is New for an instance whose state is in its own slots: it carries no host data.
func (c *Class) NewInstance() (js.Value, error) { return c.r.NewObjectWithPrototype(c.Proto) }

// Method defines an operation on the prototype: enumerable, writable, configurable.
func (c *Class) Method(name string, length int, fn js.Func) error {
	return c.defineOp(c.Proto, name, length, fn)
}

// Static defines an operation on the interface object.
func (c *Class) Static(name string, length int, fn js.Func) error {
	return c.defineOp(c.Ctor, name, length, fn)
}

// Attribute defines an attribute on the prototype: an enumerable, configurable accessor, read-only
// when set is nil.
func (c *Class) Attribute(name string, get, set js.Func) error {
	return c.defineAttr(c.Proto, name, get, set)
}

// StaticAttribute defines an attribute on the interface object.
func (c *Class) StaticAttribute(name string, get js.Func) error {
	return c.defineAttr(c.Ctor, name, get, nil)
}

// Alias makes the prototype's from the same function as its to (an iterable's @@iterator is its
// entries).
func (c *Class) Alias(from js.Value, to string) error {
	f, err := c.Proto.Get(to)
	if err != nil {
		return err
	}
	return c.Proto.DefineDataProperty(from, f, true, false, true)
}

// function makes one of c's operations or accessors.
func (c *Class) function(name string, fn js.Func) (js.Value, error) {
	if c.Lent {
		return c.r.NewLentFunction(name, fn)
	}
	if c.Scoped {
		return c.r.NewScopedFunction(name, fn)
	}
	return c.r.NewFunction(name, fn)
}

func (c *Class) defineOp(o js.Value, name string, length int, fn js.Func) error {
	f, err := c.function(name, fn)
	if err != nil {
		return err
	}
	if err := setLength(c.r, f, length); err != nil {
		return err
	}
	return o.DefineDataProperty(name, f, true, true, true)
}

// RawMethod is Method for a raw host function, which reads its receiver and arguments where the
// engine holds them (js.RawFunc).
func (c *Class) RawMethod(name string, length int, fn js.RawFunc) error {
	f, err := c.r.NewRawFunction(name, fn)
	if err != nil {
		return err
	}
	if err := setLength(c.r, f, length); err != nil {
		return err
	}
	return c.Proto.DefineDataProperty(name, f, true, true, true)
}

func (c *Class) defineAttr(o js.Value, name string, get, set js.Func) error {
	g, err := c.function("get "+name, get)
	if err != nil {
		return err
	}
	var s js.Value
	if set != nil {
		if s, err = c.function("set "+name, set); err != nil {
			return err
		}
		if err := setLength(c.r, s, 1); err != nil {
			return err
		}
	}
	return o.DefineAccessorProperty(name, g, s, true, true)
}

func setLength(r *js.Runtime, f js.Value, n int) error {
	v, err := r.ToValue(n)
	if err != nil {
		return err
	}
	return f.DefineDataProperty("length", v, false, false, true)
}

// Data returns the Go data of type T that v carries, if it does.
func Data[T any](r *js.Runtime, v js.Value) (T, bool) {
	d, _ := r.HostData(v)
	t, ok := d.(T)
	return t, ok
}

// RawData is Data for a raw call's value.
func RawData[T any](c js.RawCall, x js.Raw) (T, bool) {
	d, _ := c.HostData(x)
	t, ok := d.(T)
	return t, ok
}

// This brand-checks a receiver: its Go data of type T, else node's ERR_INVALID_THIS TypeError
// naming the interface.
func This[T any](r *js.Runtime, this js.Value, iface string) (T, error) {
	if t, ok := Data[T](r, this); ok {
		return t, nil
	}
	var zero T
	return zero, nerrors.Throw(nerrors.NewTypeError(r, nerrors.ErrCodeInvalidThis, "Value of \"this\" must be of type %s", iface))
}

// Branded brand-checks a receiver whose state is in its own slots: it has the private slot brand,
// else node's ERR_INVALID_THIS TypeError naming the interface.
func Branded(r *js.Runtime, this js.Value, brand js.Private, iface string) error {
	if this.HasPrivate(brand) {
		return nil
	}
	return nerrors.Throw(nerrors.NewTypeError(r, nerrors.ErrCodeInvalidThis, "Value of \"this\" must be of type %s", iface))
}

// String is String(v): ToString, but a symbol's description where ToString would throw.
func String(v js.Value) (string, error) {
	if v.IsSymbol() {
		return v.String(), nil
	}
	return v.ToString()
}

// pastDepth is what inspect shows past its depth for an object with keys of its own, as node's Blob
// has (its state, under symbols): "[Constructor]", with its toStringTag when that differs, stylized
// "special".
func pastDepth(r *js.Runtime, this, opts, tagKey js.Value) (js.Value, error) {
	label := "Object"
	ctor, err := this.Get("constructor")
	if err != nil {
		return js.Value{}, err
	}
	if ctor.IsFunction() {
		n, err := ctor.Get("name")
		if err != nil {
			return js.Value{}, err
		}
		if n.IsString() && !n.EqualsString("") {
			label = n.String()
		}
	}
	tag, err := this.GetKey(tagKey)
	if err != nil {
		return js.Value{}, err
	}
	if tag.IsString() && !tag.EqualsString("") && !tag.EqualsString(label) {
		label += " [" + tag.String() + "]"
	}
	s, err := r.ToValue("[" + label + "]")
	if err != nil {
		return js.Value{}, err
	}
	stylize, err := opts.Get("stylize")
	if err != nil || !stylize.IsFunction() {
		return s, err
	}
	special, err := r.ToValue("special")
	if err != nil {
		return js.Value{}, err
	}
	return stylize.Call(opts, s, special)
}

// Throw returns the error throwing ScriptError(ctorName, msg).
func Throw(r *js.Runtime, ctorName, msg string) error {
	return nerrors.Throw(ScriptError(r, ctorName, msg))
}

// ScriptError is new ctorName(msg) as a script makes it, from the global constructor of that name,
// which the script may have replaced: undici's errors, which are not node's primordials.
func ScriptError(r *js.Runtime, ctorName, msg string) (js.Value, error) {
	ctor, err := r.Get(ctorName)
	if err != nil {
		return js.Value{}, err
	}
	m, err := r.ToValue(msg)
	if err != nil {
		return js.Value{}, err
	}
	return r.New(ctor, m)
}

// Coded returns the error throwing node's coded error: a ctorName (TypeError, RangeError, Error)
// carrying code.
func Coded(r *js.Runtime, ctorName, code, format string, args ...any) error {
	return nerrors.Throw(CodedError(r, ctorName, code, format, args...))
}

// CodedError is the error Coded throws, made and not thrown.
func CodedError(r *js.Runtime, ctorName, code, format string, args ...any) (js.Value, error) {
	return nerrors.NewKind(r, ctorName, code, append([]any{format}, args...)...)
}

// InvalidArgType is node's ERR_INVALID_ARG_TYPE for name, which must be what want says ("an
// instance of ReadableStream", "of type function") and is got.
func InvalidArgType(r *js.Runtime, name, want string, got js.Value) error {
	t, err := nerrors.SpecificType(r, got)
	if err != nil {
		return err
	}
	return Coded(r, "TypeError", nerrors.ErrCodeInvalidArgType, "The %s must be %s. Received %s", argName(name), want, t)
}

// InvalidArgValue is node's ERR_INVALID_ARG_VALUE.
func InvalidArgValue(r *js.Runtime, name string, got js.Value, reason string) error {
	kind := "argument"
	if strings.Contains(name, ".") {
		kind = "property"
	}
	return Coded(r, "TypeError", nerrors.ErrCodeInvalidArgValue, "The %s '%s' %s. Received %s", kind, name, reason, Inspect(r, got))
}

func argName(name string) string {
	switch {
	case strings.HasSuffix(name, " argument"):
		return name
	case strings.Contains(name, "."):
		return "\"" + name + "\" property"
	}
	return "\"" + name + "\" argument"
}

// Inspect is util.inspect(v), or a primitive's own rendering when node's is not to hand.
func Inspect(r *js.Runtime, v js.Value) string {
	if s, err := nerrors.Inspect(r, v); err == nil {
		return s
	}
	if v.IsString() {
		return "'" + v.String() + "'"
	}
	return r.NoSideEffectsToString(v)
}

// ── conversions ─────────────────────────────────────────────────────────────────────────────────

// DOMString is WebIDL's DOMString conversion: ToString.
func DOMString(v js.Value) (string, error) { return v.ToString() }

// USVString is WebIDL's USVString: ToString with each lone surrogate replaced by U+FFFD. A Go
// string from the engine already holds a lone surrogate as the replacement character's encoding or
// as WTF-8; either way it comes back as valid UTF-8.
func USVString(v js.Value) (string, error) {
	s, err := v.ToString()
	if err != nil {
		return "", err
	}
	return ToWellFormed(s), nil
}

// ToWellFormed replaces each lone surrogate (the engine's strings hold one as WTF-8) with U+FFFD.
func ToWellFormed(s string) string {
	if utf8.ValidString(s) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		c, n := wtf8.DecodeRuneInString(s[i:])
		if c >= 0xD800 && c <= 0xDFFF || c == utf8.RuneError && n == 1 {
			b.WriteString("\uFFFD")
		} else {
			b.WriteString(s[i : i+n])
		}
		i += n
	}
	return b.String()
}

// ByteString is WebIDL's ByteString: ToString, then a TypeError for any code unit above 0xFF; the
// result holds one byte per code unit.
func ByteString(r *js.Runtime, v js.Value, what string) (string, error) {
	s, err := v.ToString()
	if err != nil {
		return "", err
	}
	ascii := true
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			ascii = false
			break
		}
	}
	if ascii {
		return s, nil
	}
	b := make([]byte, 0, len(s))
	for _, c := range s {
		if c > 0xFF {
			return "", Throw(r, "TypeError", what+" is not a valid ByteString")
		}
		b = append(b, byte(c))
	}
	return string(b), nil
}

// Latin1ToString turns a ByteString's bytes back into the string whose code units they are.
func Latin1ToString(b string) string {
	for i := 0; i < len(b); i++ {
		if b[i] >= 0x80 {
			rs := make([]rune, len(b))
			for j := 0; j < len(b); j++ {
				rs[j] = rune(b[j])
			}
			return string(rs)
		}
	}
	return b
}

// UTF16Len is s's length in UTF-16 code units, JS's length.
func UTF16Len(s string) int {
	n := 0
	for _, c := range s {
		if c >= 0x10000 {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// EncodeUTF16 is s as UTF-16 code units.
func EncodeUTF16(s string) []uint16 { return utf16.Encode([]rune(s)) }

// UnrestrictedDouble is WebIDL's unrestricted double: ToNumber.
func UnrestrictedDouble(v js.Value) (float64, error) { return v.ToNumber() }

// Double is WebIDL's double: ToNumber, with a TypeError for NaN and the infinities.
func Double(r *js.Runtime, v js.Value, what string) (float64, error) {
	n, err := v.ToNumber()
	if err != nil {
		return 0, err
	}
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return 0, Throw(r, "TypeError", what+" is not a finite floating-point value.")
	}
	return n, nil
}

// UnsignedLongLong is WebIDL's [EnforceRange] unsigned long long when enforce, its plain
// conversion (modulo 2^64, as a float can carry it) otherwise.
func UnsignedLongLong(r *js.Runtime, v js.Value, enforce bool, what string) (uint64, error) {
	n, err := v.ToNumber()
	if err != nil {
		return 0, err
	}
	if enforce {
		if math.IsNaN(n) || math.IsInf(n, 0) {
			return 0, Throw(r, "TypeError", what+" is not a finite number")
		}
		n = math.Trunc(n)
		if n < 0 || n > (1<<53)-1 {
			return 0, Throw(r, "TypeError", what+" is outside the accepted range of 0 to 9007199254740991, inclusive")
		}
		return uint64(n), nil
	}
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return 0, nil
	}
	n = math.Trunc(n)
	if n < 0 {
		n = math.Mod(n, 1<<64) + (1 << 64)
	}
	return uint64(math.Mod(n, 1<<64)), nil
}

// Dictionary reads member name of a dictionary argument v: undefined when v is undefined or null.
// v must be an object otherwise (callers check with IsDictionary).
func Dictionary(v js.Value, name string) (js.Value, error) {
	if v.IsNullish() {
		return js.Value{}, nil
	}
	return v.Get(name)
}

// IsDictionary reports whether v may be converted to a dictionary: undefined, null or an object.
func IsDictionary(v js.Value) bool { return v.IsNullish() || v.IsObject() }

// Callback checks a callback member: undefined passes as undefined; anything else must be callable.
func Callback(r *js.Runtime, v js.Value, what string) (js.Value, error) {
	if v.IsUndefined() || v.IsFunction() {
		return v, nil
	}
	return js.Value{}, InvalidArgType(r, what, "of type function", v)
}

// InspectStyle is how a custom inspect passes util.inspect's options on to the fields it shows.
type InspectStyle int

const (
	// InspectNested is node's Blob: one level deeper, "[Blob]" past the depth.
	InspectNested InspectStyle = iota
	// InspectStream is the web streams' customInspect: InspectNested, but undefined past the depth
	// (the function returns its own this, which is unbound).
	InspectStream
	// InspectAsGiven is undici's Headers and FormData: depth defaulting to the depth argument.
	InspectAsGiven
	// InspectDepth2 is undici's Request and Response: a null depth made 2.
	InspectDepth2
	// InspectBare is node's TextEncoder: its fields alone, without the interface's name.
	InspectBare
)

// DefineInspect gives proto node's util.inspect.custom: "Name { ...fields }", the fields from fields
// (name "" for a receiver that is not the interface's, shown as it is).
func DefineInspect(r *js.Runtime, proto js.Value, style InspectStyle, fields func(this js.Value) (string, js.Value, error)) error {
	symbol, err := r.Get("Symbol")
	if err != nil {
		return err
	}
	symFor, err := symbol.Get("for")
	if err != nil {
		return err
	}
	key, err := r.ToValue("nodejs.util.inspect.custom")
	if err != nil {
		return err
	}
	sym, err := symFor.Call(symbol, key)
	if err != nil {
		return err
	}
	object, err := r.Get("Object")
	if err != nil {
		return err
	}
	assign, err := object.Get("assign")
	if err != nil {
		return err
	}
	tagKey, err := r.Symbol("toStringTag")
	if err != nil {
		return err
	}
	f, err := r.NewMethod("[nodejs.util.inspect.custom]", 2, func(call js.FunctionCall) (js.Value, error) {
		name, o, err := fields(call.This)
		if err != nil || name == "" {
			return call.This, err
		}
		depthArg := call.Argument(0)
		depth, err := depthArg.ToNumber()
		if err != nil {
			return js.Value{}, err
		}
		inspect := call.Argument(2)
		if !inspect.IsFunction() {
			return r.ToValue(name)
		}
		opts := call.Argument(1)
		if !opts.IsObject() {
			if opts, err = r.NewObject(); err != nil {
				return js.Value{}, err
			}
		}
		od, err := opts.Get("depth")
		if err != nil {
			return js.Value{}, err
		}
		switch style {
		case InspectNested, InspectStream:
			if depth < 0 {
				if style == InspectStream {
					return js.Value{}, nil
				}
				return pastDepth(r, call.This, opts, tagKey)
			}
			fresh, err := r.NewObject()
			if err != nil {
				return js.Value{}, err
			}
			if opts, err = assign.Call(object, fresh, opts); err != nil {
				return js.Value{}, err
			}
			nd := js.Value{}
			if od.IsNullish() {
				if nd, err = r.ToValue(nil); err != nil {
					return js.Value{}, err
				}
			} else {
				n, err := od.ToNumber()
				if err != nil {
					return js.Value{}, err
				}
				if nd, err = r.ToValue(n - 1); err != nil {
					return js.Value{}, err
				}
			}
			if err := opts.Set("depth", nd); err != nil {
				return js.Value{}, err
			}
		case InspectAsGiven:
			if od.IsNullish() {
				if err := opts.Set("depth", depthArg); err != nil {
					return js.Value{}, err
				}
			}
		case InspectDepth2:
			if od.IsNull() {
				if err := opts.Set("depth", 2); err != nil {
					return js.Value{}, err
				}
			}
		}
		s, err := inspect.Call(js.Value{}, o, opts)
		if err != nil {
			return js.Value{}, err
		}
		if style == InspectBare {
			return s, nil
		}
		return r.ToValue(name + " " + s.String())
	})
	if err != nil {
		return err
	}
	return proto.DefineDataProperty(sym, f, true, false, true)
}

// BufferSourceBytes is the bytes a BufferSource names (an ArrayBuffer, a SharedArrayBuffer, a typed
// array or a DataView), aliasing its store: none for a detached buffer or a view past its buffer's
// end, as node reads them. ok is false for anything else.
func BufferSourceBytes(r *js.Runtime, v js.Value) ([]byte, bool) {
	if b, ok := r.Bytes(v); ok {
		return b, true
	}
	if v.IsArrayBufferView() || r.InternalClass(v) == "ArrayBuffer" {
		return []byte{}, true
	}
	return nil, false
}

// RawBufferSourceBytes is BufferSourceBytes for a raw call's value.
func RawBufferSourceBytes(c js.RawCall, x js.Raw) ([]byte, bool) {
	if b, ok := c.Bytes(x); ok {
		return b, true
	}
	if !x.IsObject() {
		return nil, false
	}
	v, err := c.Value(x)
	if err != nil {
		return nil, false
	}
	return BufferSourceBytes(c.Runtime(), v)
}
