package goutil

import (
	"unsafe"

	"github.com/samyfodil/warp/js"
)

// A port of one of node's lib files runs each of its functions in the frame node's has (Frames),
// moved to each operation that can throw or run JavaScript, at the operation's line and column in
// node's file, so what it throws shows node's stack. It reads, converts and calls what node's code
// does, in its order. Lib is what a port's functions share in a Runtime; Run is one call of one.

// bodyIndex is the index of a function's Go body in its Runtime's bodies (AddBody).
var bodyIndex = js.NewPrivate("goutil method body")

type bodiesKey struct{}

// AddBody notes body as the Go body of fn, a function of a port's whose body makes its frame itself:
// a port's operation calling fn (Run.CallFn) runs body with no call in between.
func AddBody(r *js.Runtime, fn js.Value, body js.Func) error {
	bodies := bodiesOf(r)
	if err := fn.SetPrivate(bodyIndex, r.Number(float64(len(*bodies)))); err != nil {
		return err
	}
	*bodies = append(*bodies, body)
	return nil
}

// BodyOf is the Go body AddBody noted for fn, or nil.
func BodyOf(r *js.Runtime, fn js.Value) js.Func { return bodyIn(bodiesOf(r), fn) }

func bodiesOf(r *js.Runtime) *[]js.Func {
	bodies, _ := r.Data(bodiesKey{}).(*[]js.Func)
	if bodies == nil {
		bodies = new([]js.Func)
		r.SetData(bodiesKey{}, bodies)
	}
	return bodies
}

func bodyIn(bodies *[]js.Func, fn js.Value) js.Func {
	if !fn.IsFunction() {
		return nil
	}
	if i, ok := fn.GetPrivateNumber(bodyIndex); ok && int(i) < len(*bodies) {
		return (*bodies)[int(i)]
	}
	return nil
}

// Lib is a port's state in a Runtime: the constant strings of node's code, interned once, and the
// inline cache of each property name.
type Lib struct {
	R *js.Runtime
	// Body is the Go body that a call of fn runs in place of the call, or nil, for a function with
	// no body AddBody noted: EventEmitter.prototype's methods, for one.
	Body func(fn js.Value) js.Func

	keys     map[string]js.Value
	props    map[string]js.PropKey
	bodies   *[]js.Func
	literals map[*Literal]*js.ObjectTemplate
	objProto js.Value
	free     []*Run // the Runs of calls that have returned, for the next calls
	pc       [256]propSlot
	kc       [256]keySlot
	bc       [64]bodySlot
}

// A bodySlot is a slot of CallFn's cache of the Go bodies its call sites run: the function, kept
// alive while the slot holds it so that no other function can take its place, and its body.
type bodySlot struct {
	fn   js.Value
	body js.Func
}

// bodyAt is the Go body of fn, a method a call at line:col calls, or nil.
func (l *Lib) bodyAt(line, col int, fn js.Value) js.Func {
	s := &l.bc[(uint32(line)<<12|uint32(col))*0x9E3779B1>>26]
	if s.body != nil && s.fn.SameAs(fn) {
		return s.body
	}
	body := bodyIn(l.bodies, fn)
	if body == nil && l.Body != nil {
		body = l.Body(fn)
	}
	if body != nil {
		*s = bodySlot{fn.Keep(), body}
	}
	return body
}

// A keySlot is a slot of Lib.Key's cache in front of keys, as a propSlot is of props.
type keySlot struct {
	name string
	v    js.Value
}

// A propSlot is a slot of Lib.Prop's cache in front of props: the names a port passes are its
// constants, each found at its slot by its bytes' address with no hashing; a slot holding another
// name, or none, sends the lookup to the map.
type propSlot struct {
	name string
	key  js.PropKey
}

func propSlotOf(name string) int {
	h := uintptr(unsafe.Pointer(unsafe.StringData(name))) + uintptr(len(name))
	h ^= h >> 7
	h ^= h >> 13
	return int(h & 255)
}

