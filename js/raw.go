package js

import (
	"math"

	jsruntime "github.com/samyfodil/warp/internal/js/runtime"
	"github.com/samyfodil/warp/internal/value"
)

// Raw is a value as the engine holds it, lent to one host call (docs/70): the caller keeps it alive,
// so it takes no pin and no handle, and it is good until that call returns. The zero Raw is
// undefined. What a host function keeps past its call it makes a Value (RawCall.Value), as a V8 fast
// API callback turns an argument into a Global.
type Raw struct {
	v  value.Value
	ok bool
}

func (x Raw) val() value.Value {
	if !x.ok {
		return value.Undefined
	}
	return x.v
}

// IsUndefined reports whether x is undefined.
func (x Raw) IsUndefined() bool { return !x.ok || x.v.Kind == value.KindUndefined }

// IsFunction reports whether x is callable.
func (x Raw) IsFunction() bool { return x.ok && x.v.IsFunction() }

// SameObject reports whether x and y are the same object.
func (x Raw) SameObject(y Raw) bool { return x.IsObject() && y.ok && x.v == y.v }

// Number is x's number, and whether x is one.
func (x Raw) Number() (float64, bool) {
	if !x.ok || !x.v.IsNumber() {
		return 0, false
	}
	return x.v.Number(), true
}

// IsNullish reports whether x is undefined or null.
func (x Raw) IsNullish() bool {
	return !x.ok || x.v.Kind == value.KindUndefined || x.v.Kind == value.KindNull
}

// IsString reports typeof x === "string".
func (x Raw) IsString() bool { return x.ok && x.v.IsString() }

// IsObject reports whether x is an object, functions included.
func (x Raw) IsObject() bool { return x.ok && x.v.IsObjectLike() }

// IsNull reports whether x is null (V8's Value::IsNull).
func (x Raw) IsNull() bool { return x.ok && x.v.Kind == value.KindNull }

// IsBoolean reports typeof x === "boolean" (V8's Value::IsBoolean).
func (x Raw) IsBoolean() bool { return x.ok && x.v.Kind == value.KindBool }

// IsTrue reports whether x is true (V8's Value::IsTrue).
func (x Raw) IsTrue() bool { return x.ok && x.v == value.True }

// IsArray is Array.isArray(x) where answering it can run nothing and throw nothing (ok): for a proxy,
// which answers as its target and throws once revoked, ok is false.
func (r *Runtime) IsArray(x Raw) (is, ok bool) {
	if r.faultErr != nil {
		return false, false
	}
	if !x.IsObject() {
		return false, true
	}
	if _, _, proxy := r.vm.ProxyParts(x.v); proxy {
		return false, false
	}
	is, err := r.vm.IsArray(x.v)
	return is, err == nil
}

// HasOwnProperty is Object.prototype.hasOwnProperty.call(o, key) where answering it can run nothing
// and throw nothing (ok): o an object that is no proxy and no module namespace, key a symbol or a
// string. For any other, ok is false.
func (r *Runtime) HasOwnProperty(o, key Raw) (has, ok bool) {
	if r.faultErr != nil || !o.IsObject() || !key.ok {
		return false, false
	}
	return r.vm.HasOwnPropertyQuiet(o.v, key.v)
}

// PropertyIsEnumerable is Object.prototype.propertyIsEnumerable.call(o, key) where answering it can
// run nothing and throw nothing (ok): o an object that is no proxy and no module namespace, key a
// symbol or a string. For any other, ok is false.
func (r *Runtime) PropertyIsEnumerable(o, key Raw) (is, ok bool) {
	if r.faultErr != nil || !o.IsObject() || !key.ok {
		return false, false
	}
	return r.vm.PropertyIsEnumerableQuiet(o.v, key.v)
}

// OwnData is o[key] where reading it can run nothing and throw nothing (ok): key, a symbol or a string
// that is no canonical numeric one, names a data property o owns, o an object that is no proxy and no
// module namespace. For any other, as for an accessor, an element or a key o does not own, ok is false.
func (r *Runtime) OwnData(o, key Raw) (v Value, ok bool) {
	if r.faultErr != nil || !o.IsObject() || !key.ok {
		return Value{}, false
	}
	x, ok := r.vm.OwnDataQuiet(o.v, key.v)
	if !ok {
		return Value{}, false
	}
	return r.value(x), true
}