// NewLib returns a port's Lib in r.
func NewLib(r *js.Runtime) *Lib {
	return &Lib{R: r, keys: map[string]js.Value{}, props: map[string]js.PropKey{}, bodies: bodiesOf(r), literals: map[*Literal]*js.ObjectTemplate{}}
}

// Text is the JS string s, made for its use; making one fails only on a full arena, which the next
// operation reports.
func (l *Lib) Text(s string) js.Value {
	v, _ := l.R.ToValue(s)
	return v
}

// Key is the constant string s, interned once: a property name or a literal of node's.
func (l *Lib) Key(s string) js.Value {
	slot := &l.kc[propSlotOf(s)]
	if slot.name == s && s != "" {
		return slot.v
	}
	if v, ok := l.keys[s]; ok {
		*slot = keySlot{name: s, v: v}
		return v
	}
	v, err := l.R.Key(s)
	if err != nil {
		return l.Text(s)
	}
	v = v.Keep()
	l.keys[s] = v
	*slot = keySlot{name: s, v: v}
	return v
}

// Prop is the property name with its inline cache.
func (l *Lib) Prop(name string) (js.PropKey, bool) {
	s := &l.pc[propSlotOf(name)]
	if s.name == name && name != "" {
		return s.key, true
	}
	if k, ok := l.props[name]; ok {
		*s = propSlot{name: name, key: k}
		return k, true
	}
	k, err := l.R.PropKey(name)
	if err != nil {
		return js.PropKey{}, false
	}
	l.props[name] = k
	*s = propSlot{name: name, key: k}
	return k, true
}

// Get is strict-mode o[key].
func (l *Lib) Get(o js.Value, key string) (js.Value, error) {
	if o.IsObject() {
		if k, ok := l.Prop(key); ok {
			return o.GetProp(k)
		}
	}
	return Get(l.R, o, l.Key(key))
}

// Set is strict-mode o[key] = v.
func (l *Lib) Set(o js.Value, key string, v js.Value) error {
	if o.IsObject() {
		if k, ok := l.Prop(key); ok {
			return o.SetProp(k, v)
		}
	}
	return Set(l.R, o, l.Key(key), v)
}

// Define is the property key: v of an object literal.
func (l *Lib) Define(o js.Value, key string, v js.Value) error {
	return o.DefineDataProperty(key, v, true, true, true)
}

// Call is a call of fn, which the expression expr names in V8's TypeError when fn is no function.
func (l *Lib) Call(fn, this js.Value, expr string, args ...js.Value) (js.Value, error) {
	if !fn.IsFunction() {
		return js.Value{}, l.R.ThrowTypeError("%s is not a function", expr)
	}
	return l.R.Call(fn, this, args...)
}

// Invoke is o.name(...args), expr naming o.name in V8's TypeError.
func (l *Lib) Invoke(o js.Value, name, expr string, args ...js.Value) (js.Value, error) {
	fn, err := l.Get(o, name)
	if err != nil {
		return js.Value{}, err
	}
	return l.Call(fn, o, expr, args...)
}

// Function makes a function declaration of node's: new may call it and it has a prototype.
func (l *Lib) Function(name string, length int, body js.Func) (js.Value, error) {
	return ScopedFunction(l.R, name, length, body)
}

// A Declaration is a function declaration of node's, its name, length and Go body, and where its
// function is kept.
type Declaration struct {
	dst    *js.Value
	name   string
	length int
	body   js.Func
}

// Declare is the declaration of a function name of length length, running body, kept in dst.
func Declare(dst *js.Value, name string, length int, body js.Func) Declaration {
	return Declaration{dst, name, length, body}
}

// Functions makes the functions of decls (Function), keeping each.
func (l *Lib) Functions(decls ...Declaration) error {
	for _, d := range decls {
		v, err := l.Function(d.name, d.length, d.body)
		if err != nil {
			return err
		}
		*d.dst = v.Keep()
	}
	return nil
}