// ObjectProtoToString is Object.prototype.toString.call(o) where answering it can run nothing and
// throw nothing (ok): o an object that is no proxy, whose @@toStringTag is no getter. For any other,
// ok is false.
func (r *Runtime) ObjectProtoToString(o Raw) (s string, ok bool) {
	if r.faultErr != nil || !o.IsObject() {
		return "", false
	}
	return r.vm.ObjectProtoToStringQuiet(o.v)
}

// NumberRaw is the number f as a Raw.
func NumberRaw(f float64) Raw { return Raw{v: value.Number(f), ok: true} }

// BoolRaw is b as a Raw.
func BoolRaw(b bool) Raw { return Raw{v: value.Bool(b), ok: true} }

// Raw is v lent as a Raw, for a raw host function's result.
func (v Value) Raw() Raw { return Raw{v: v.v, ok: v.r != nil} }

// RawCall is a raw host function's call: its receiver and arguments where the engine holds them.
type RawCall struct {
	r    *Runtime
	this value.Value
	args []value.Value
}

// Runtime is the Runtime the call runs in.
func (c RawCall) Runtime() *Runtime { return c.r }

// Len is the number of arguments passed.
func (c RawCall) Len() int { return len(c.args) }

// Arg is argument i, undefined past the ones passed.
func (c RawCall) Arg(i int) Raw {
	if i < 0 || i >= len(c.args) {
		return Raw{}
	}
	return Raw{v: c.args[i], ok: true}
}

// This is the call's receiver.
func (c RawCall) This() Raw { return Raw{v: c.this, ok: true} }

// NewTarget is the call's new.target: undefined unless it constructs.
func (c RawCall) NewTarget() Raw { return Raw{v: c.r.vm.HostNewTarget(), ok: true} }

// ToBoolean is ToBoolean(x).
func (c RawCall) ToBoolean(x Raw) bool { return c.r.vm.ToBoolean(x.val()) }

// Value makes x a Value the function can keep past the call: a pinned one.
func (c RawCall) Value(x Raw) (Value, error) {
	v := x.val()
	if v.IsSmi() {
		v = v.SmiToNumber()
	}
	if !needsPin(v) {
		return Value{r: c.r, v: v}, nil
	}
	return c.r.pinned(v), nil
}

// Lend is x as a lent Value, good until the call returns, for the Value API: no pin is made, since
// the caller's frame or the call's locals hold x. Keep pins it past the call.
func (c RawCall) Lend(x Raw) Value {
	v := x.val()
	if v.IsSmi() {
		v = v.SmiToNumber()
	}
	if !needsPin(v) {
		return Value{r: c.r, v: v}
	}
	return Value{r: c.r, v: v, p: lentRec}
}

// local is v, which an operation of the call made, as a Raw good until the call returns: the
// caller's frame holds the receiver and the arguments, the call's locals hold what it makes.
func (c RawCall) local(v value.Value) Raw {
	if needsPin(v) {
		c.r.vm.PushHostLocal(v)
	}
	return Raw{v: v, ok: true}
}

// ToNumber is ToNumber(x): an object's Symbol.toPrimitive, valueOf or toString runs.
func (c RawCall) ToNumber(x Raw) (float64, error) {
	v := x.val()
	if v.IsNumber() {
		return v.Number(), nil
	}
	if v.IsObjectLike() || v.IsBigInt() || v.IsSymbol() {
		n, err := c.r.vm.ToNumberOrThrow(v)
		if err != nil {
			return nan(), c.r.convertErr(err)
		}
		return n, nil
	}
	return c.r.vm.ToNumber(v), nil
}

// ToString is ToString(x), read out of the arena into a Go string.
func (c RawCall) ToString(x Raw) (string, error) {
	v := x.val()
	if s, ok := c.r.vm.StringContent(v); ok {
		return s, nil
	}
	s, err := c.r.vm.ToStringOrThrow(v)
	return s, c.r.convertErr(err)
}

// Bytes is the store of x, an ArrayBuffer, a SharedArrayBuffer or a typed array, where the engine
// keeps it: no copy. It is good until JS runs or the call returns, since a resize or a transfer moves
// or detaches it.
func (c RawCall) Bytes(x Raw) ([]byte, bool) { return c.r.vm.BufferBytes(x.val()) }

// String is s as a JS string, good until the call returns.
func (c RawCall) String(s string) (Raw, error) {
	c.collectIfPressed()
	v, err := c.r.vm.AllocString(s)
	if err != nil {
		return Raw{}, c.r.convertErr(err)
	}
	return c.local(v), nil
}

// NewObject is a new plain object, good until the call returns.
func (c RawCall) NewObject() (Raw, error) {
	c.collectIfPressed()
	v, err := c.r.vm.NewObject()
	if err != nil {
		return Raw{}, c.r.convertErr(err)
	}
	return c.local(v), nil
}

// collectIfPressed collects before an allocation once the heap asks for it: everything a raw call
// holds is rooted, by the caller's frame or as one of the call's locals.
func (c RawCall) collectIfPressed() {
	if c.r.vm.HeapPressure() {
		c.r.maybeCollect()
	}
}

// Get is o[k], as Value.GetProp.
func (c RawCall) Get(o Raw, k PropKey) (Raw, error) {
	r, v := c.r, o.val()
	if p := k.k; p != nil && p.ref != 0 && v.IsObjectLike() {
		res, err := r.vm.GetPropertyCached(v, p.ref, &p.ic)
		if err != nil {
			return Raw{}, r.convertErr(err)
		}
		return c.local(res), nil
	}
	res, err := Value{r: r, v: v}.Get(k.Name())
	if err != nil {
		return Raw{}, err
	}
	return c.local(res.v), nil
}

// Set is o[k] = x in strict mode, as Value.SetProp.
func (c RawCall) Set(o Raw, k PropKey, x Raw) error {
	r, v := c.r, o.val()
	if p := k.k; p != nil && p.ref != 0 && v.IsObjectLike() {
		return r.convertErr(r.vm.SetPropertyCached(v, p.ref, x.val(), &p.ic))
	}
	return Value{r: r, v: v}.SetKeyValue(k.Value(), Value{r: r, v: x.val()})
}

// Private is o's private value for p, and whether it has one.
func (c RawCall) Private(o Raw, p Private) (Raw, bool) {
	k, err := c.r.privSlot(p)
	if err != nil {
		return Raw{}, false
	}
	x, ok := c.r.vm.GetPrivateAt(o.val(), k.ref, &k.at)
	if !ok {
		return Raw{}, false
	}
	return c.local(x), true
}

// HostData is the Go data o was made with (NewHostObject), as Runtime.HostData.
func (c RawCall) HostData(o Raw) (any, bool) {
	if !o.IsObject() {
		return nil, false
	}
	return c.r.HostData(Value{r: c.r, v: o.v})
}

// HasPrivate reports whether o has a private value for p.
func (c RawCall) HasPrivate(o Raw, p Private) bool {
	_, ok := c.Private(o, p)
	return ok
}

// SetPrivate sets o's private value for p; o must be an object.
func (c RawCall) SetPrivate(o Raw, p Private, x Raw) error {
	return c.Lend(o).SetPrivate(p, c.Lend(x))
}

// SetHostData attaches data to o, as Runtime.SetHostData.
func (c RawCall) SetHostData(o Raw, data any) error { return c.r.SetHostData(c.Lend(o), data) }

// SetInternalFieldCount gives o, an object a host constructor makes, n internal fields, as
// Value.SetInternalFieldCount.
func (c RawCall) SetInternalFieldCount(o Raw, n int) error { return c.Lend(o).SetInternalFieldCount(n) }

// TypedArrayName is the constructor name of x's typed array kind, "" when x is not a typed array.
func (c RawCall) TypedArrayName(x Raw) string { return c.r.vm.TypedArrayName(x.val()) }

// AppendUnits appends the UTF-16 code units of the string x to dst, as Value.AppendUnits.
func (c RawCall) AppendUnits(dst []uint16, x Raw) ([]uint16, error) {
	return c.r.vm.StringUnits(dst, x.val())
}

// StringFromUnits is a string holding the UTF-16 code units, good until the call returns.
func (c RawCall) StringFromUnits(units []uint16) (Raw, error) {
	c.collectIfPressed()
	v, err := c.r.vm.StringFromUnits(units)
	if err != nil {
		return Raw{}, c.r.convertErr(err)
	}
	return c.local(v), nil
}