// Closure makes a closure of node's from its template, made once, with its scope data: a function
// declaration when ctor (new may call it and it has a prototype), else an arrow function or method.
func (l *Lib) Closure(t **js.FunctionTemplate, name string, length int, fn js.Func, data js.Value, ctor bool) (js.Value, error) {
	if *t == nil {
		mk := l.R.NewFunctionTemplate
		if ctor {
			mk = l.R.NewConstructorTemplate
		}
		tm, err := mk(name, length, fn)
		if err != nil {
			return js.Value{}, err
		}
		*t = tm
	}
	return (*t).New(data)
}

// Scope is a closure's scope object, or an object literal: keys and values in pairs, born with them
// all as V8 makes a literal.
func (l *Lib) Scope(kv ...any) (js.Value, error) {
	var kb [8]js.PropKey
	var vb [8]js.Value
	keys, values := kb[:0], vb[:0]
	for i := 0; i < len(kv); i += 2 {
		k, ok := l.Prop(kv[i].(string))
		if !ok {
			return l.defineScope(kv)
		}
		keys, values = append(keys, k), append(values, kv[i+1].(js.Value))
	}
	return l.R.NewObjectWith(js.Value{}, keys, values)
}

// defineScope is Scope one property at a time.
func (l *Lib) defineScope(kv []any) (js.Value, error) {
	o, err := l.R.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	for i := 0; i < len(kv); i += 2 {
		if err := l.Define(o, kv[i].(string), kv[i+1].(js.Value)); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

// In runs body as the function name of the file whose frames f are, called on this, at line:col;
// callee is the function, the zero Value when not known.
// The Run is the Lib's for the call: body must not keep it past its return.
func (l *Lib) In(f *Frames, name string, line, col int, this, callee js.Value, body func(x *Run) js.Value) (out js.Value, err error) {
	x := l.newRun(f, name)
	err = f.Method(name, line, col, this, callee, func() error {
		out = body(x)
		return x.Err
	})
	*x = Run{}
	l.free = append(l.free, x)
	return out, err
}

// newRun is a Run of the function name, one a returned call left when there is one: a call made
// one would otherwise be the Go garbage of every call.
func (l *Lib) newRun(f *Frames, name string) *Run {
	n := len(l.free)
	if n == 0 {
		return &Run{L: l, F: f, Name: name}
	}
	x := l.free[n-1]
	l.free = l.free[:n-1]
	x.L, x.F, x.Name = l, f, name
	return x
}

// Scoped is the variable key of a closure's scope.
func Scoped(scope js.Value, key string) js.Value {
	v, _ := scope.Get(key)
	return v
}

// Var is the variable key of a closure's scope, found through the name's inline cache.
func (l *Lib) Var(scope js.Value, key string) js.Value {
	k, ok := l.Prop(key)
	if !ok {
		return Scoped(scope, key)
	}
	v, _ := scope.GetProp(k)
	return v
}

// A Literal is the keys of one of node's object literals, in its order (NewLiteral). Lib.New makes
// its objects born with them, copies of one boilerplate, as V8 makes a literal's.
type Literal struct{ keys []string }

// NewLiteral is the literal of keys.
func NewLiteral(keys ...string) *Literal { return &Literal{keys: keys} }

// New is the object literal lit holding values, one per key in its order.
func (l *Lib) New(lit *Literal, values ...js.Value) (js.Value, error) {
	t, err := l.template(lit)
	if err != nil {
		return js.Value{}, err
	}
	return t.NewInstanceWith(l.objProto, values...)
}

// template is lit's object template in l's Runtime.
func (l *Lib) template(lit *Literal) (*js.ObjectTemplate, error) {
	if t, ok := l.literals[lit]; ok {
		return t, nil
	}
	if l.objProto.IsUndefined() {
		o, err := l.R.NewObject()
		if err != nil {
			return nil, err
		}
		p, err := o.Prototype()
		if err != nil {
			return nil, err
		}
		l.objProto = p.Keep()
	}
	t := l.R.NewObjectTemplate()
	for _, k := range lit.keys {
		if err := t.Set(l.Key(k), js.Value{}); err != nil {
			return nil, err
		}
	}
	l.literals[lit] = t
	return t, nil
}

// Run is one call of a function of a port, in its frame. Each operation moves the frame to its
// place in node's file first; after one fails the rest do nothing, so a body reads as node's does
// and returns the first error (Err). A body checks Err before a loop that operations do not end.
type Run struct {
	L    *Lib
	F    *Frames
	Name string
	Ctor bool // the frame is a constructor's, which new called
	Err  error
}

// At moves the frame to line:col.
func (x *Run) At(line, col int) {
	if x.Ctor {
		x.F.ConstructAt(x.Name, line, col)
		return
	}
	x.F.At(x.Name, line, col)
}

// Fail is the call failing with err, unless an operation failed before.
func (x *Run) Fail(err error) {
	if x.Err == nil {
		x.Err = err
	}
}

// Do is op at line:col, unless an operation failed.
func (x *Run) Do(line, col int, op func() (js.Value, error)) js.Value {
	if x.Err != nil {
		return js.Value{}
	}
	x.At(line, col)
	v, err := op()
	x.Fail(err)
	return v
}

// Get is o.key.
func (x *Run) Get(line, col int, o js.Value, key string) js.Value {
	return x.Do(line, col, func() (js.Value, error) { return x.L.Get(o, key) })
}

// GetK is o[key].
func (x *Run) GetK(line, col int, o, key js.Value) js.Value {
	return x.Do(line, col, func() (js.Value, error) { return Get(x.L.R, o, key) })
}

// Set is o.key = v.
func (x *Run) Set(line, col int, o js.Value, key string, v js.Value) {
	x.Do(line, col, func() (js.Value, error) { return js.Value{}, x.L.Set(o, key, v) })
}

// SetK is o[key] = v.
func (x *Run) SetK(line, col int, o, key, v js.Value) {
	x.Do(line, col, func() (js.Value, error) { return js.Value{}, Set(x.L.R, o, key, v) })
}

// Call is fn(...args) with this, expr naming fn in the TypeError when it is no function.
func (x *Run) Call(line, col int, fn, this js.Value, expr string, args ...js.Value) js.Value {
	return x.Do(line, col, func() (js.Value, error) { return x.L.Call(fn, this, expr, args...) })
}

// Invoke is o.key(...args), read and called at the name. (Arguments that read or call anything are
// made between a Get and a CallFn instead, in node's order.)
func (x *Run) Invoke(line, col int, o js.Value, key, expr string, args ...js.Value) js.Value {
	fn := x.Get(line, col, o, key)
	return x.CallFn(line, col, fn, o, expr, args...)
}

// CallFn is Call for a method read from o: one with a Go body (AddBody, Lib.Body) runs it with no
// call.
func (x *Run) CallFn(line, col int, fn, o js.Value, expr string, args ...js.Value) js.Value {
	if x.Err != nil {
		return js.Value{}
	}
	if body := x.L.bodyAt(line, col, fn); body != nil {
		return x.Do(line, col, func() (js.Value, error) { return x.L.R.CallFunc(body, o, args...) })
	}
	return x.Call(line, col, fn, o, expr, args...)
}

// CallK is o[key](...args): read at line:getCol (the [) and called at line:callCol (the ( ).
func (x *Run) CallK(line, getCol, callCol int, o, key js.Value, expr string, args ...js.Value) js.Value {
	fn := x.GetK(line, getCol, o, key)
	return x.CallFn(line, callCol, fn, o, expr, args...)
}

// Construct is new ctor(...args).
func (x *Run) Construct(line, col int, ctor js.Value, args ...js.Value) js.Value {
	return x.Do(line, col, func() (js.Value, error) { return x.L.R.Construct(ctor, ctor, args...) })
}

// Array is the array literal [...items].
func (x *Run) Array(items ...js.Value) js.Value {
	if x.Err != nil {
		return js.Value{}
	}
	v, err := x.L.R.NewArray(items...)
	x.Err = err
	return v
}

// Object is an object literal of keys and values in pairs.
func (x *Run) Object(kv ...any) js.Value {
	if x.Err != nil {
		return js.Value{}
	}
	v, err := x.L.Scope(kv...)
	x.Err = err
	return v
}

// New is the object literal lit holding values, one per key in its order.
func (x *Run) New(lit *Literal, values ...js.Value) js.Value {
	if x.Err != nil {
		return js.Value{}
	}
	v, err := x.L.New(lit, values...)
	x.Err = err
	return v
}

// Closure is a function of node's made in the running function, from its template, with scope.
func (x *Run) Closure(t **js.FunctionTemplate, name string, length int, fn js.Func, scope js.Value, ctor bool) js.Value {
	if x.Err != nil {
		return js.Value{}
	}
	v, err := x.L.Closure(t, name, length, fn, scope, ctor)
	x.Err = err
	return v
}

// Null is null.
func (x *Run) Null() js.Value {
	v, err := x.L.R.ToValue(nil)
	x.Fail(err)
	return v
}

// Bool is the boolean b.
func (x *Run) Bool(b bool) js.Value { return x.L.R.Bool(b) }

// Number is the number f.
func (x *Run) Number(f float64) js.Value { return x.L.R.Number(f) }

// Str is the constant string s, interned.
func (x *Run) Str(s string) js.Value { return x.L.Key(s) }

// Text is the string s, made for this call (Str interns constants).
func (x *Run) Text(s string) js.Value {
	if x.Err != nil {
		return js.Value{}
	}
	v, err := x.L.R.ToValue(s)
	x.Err = err
	return v
}

// Build is the string fn writes, built in the arena (js.Runtime.BuildString).
func (x *Run) Build(fn func(b *js.StringBuilder) error) js.Value {
	if x.Err != nil {
		return js.Value{}
	}
	v, err := x.L.R.BuildString(fn)
	x.Err = err
	return v
}

// ToStr is ToString(v).
func (x *Run) ToStr(line, col int, v js.Value) js.Value {
	if x.Err != nil || v.IsString() {
		return v
	}
	return x.Do(line, col, func() (js.Value, error) { return x.L.R.ToStringValue(v) })
}

// Emit is o.emit(...args).
func (x *Run) Emit(line, col int, o js.Value, expr string, args ...js.Value) js.Value {
	return x.Invoke(line, col, o, "emit", expr, args...)
}

// Lt is a < b.
func (x *Run) Lt(line, col int, a, b js.Value) bool { return x.cmp(line, col, a, b, x.L.R.LessThan) }

// Gt is a > b.
func (x *Run) Gt(line, col int, a, b js.Value) bool {
	return x.cmp(line, col, a, b, x.L.R.GreaterThan)
}

// Le is a <= b.
func (x *Run) Le(line, col int, a, b js.Value) bool {
	return x.cmp(line, col, a, b, x.L.R.LessThanOrEqual)
}

// Ge is a >= b.
func (x *Run) Ge(line, col int, a, b js.Value) bool {
	return x.cmp(line, col, a, b, x.L.R.GreaterThanOrEqual)
}

func (x *Run) cmp(line, col int, a, b js.Value, op func(a, b js.Value) (bool, error)) bool {
	if x.Err != nil {
		return false
	}
	if !a.IsNumber() || !b.IsNumber() {
		x.At(line, col)
	}
	out, err := op(a, b)
	x.Err = err
	return out
}

// Add is a + b.
func (x *Run) Add(line, col int, a, b js.Value) js.Value {
	if x.Err != nil {
		return js.Value{}
	}
	if a.IsString() && b.IsString() {
		v, err := x.L.R.Concat(a, b)
		x.Err = err
		return v
	}
	return x.Do(line, col, func() (js.Value, error) { return Add(x.L.R, a, b) })
}

// Sub is a - b.
func (x *Run) Sub(line, col int, a, b js.Value) js.Value {
	return x.Do(line, col, func() (js.Value, error) { return Sub(x.L.R, a, b) })
}

// Dec is --v's value.
func (x *Run) Dec(line, col int, v js.Value) js.Value {
	return x.Do(line, col, func() (js.Value, error) { return Dec(x.L.R, v) })
}

// Num is the number a numeric operator with a Number on its other side takes of v: a BigInt is the
// TypeError of mixing the two.
func (x *Run) Num(line, col int, v js.Value) float64 {
	if x.Err != nil {
		return 0
	}
	if v.IsNumber() {
		f, _ := v.ToNumber()
		return f
	}
	x.At(line, col)
	n, err := x.L.R.ToNumeric(v)
	if err != nil {
		x.Err = err
		return 0
	}
	if n.IsBigInt() {
		x.Err = x.L.R.ThrowTypeError("Cannot mix BigInt and other types, use explicit conversions")
		return 0
	}
	f, _ := n.ToNumber()
	return f
}

// Length is v.length: a string's units.
func (x *Run) Length(line, col int, v js.Value) js.Value {
	if x.Err != nil {
		return js.Value{}
	}
	if v.IsString() {
		n, err := v.Length()
		x.Err = err
		return x.Number(float64(n))
	}
	return x.Get(line, col, v, "length")
}

// Prim is the primordial fn called with args at line:col.
func (x *Run) Prim(line, col int, fn js.Value, args ...js.Value) js.Value {
	return x.Do(line, col, func() (js.Value, error) { return x.L.R.Call(fn, js.Value{}, args...) })
}

// Spread is what ...items yields at line:col, items an array the running function made (a rest
// parameter): items itself while array iteration is intact, else what the protocol yields.
func (x *Run) Spread(line, col int, items []js.Value) []js.Value {
	if x.Err != nil || x.L.R.ArrayIterationIntact() {
		return items
	}
	arr := x.Array(items...)
	var out []js.Value
	x.Do(line, col, func() (js.Value, error) {
		return js.Value{}, x.L.R.ForOf(arr, func(v js.Value) error {
			out = append(out, v)
			return nil
		})
	})
	return out
}

// Each is for (const item of items) at line:col, items an array the running function made: a loop
// over items itself while array iteration is intact. fn returning false is a break.
func (x *Run) Each(line, col int, items []js.Value, fn func(item js.Value) bool) {
	if x.Err != nil {
		return
	}
	if x.L.R.ArrayIterationIntact() {
		for _, it := range items {
			if !fn(it) || x.Err != nil {
				return
			}
		}
		return
	}
	arr := x.Array(items...)
	x.Do(line, col, func() (js.Value, error) {
		return js.Value{}, x.L.R.ForOf(arr, func(v js.Value) error {
			if !fn(v) && x.Err == nil {
				return js.BreakLoop
			}
			return x.Err
		})
	})
}

// Push is ArrayPrototypePush(arr, ...items) at line:col: Array.prototype.push as the realm made it,
// with no call when arr takes the items as plain stores.
func (x *Run) Push(line, col int, arr js.Value, items ...js.Value) {
	x.Do(line, col, func() (js.Value, error) { return js.Value{}, arr.Push(items...) })
}

// InstanceOf is v instanceof ctor.
func (x *Run) InstanceOf(line, col int, v, ctor js.Value) bool {
	return x.Do(line, col, func() (js.Value, error) {
		ok, err := x.L.R.InstanceOf(v, ctor)
		return x.L.R.Bool(ok), err
	}).ToBoolean()
}

// Is is v === s.
func Is(v js.Value, s string) bool { return v.EqualsString(s) }

// IsNumber is v === n.
func IsNumber(v js.Value, n float64) bool {
	if !v.IsNumber() {
		return false
	}
	f, _ := v.ToNumber()
	return f == n
}

// NotObject is v === null || typeof v !== 'object'.
func NotObject(v js.Value) bool { return v.IsNull() || v.TypeOf() != "object" }