// StringFromUTF8 is a string holding the UTF-8 bytes b, good until the call returns (V8's
// String::NewFromUtf8): an ill-formed sequence reads as U+FFFD. b is copied, and may be a buffer's
// bytes (Bytes).
func (c RawCall) StringFromUTF8(b []byte) (Raw, error) {
	c.collectIfPressed()
	v, err := c.r.vm.StringFromUTF8(b)
	if err != nil {
		return Raw{}, c.r.convertErr(err)
	}
	return c.local(v), nil
}

// UTF8Length is the length of string x's UTF-8, a lone surrogate as U+FFFD (V8's
// String::Utf8Length); 0 for a value that is no string.
func (c RawCall) UTF8Length(x Raw) (int, error) {
	n, err := c.r.vm.UTF8Length(x.val())
	return n, c.r.convertErr(err)
}

// WriteUTF8 writes as much of string x's UTF-8 as fits whole in dst, a lone surrogate as U+FFFD,
// and returns the bytes written (V8's String::WriteUtf8 with REPLACE_INVALID_UTF8); nothing for a
// value that is no string. dst may be a buffer's bytes (Bytes).
func (c RawCall) WriteUTF8(dst []byte, x Raw) (int, error) {
	n, err := c.r.vm.WriteUTF8(dst, x.val())
	return n, c.r.convertErr(err)
}

// NewUint8Array is a new Uint8Array over a new ArrayBuffer of n zero bytes, good until the call
// returns (V8's Uint8Array::New over ArrayBuffer::New); Bytes reads its memory.
func (c RawCall) NewUint8Array(n int) (Raw, error) {
	if n < 0 || uint64(n) > math.MaxUint32 {
		return Raw{}, &EngineError{errBufferTooLong}
	}
	c.collectIfPressed()
	v, err := c.r.vm.NewUint8Array(uint32(n))
	if err != nil {
		return Raw{}, c.r.convertErr(err)
	}
	return c.local(v), nil
}

// Fields is o's internal fields, as Value.Fields.
func (c RawCall) Fields(o Raw) RawFields {
	x := o.val()
	if x.IsObjectLike() {
		if ctx, n, ok := c.r.vm.CachedInternalFields(x.Ref()); ok {
			return RawFields{c: c, ctx: ctx, n: n}
		}
	}
	ctx, n := c.r.vm.InternalFieldsOf(x)
	return RawFields{c: c, ctx: ctx, n: n}
}

// RawFields is an object's internal fields read and written as Raw values in a raw call.
type RawFields struct {
	c   RawCall
	ctx uint32
	n   int
}

// Len is how many fields there are.
func (f RawFields) Len() int { return f.n }

// Get is field i, undefined past the last field.
func (f RawFields) Get(i int) Raw {
	if uint(i) >= uint(f.n) {
		return Raw{}
	}
	return f.c.local(f.c.r.vm.ReadFieldAt(f.ctx, i))
}

// Number is field i as a number, false when there is no field i or it is not a number.
func (f RawFields) Number(i int) (float64, bool) {
	if uint(i) >= uint(f.n) {
		return 0, false
	}
	x := f.c.r.vm.ReadFieldAt(f.ctx, i)
	if !x.IsNumber() {
		return 0, false
	}
	return x.Number(), true
}

// Set stores x in field i; nothing past the last field.
func (f RawFields) Set(i int, x Raw) {
	if uint(i) < uint(f.n) {
		f.c.r.vm.WriteFieldAt(f.ctx, i, x.val())
	}
}

// Call calls fn with this and args. JS runs: a Bytes view taken before may be stale after it.
func (c RawCall) Call(fn, this Raw, args ...Raw) (Raw, error) {
	r, f := c.r, fn.val()
	if !f.IsFunction() {
		return Raw{}, r.ThrowTypeError("%s is not a function", r.vm.ToString(f))
	}
	entry := r.enterJS()
	var res value.Value
	var err error
	if st := r.vm.CallStage(len(args)); st != nil {
		for i, a := range args {
			st[i] = a.val()
		}
		res, err = r.vm.CallStaged(f, this.val(), len(args))
	} else {
		a, top := c.rawArgs(args)
		res, err = r.vm.Call(f, this.val(), a)
		r.popRaw(top)
	}
	r.leaveJS(entry)
	if err != nil {
		return Raw{}, r.convertErr(err)
	}
	return c.local(res), nil
}

// Construct is Reflect.construct(ctor, args, newTarget); an undefined newTarget means ctor.
func (c RawCall) Construct(ctor, newTarget Raw, args ...Raw) (Raw, error) {
	r, f, nt := c.r, ctor.val(), newTarget.val()
	if nt.Kind == value.KindUndefined {
		nt = f
	}
	a, top := c.rawArgs(args)
	entry := r.enterJS()
	res, err := r.vm.Construct(f, a, nt)
	r.leaveJS(entry)
	r.popRaw(top)
	if err != nil {
		return Raw{}, r.convertErr(err)
	}
	return c.local(res), nil
}

// rawArgs is args as engine values in a window of the Runtime's reused stack, popped with popRaw.
func (c RawCall) rawArgs(args []Raw) ([]value.Value, int) {
	r := c.r
	top := len(r.rawBuf)
	for _, a := range args {
		r.rawBuf = append(r.rawBuf, a.val())
	}
	return r.rawBuf[top:len(r.rawBuf):len(r.rawBuf)], top
}

// RawFunc is a host function that reads its arguments as Raw values and converts only what it uses
// (docs/70). Its zero result is undefined. The Values the Value API makes in its body are lent, as a
// lent host function's are (NewLentFunction): Keep, or RawCall.Value, makes one it keeps.
type RawFunc func(c RawCall) (Raw, error)

// NewRawFunction is NewFunction for a RawFunc.
func (r *Runtime) NewRawFunction(name string, fn RawFunc) (Value, error) {
	return r.newHostFunction(name, r.rawHostFunc(fn))
}

// NewRawMethod is NewMethod for a RawFunc.
func (r *Runtime) NewRawMethod(name string, length int, fn RawFunc) (Value, error) {
	f, err := r.NewRawFunction(name, fn)
	if err != nil {
		return Value{}, err
	}
	return r.asMethod(f, length)
}

// NewRawConstructor is NewConstructor for a RawFunc, whose call's NewTarget is the construct's
// new.target.
func (r *Runtime) NewRawConstructor(name string, fn RawFunc) (Value, error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	return r.alloc(func() (Value, error) { return r.newHostConstructor(name, r.rawHostFunc(fn), nil, false) })
}

// rawHostFunc is hostFunc for a RawFunc: the receiver and arguments are lent, not wrapped.
func (r *Runtime) rawHostFunc(fn RawFunc) jsruntime.HostFunc {
	return func(_ *jsruntime.VM, this value.Value, args []value.Value) (res value.Value, err error) {
		depth, frames, locals, entered := r.depth, len(r.bodies), r.vm.HostLocalCount(), r.vm.HostFrameCount()
		r.depth++
		// The body's end lets go of what it lent and leaves the frames it entered; a body that does
		// not reach it, panicking, has the deferred call do so and recover.
		ended := false
		defer func() {
			if !ended {
				r.vm.TruncateHostFrames(entered)
				r.endRawBody(depth, frames, locals)
				if p := recover(); p != nil {
					res, err = value.Undefined, r.fromPanic(p)
				}
			}
		}()
		// What the Value API makes in the body is lent, as in a lent host function's (Lend).
		r.bodies = append(r.bodies, lentBody)
		out, ferr := fn(RawCall{r: r, this: this, args: args})
		if ferr != nil {
			if r.vm.HostFrameCount() > entered {
				r.noteHostThrow(ferr)
			}
			res, err = value.Undefined, r.toThrow(ferr)
		} else {
			res = out.val()
		}
		ended = true
		if r.vm.HostFrameCount() != entered {
			r.vm.TruncateHostFrames(entered)
		}
		r.endRawBody(depth, frames, locals)
		return res, err
	}
}

// EnterFrame is InFrame's frame for a run of the body's own: site's frame, with receiver this, is on
// the stack for the calls the body makes until it leaves the frame (LeaveFrame), and the body's end
// leaves every frame it entered.
func (c RawCall) EnterFrame(site FrameSite, this Raw) {
	c.r.vm.PushHostFrame(site.id, this.val(), value.Undefined)
}

// LeaveFrame leaves the frame the body entered last.
func (c RawCall) LeaveFrame() { c.r.vm.PopHostFrame() }

// NewFastConstructor is NewRawConstructor with a fast variant for its calls, NewFastFunction's.
func (r *Runtime) NewFastConstructor(name string, fast FastFunc, slow RawFunc) (Value, error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	return r.alloc(func() (Value, error) {
		return r.newHostConstructor(name, r.rawHostFunc(slow), r.fastHostFunc(fast), false)
	})
}

// TryQueueJobWith is QueueJobWith for a fast variant: false when the job could not be queued (the
// heap is full), with nothing queued, for the variant to decline.
func (r *Runtime) TryQueueJobWith(callback Value, arg Raw) bool {
	return r.faultErr == nil && callback.r == r && r.vm.QueueJobWith(callback.v, arg.val()) == nil
}

// FastFunc is a host function's fast variant, as V8's fast API calls (v8::CFunction) have one:
// machine code calls it without most of a host call's bookkeeping. It reads its call's receiver and
// arguments and answers (x, true), or declines with false, which has the call made by the function's
// RawFunc instead, as if fast had not run. It is given no Runtime: it neither throws nor calls into
// JS. A panic in it is thrown as one in the RawFunc would be.
type FastFunc func(c FastCall) (Raw, bool)

// FastCall is a FastFunc's call: its receiver and arguments, lent as a RawCall's are.
type FastCall struct {
	this value.Value
	args []value.Value
}

// Len is the number of arguments passed.
func (c FastCall) Len() int { return len(c.args) }

// Arg is argument i, undefined past the ones passed.
func (c FastCall) Arg(i int) Raw {
	if i < 0 || i >= len(c.args) {
		return Raw{}
	}
	return Raw{v: c.args[i], ok: true}
}

// This is the call's receiver.
func (c FastCall) This() Raw { return Raw{v: c.this, ok: true} }

// NewFastFunction is NewRawFunction for a function with a fast variant: machine code calls fast,
// and slow where fast declines; every other caller calls slow.
func (r *Runtime) NewFastFunction(name string, fast FastFunc, slow RawFunc) (Value, error) {
	return r.newFastHostFunction(name, r.rawHostFunc(slow), r.fastHostFunc(fast))
}

// NewFastMethod is NewFastFunction for a method: of the given length, with no [[Construct]].
func (r *Runtime) NewFastMethod(name string, length int, fast FastFunc, slow RawFunc) (Value, error) {
	f, err := r.NewFastFunction(name, fast, slow)
	if err != nil {
		return Value{}, err
	}
	return r.asMethod(f, length)
}

// DataProperty is o's property k when reading it runs no code, V8's JSReceiver::GetDataProperty, for
// a fast variant: the value of the data property found first up o's prototype chain. ok is false
// where the read is not that (the walk meets a proxy or an accessor, or finds nothing), for the
// caller to read it the ordinary way.
func (r *Runtime) DataProperty(o Raw, k PropKey) (Raw, bool) {
	p := k.k
	if r.faultErr != nil || p == nil || p.ref == 0 {
		return Raw{}, false
	}
	v, ok := r.vm.DataPropertyCached(o.val(), p.ref, &p.ic)
	return Raw{v: v, ok: true}, ok
}

// Getter is the getter of o's accessor property k with no code run, V8's LookupIterator in its
// ACCESSOR state and the AccessorPair's getter: of the property found first up o's prototype chain,
// for a caller that knows what a getter of its own answers. ok is false where the walk meets a
// proxy or an exotic object, or finds a data property or nothing.
func (r *Runtime) Getter(o Raw, k PropKey) (Raw, bool) {
	p := k.k
	if r.faultErr != nil || p == nil || p.ref == 0 {
		return Raw{}, false
	}
	v, ok := r.vm.GetterCached(o.val(), p.ref, &p.ic)
	return Raw{v: v, ok: true}, ok
}

// MapEntry is Map m's value for key, V8's v8::Map::Get, which reads m's entries and runs no code:
// undefined for a key m does not hold. ok is false when m is not a Map.
func (r *Runtime) MapEntry(m, key Raw) (Raw, bool) {
	if r.faultErr != nil || !r.vm.IsCollection(m.val(), true) {
		return Raw{}, false
	}
	v, err := r.vm.MapGet(m.val(), key.val())
	if err != nil {
		return Raw{}, false
	}
	return Raw{v: v, ok: true}, true
}

// fastHostFunc is the runtime's fast variant for fast. It counts in the call depth as a host call
// does, for a call back into the Runtime fast makes through one it captured. A panic out of fast the
// VM catches, and throws what fastPanicked makes of it (jsruntime.VM.SetFastPanic).
func (r *Runtime) fastHostFunc(fast FastFunc) jsruntime.FastHostFunc {
	return func(this value.Value, args []value.Value) (value.Value, bool) {
		r.depth++
		out, ok := fast(FastCall{this: this, args: args})
		r.depth--
		return out.val(), ok
	}
}

// fastPanicked is the throw of a panic out of a fast variant (fastHostFunc), which left the call depth
// it counted in.
func (r *Runtime) fastPanicked(p any) error {
	r.depth--
	return r.fromPanic(p)
}

// endRawBody lets go of what a raw host function's body lent: the host locals past locals and the
// bodies past frames, and puts the call depth back to depth.
func (r *Runtime) endRawBody(depth, frames, locals int) {
	if r.vm.HostLocalCount() != locals {
		r.vm.TruncateHostLocals(locals)
	}
	r.bodies = r.bodies[:frames]
	r.depth = depth
}

// NewContinuationFunction makes a function named name that answers the current continuation-preserved
// data (ContinuationData), or with set one that replaces it with its first argument: V8's builtins for
// them, which native code runs without leaving machine code.
func (r *Runtime) NewContinuationFunction(name string, set bool) (Value, error) {
	return r.newContinuation(name, func() (value.Value, error) { return r.vm.NewContinuationFunction(set) })
}

// A ContinuationOp is what a continuation method does with the continuation-preserved data.
type ContinuationOp uint8

const (
	// ContinuationGet answers the data.
	ContinuationGet ContinuationOp = iota
	// ContinuationSet replaces it with the first argument and answers undefined.
	ContinuationSet
	// ContinuationExchange replaces it with the first argument and answers the data it replaced.
	ContinuationExchange
)

// NewContinuationMethod is a method named name, of the given length and with no [[Construct]], doing
// op with the continuation-preserved data natively, as NewContinuationFunction's functions do.
func (r *Runtime) NewContinuationMethod(name string, length int, op ContinuationOp) (Value, error) {
	f, err := r.newContinuation(name, func() (value.Value, error) {
		if op == ContinuationExchange {
			return r.vm.NewContinuationExchange()
		}
		return r.vm.NewContinuationFunction(op == ContinuationSet)
	})
	if err != nil {
		return Value{}, err
	}
	return r.asMethod(f, length)
}

func (r *Runtime) newContinuation(name string, build func() (value.Value, error)) (Value, error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	return r.alloc(func() (Value, error) {
		mark := r.vm.HostFuncCount()
		f, err := build()
		if err == nil {
			err = r.nameFunction(f, name)
		}
		if err != nil {
			r.vm.TruncateHostFuncs(mark)
			return Value{}, r.convertErr(err)
		}
		return r.wrap(f)
	})
}

// Key is the property key name as a string, interned as the engine's own keys are, so a get or set
// with it (Value.GetKey, Value.SetKey) finds the key without hashing the name each time.
func (r *Runtime) Key(name string) (Value, error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	return r.alloc(func() (Value, error) {
		k, err := r.vm.InternKey(name)
		if err != nil {
			return Value{}, r.convertErr(err)
		}
		return r.wrap(k)
	})
}

// keyOf is a property key a method takes as any (a Go string, or a Value) as the Value it looks up:
// a Go string interned, as Key makes it, where ToValue would allocate a string the engine then
// interns.
func (r *Runtime) keyOf(key any) (Value, error) {
	if name, ok := key.(string); ok {
		return r.Key(name)
	}
	return r.ToValue(key)
}

// ContinuationRaw is the current continuation-preserved data (ContinuationData), lent.
func (r *Runtime) ContinuationRaw() Raw { return Raw{v: r.vm.ContinuationData(), ok: true} }

// SetContinuationRaw makes x the current continuation-preserved data.
func (r *Runtime) SetContinuationRaw(x Raw) { r.vm.SetContinuationData(x.val()) }
