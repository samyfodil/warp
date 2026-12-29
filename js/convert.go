package js

import (
	"errors"
	"fmt"
	"math"
	"math/big"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"time"

	jsruntime "github.com/samyfodil/warp/internal/js/runtime"
	"github.com/samyfodil/warp/internal/value"
)

// Conversions work on RAW values: nothing they build is pinned until the final result, which is what
// keeps a struct's conversion from paying a pin (a Go cleanup and a root slot) per field. They run
// under jsruntime.HoldCollection, so no collection can free a raw value Go is still holding, even across a
// call that runs JS (a getter, a helper). The reflection is done once per Go type: encoderOf and
// decoderOf cache a plan (fields, keys, element converters) and later conversions only execute it.

// ── Go → JS ─────────────────────────────────────────────────────────────────────────────────────

var (
	timeType  = reflect.TypeFor[time.Time]()
	valueType = reflect.TypeFor[Value]()
	errorType = reflect.TypeFor[error]()
	bigType   = reflect.TypeFor[*big.Int]()
)

// toRaw is ToValue without the pin; the caller holds collection.
func (r *Runtime) toRaw(x any) (value.Value, error) {
	switch v := x.(type) {
	case nil:
		return value.Null, nil
	case Value:
		return r.raw(v)
	case string:
		return r.str(v)
	case bool:
		return value.Bool(v), nil
	case float64:
		return value.Number(v), nil
	case int:
		return value.Number(float64(v)), nil
	case *big.Int:
		return r.newBigIntRaw(v)
	case Func:
		return r.newFunctionRaw("", v)
	case func(FunctionCall) (Value, error):
		return r.newFunctionRaw("", v)
	case func(FunctionCall) Value:
		return r.newFunctionRaw("", func(c FunctionCall) (Value, error) { return v(c), nil })
	case HostFunction:
		return r.vm.DefineCallback(v.hostFunc(r), nil)
	case error:
		return r.newErrorRaw("Error", v.Error())
	}
	rv := reflect.ValueOf(x)
	return encoderOf(rv.Type())(r, rv)
}

// encoder converts a Go value of one type to a raw JS value.
type encoder func(r *Runtime, rv reflect.Value) (value.Value, error)

var encoders sync.Map // reflect.Type → encoder

// encoderOf returns t's cached encoder, building it on first use. A recursive type finds a forwarding
// placeholder for itself while its own encoder is being built (encoding/json's scheme).
func encoderOf(t reflect.Type) encoder {
	if e, ok := encoders.Load(t); ok {
		return e.(encoder)
	}
	var (
		wg   sync.WaitGroup
		real encoder
	)
	wg.Add(1)
	if e, loaded := encoders.LoadOrStore(t, encoder(func(r *Runtime, rv reflect.Value) (value.Value, error) {
		wg.Wait()
		return real(r, rv)
	})); loaded {
		return e.(encoder)
	}
	real = buildEncoder(t)
	wg.Done()
	encoders.Store(t, real)
	return real
}

func buildEncoder(t reflect.Type) encoder {
	switch t {
	case timeType:
		return func(r *Runtime, rv reflect.Value) (value.Value, error) {
			return r.newDateRaw(rv.Interface().(time.Time))
		}
	case valueType:
		return func(r *Runtime, rv reflect.Value) (value.Value, error) { return r.toRaw(rv.Interface()) }
	}
	if t.Implements(errorType) {
		return func(r *Runtime, rv reflect.Value) (value.Value, error) { return r.toRaw(rv.Interface()) }
	}
	switch t.Kind() {
	case reflect.Interface:
		return func(r *Runtime, rv reflect.Value) (value.Value, error) {
			if rv.IsNil() {
				return value.Null, nil
			}
			return r.toRaw(rv.Elem().Interface())
		}
	case reflect.Pointer:
		if t == bigType {
			return func(r *Runtime, rv reflect.Value) (value.Value, error) { return r.toRaw(rv.Interface()) }
		}
		elem := encoderOf(t.Elem())
		return func(r *Runtime, rv reflect.Value) (value.Value, error) {
			if rv.IsNil() {
				return value.Null, nil
			}
			return elem(r, rv.Elem())
		}
	case reflect.String:
		return func(r *Runtime, rv reflect.Value) (value.Value, error) { return r.str(rv.String()) }
	case reflect.Bool:
		return func(_ *Runtime, rv reflect.Value) (value.Value, error) { return value.Bool(rv.Bool()), nil }
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return func(_ *Runtime, rv reflect.Value) (value.Value, error) { return value.Number(float64(rv.Int())), nil }
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return func(_ *Runtime, rv reflect.Value) (value.Value, error) { return value.Number(float64(rv.Uint())), nil }
	case reflect.Float32, reflect.Float64:
		return func(_ *Runtime, rv reflect.Value) (value.Value, error) { return value.Number(rv.Float()), nil }
	case reflect.Slice, reflect.Array:
		elem := encoderOf(t.Elem())
		isSlice := t.Kind() == reflect.Slice
		return func(r *Runtime, rv reflect.Value) (value.Value, error) {
			if isSlice && rv.IsNil() {
				return value.Null, nil
			}
			items := make([]value.Value, rv.Len())
			for i := range items {
				var err error
				if items[i], err = elem(r, rv.Index(i)); err != nil {
					return value.Undefined, err
				}
			}
			return r.vm.NewArrayFromValues(items)
		}
	case reflect.Map:
		elem := encoderOf(t.Elem())
		strKey := t.Key().Kind() == reflect.String
		return func(r *Runtime, rv reflect.Value) (value.Value, error) {
			if rv.IsNil() {
				return value.Null, nil
			}
			o, err := r.vm.NewObject()
			if err != nil {
				return value.Undefined, err
			}
			it := rv.MapRange()
			for it.Next() {
				var k string
				if strKey {
					k = it.Key().String()
				} else {
					k = fmt.Sprint(it.Key().Interface())
				}
				ev, err := elem(r, it.Value())
				if err := r.defineRaw(o, k, ev, err); err != nil {
					return value.Undefined, err
				}
			}
			return o, nil
		}
	case reflect.Struct:
		type field struct {
			jsField
			enc encoder
		}
		var fields []field
		for _, f := range jsFields(t) {
			fields = append(fields, field{f, encoderOf(t.FieldByIndex(f.index).Type)})
		}
		return func(r *Runtime, rv reflect.Value) (value.Value, error) {
			o, err := r.vm.NewObject()
			if err != nil {
				return value.Undefined, err
			}
			for _, f := range fields {
				fv := rv.FieldByIndex(f.index)
				if f.omitEmpty && fv.IsZero() {
					continue
				}
				ev, err := f.enc(r, fv)
				if err := r.defineRaw(o, f.name, ev, err); err != nil {
					return value.Undefined, err
				}
			}
			return o, nil
		}
	case reflect.Func:
		return func(r *Runtime, rv reflect.Value) (value.Value, error) {
			if rv.IsNil() {
				return value.Null, nil
			}
			return r.newFunctionRaw("", r.goFunc(rv))
		}
	}
	return func(_ *Runtime, rv reflect.Value) (value.Value, error) {
		return value.Undefined, &EngineError{fmt.Errorf("ToValue: unsupported Go type %s", rv.Type())}
	}
}

// defineRaw is CreateDataProperty of an encoded value: a converted object never runs an inherited
// setter.
func (r *Runtime) defineRaw(o value.Value, k string, v value.Value, err error) error {
	if err != nil {
		return err
	}
	return r.vm.CreateDataProperty(o, k, v)
}

func (r *Runtime) newDateRaw(t time.Time) (value.Value, error) {
	return r.vm.NewDate(float64(t.UnixMilli()))
}

// NewDate returns a JS Date for t (millisecond precision). It returns ErrOutOfMemory on a full arena.
func (r *Runtime) NewDate(t time.Time) (Value, error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	return r.alloc(func() (Value, error) { return r.wrapErr(r.newDateRaw(t)) })
}

// jsField is one exported struct field as JS sees it.
type jsField struct {
	name      string
	index     []int
	omitEmpty bool
}

// jsFields lists t's exported fields, embedded structs' promoted ones included, named by their `js`
// tag (`js:"name,omitempty"`, `js:"-"` to skip) or else their Go name.
func jsFields(t reflect.Type) []jsField {
	var out []jsField
	for _, f := range reflect.VisibleFields(t) {
		if !f.IsExported() || f.Anonymous && f.Type.Kind() == reflect.Struct {
			continue
		}
		name, opts, _ := strings.Cut(f.Tag.Get("js"), ",")
		if name == "-" {
			continue
		}
		if name == "" {
			name = f.Name
		}
		out = append(out, jsField{name: name, index: f.Index, omitEmpty: opts == "omitempty"})
	}
	return out
}

// goFunc adapts an arbitrary Go func by reflection (the Fn* constructors avoid it): each argument is
// decoded with the parameter type's cached decoder, and the results map back as one value,
// (value, error) or (error); a non-nil error throws.
func (r *Runtime) goFunc(fn reflect.Value) Func {
	t := fn.Type()
	n := t.NumIn()
	if t.IsVariadic() {
		n--
	}
	decs := make([]decoder, t.NumIn())
	for i := range decs {
		pt := t.In(i)
		if t.IsVariadic() && i == t.NumIn()-1 {
			pt = pt.Elem()
		}
		decs[i] = decoderOf(pt)
	}
	errLast := t.NumOut() > 0 && t.Out(t.NumOut()-1) == errorType
	return func(call FunctionCall) (Value, error) {
		r.vm.HoldCollection()
		defer r.vm.ReleaseCollection()
		args := make([]reflect.Value, 0, max(n, len(call.Arguments)))
		for i := 0; i < n; i++ {
			p := reflect.New(t.In(i)).Elem()
			if err := decs[i](r, rawArg(call.Arguments, i), p, argPath(i)); err != nil {
				return Value{}, r.ThrowTypeError("%v", err)
			}
			args = append(args, p)
		}
		if t.IsVariadic() {
			et := t.In(n).Elem()
			for i := n; i < len(call.Arguments); i++ {
				p := reflect.New(et).Elem()
				if err := decs[n](r, call.Arguments[i].val(), p, argPath(i)); err != nil {
					return Value{}, r.ThrowTypeError("%v", err)
				}
				args = append(args, p)
			}
		}
		out := fn.Call(args)
		if k := len(out); errLast {
			if e := out[k-1]; !e.IsNil() {
				return Value{}, e.Interface().(error)
			}
			out = out[:k-1]
		}
		if len(out) == 0 {
			return Value{r: r, v: value.Undefined}, nil
		}
		return r.wrapErr(r.toRaw(out[0].Interface()))
	}
}

func rawArg(args []Value, i int) value.Value {
	if i < len(args) && args[i].r != nil {
		return args[i].val()
	}
	return value.Undefined
}

// ── JS → Go ─────────────────────────────────────────────────────────────────────────────────────

// ErrExport is wrapped by ExportTo's errors.
var ErrExport = errors.New("js: cannot export")

// view is a transient, unpinned Value over a raw one, for the Value methods; valid while collection
// is held.
func (r *Runtime) view(raw value.Value) Value {
	if raw.IsSmi() {
		raw = raw.SmiToNumber()
	}
	return Value{r: r, v: raw}
}

// DateValue is V8's Date::ValueOf: the Date v's time value, NaN for an invalid date. ok is false for
// anything else.
func (v Value) DateValue() (ms float64, ok bool) {
	if v.r == nil || v.r.faultErr != nil {
		return 0, false
	}
	return v.r.dateMs(v.val())
}

// dateMs reports a Date's time value (NaN for an invalid date).
func (r *Runtime) dateMs(raw value.Value) (float64, bool) {
	if !raw.IsObjectLike() {
		return 0, false
	}
	return r.vm.DateValue(raw)
}

func (r *Runtime) getRaw(o value.Value, k string) (value.Value, error) {
	v, err := r.vm.GetProperty(o, k)
	if err != nil {
		return value.Undefined, r.convertErr(err)
	}
	return v, nil
}

// exportDeep is Export for an object: an array → []any, a Date → time.Time, a function → nil, any
// other object → map[string]any of its own enumerable string-keyed properties. seen keeps a cycle a
// cycle: an object met again exports as the same map or slice.
func (r *Runtime) exportDeep(raw value.Value, seen map[uint64]any) any {
	v := r.view(raw)
	if !v.IsObject() {
		return v.Export()
	}
	if v.IsFunction() {
		return nil
	}
	if ms, ok := r.dateMs(raw); ok {
		if math.IsNaN(ms) {
			return time.Time{}
		}
		return time.UnixMilli(int64(ms))
	}
	id := raw.Payload
	if got, ok := seen[id]; ok {
		return got
	}
	if v.IsArray() {
		ln, _ := r.getRaw(raw, "length")
		out := make([]any, int(r.vm.ToNumber(ln)))
		seen[id] = out
		for i := range out {
			e, _ := r.getRaw(raw, strconv.Itoa(i))
			out[i] = r.exportDeep(e, seen)
		}
		return out
	}
	out := map[string]any{}
	seen[id] = out
	keys, _ := r.vm.ObjectKeys(raw)
	for _, k := range keys {
		e, _ := r.getRaw(raw, k)
		out[k] = r.exportDeep(e, seen)
	}
	return out
}

func (v Value) exportDeep() any {
	v.r.vm.HoldCollection()
	defer v.r.vm.ReleaseCollection()
	return v.r.exportDeep(v.val(), map[uint64]any{})
}

// decoder converts a raw JS value into dst (settable, of the decoder's type).
type decoder func(r *Runtime, raw value.Value, dst reflect.Value, path string) error

var decoders sync.Map // reflect.Type → decoder

// decoderOf returns t's cached decoder (see encoderOf).
func decoderOf(t reflect.Type) decoder {
	if d, ok := decoders.Load(t); ok {
		return d.(decoder)
	}
	var (
		wg   sync.WaitGroup
		real decoder
	)
	wg.Add(1)
	if d, loaded := decoders.LoadOrStore(t, decoder(func(r *Runtime, raw value.Value, dst reflect.Value, path string) error {
		wg.Wait()
		return real(r, raw, dst, path)
	})); loaded {
		return d.(decoder)
	}
	real = buildDecoder(t)
	wg.Done()
	decoders.Store(t, real)
	return real
}

func exportErr(r *Runtime, raw value.Value, path, want string) error {
	return fmt.Errorf("%w: %s: %s is not %s", ErrExport, path, r.view(raw).TypeOf(), want)
}

func buildDecoder(t reflect.Type) decoder {
	switch t {
	case valueType:
		return func(r *Runtime, raw value.Value, dst reflect.Value, _ string) error {
			v, err := r.wrap(raw)
			if err != nil {
				return err
			}
			dst.Set(reflect.ValueOf(v))
			return nil
		}
	case timeType:
		return func(r *Runtime, raw value.Value, dst reflect.Value, path string) error {
			ms, ok := r.dateMs(raw)
			if !ok {
				return exportErr(r, raw, path, "a Date")
			}
			if math.IsNaN(ms) {
				dst.Set(reflect.ValueOf(time.Time{}))
			} else {
				dst.Set(reflect.ValueOf(time.UnixMilli(int64(ms))))
			}
			return nil
		}
	case bigType:
		return func(r *Runtime, raw value.Value, dst reflect.Value, path string) error {
			v := r.view(raw)
			if !v.IsBigInt() {
				return exportErr(r, raw, path, "a BigInt")
			}
			dst.Set(reflect.ValueOf(v.ToBigInt()))
			return nil
		}
	}
	switch t.Kind() {
	case reflect.Interface:
		if t.NumMethod() != 0 {
			return func(_ *Runtime, _ value.Value, _ reflect.Value, path string) error {
				return fmt.Errorf("%w: %s: interface %s", ErrExport, path, t)
			}
		}
		return func(r *Runtime, raw value.Value, dst reflect.Value, _ string) error {
			if x := r.exportDeep(raw, map[uint64]any{}); x != nil {
				dst.Set(reflect.ValueOf(x))
			} else {
				dst.SetZero()
			}
			return nil
		}
	case reflect.Pointer:
		elem := decoderOf(t.Elem())
		return func(r *Runtime, raw value.Value, dst reflect.Value, path string) error {
			if raw.Kind == value.KindUndefined || raw.Kind == value.KindNull {
				dst.SetZero()
				return nil
			}
			if dst.IsNil() {
				dst.Set(reflect.New(t.Elem()))
			}
			return elem(r, raw, dst.Elem(), path)
		}
	case reflect.String:
		return func(r *Runtime, raw value.Value, dst reflect.Value, _ string) error {
			dst.SetString(r.view(raw).String())
			return nil
		}
	case reflect.Bool:
		return func(r *Runtime, raw value.Value, dst reflect.Value, _ string) error {
			dst.SetBool(r.view(raw).ToBoolean())
			return nil
		}
	case reflect.Float32, reflect.Float64:
		return func(r *Runtime, raw value.Value, dst reflect.Value, _ string) error {
			dst.SetFloat(r.vm.ToNumber(raw))
			return nil
		}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return func(r *Runtime, raw value.Value, dst reflect.Value, path string) error {
			f := r.vm.ToNumber(raw)
			if f != math.Trunc(f) || math.IsInf(f, 0) || dst.OverflowInt(int64(f)) {
				return exportErr(r, raw, path, "an integer in range for "+t.String())
			}
			dst.SetInt(int64(f))
			return nil
		}
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return func(r *Runtime, raw value.Value, dst reflect.Value, path string) error {
			f := r.vm.ToNumber(raw)
			if f != math.Trunc(f) || f < 0 || math.IsInf(f, 0) || dst.OverflowUint(uint64(f)) {
				return exportErr(r, raw, path, "an unsigned integer in range for "+t.String())
			}
			dst.SetUint(uint64(f))
			return nil
		}
	case reflect.Slice, reflect.Array:
		elem := decoderOf(t.Elem())
		isSlice := t.Kind() == reflect.Slice
		return func(r *Runtime, raw value.Value, dst reflect.Value, path string) error {
			if isSlice && (raw.Kind == value.KindUndefined || raw.Kind == value.KindNull) {
				dst.SetZero()
				return nil
			}
			if !raw.IsObjectLike() {
				return exportErr(r, raw, path, "an array")
			}
			ln, err := r.getRaw(raw, "length")
			if err != nil {
				return err
			}
			n := int(r.vm.ToNumber(ln))
			if isSlice {
				dst.Set(reflect.MakeSlice(t, n, n))
			} else if n > t.Len() {
				n = t.Len()
			}
			for i := 0; i < n; i++ {
				e, err := r.getRaw(raw, strconv.Itoa(i))
				if err != nil {
					return err
				}
				if err := elem(r, e, dst.Index(i), path+"["+strconv.Itoa(i)+"]"); err != nil {
					return err
				}
			}
			return nil
		}
	case reflect.Map:
		if t.Key().Kind() != reflect.String {
			return func(_ *Runtime, _ value.Value, _ reflect.Value, path string) error {
				return fmt.Errorf("%w: %s: map key type %s (want a string kind)", ErrExport, path, t.Key())
			}
		}
		elem := decoderOf(t.Elem())
		return func(r *Runtime, raw value.Value, dst reflect.Value, path string) error {
			if raw.Kind == value.KindUndefined || raw.Kind == value.KindNull {
				dst.SetZero()
				return nil
			}
			if !raw.IsObjectLike() {
				return exportErr(r, raw, path, "an object")
			}
			keys, err := r.vm.ObjectKeys(raw)
			if err != nil {
				return r.convertErr(err)
			}
			m := reflect.MakeMapWithSize(t, len(keys))
			for _, k := range keys {
				e, err := r.getRaw(raw, k)
				if err != nil {
					return err
				}
				ev := reflect.New(t.Elem()).Elem()
				if err := elem(r, e, ev, path+"."+k); err != nil {
					return err
				}
				m.SetMapIndex(reflect.ValueOf(k).Convert(t.Key()), ev)
			}
			dst.Set(m)
			return nil
		}
	case reflect.Struct:
		type field struct {
			jsField
			dec decoder
		}
		var fields []field
		for _, f := range jsFields(t) {
			fields = append(fields, field{f, decoderOf(t.FieldByIndex(f.index).Type)})
		}
		return func(r *Runtime, raw value.Value, dst reflect.Value, path string) error {
			if !raw.IsObjectLike() {
				return exportErr(r, raw, path, "an object")
			}
			for _, f := range fields {
				if ok, err := r.vm.HasProperty(raw, f.name); err != nil {
					return r.convertErr(err)
				} else if !ok {
					continue // an absent property leaves the field alone
				}
				e, err := r.getRaw(raw, f.name)
				if err != nil {
					return err
				}
				if err := f.dec(r, e, dst.FieldByIndex(f.index), path+"."+f.name); err != nil {
					return err
				}
			}
			return nil
		}
	case reflect.Func:
		if t.NumOut() == 0 || t.Out(t.NumOut()-1) != errorType {
			return func(_ *Runtime, _ value.Value, _ reflect.Value, path string) error {
				return fmt.Errorf("%w: %s: func type %s has no error result to report a failed call", ErrExport, path, t)
			}
		}
		return func(r *Runtime, raw value.Value, dst reflect.Value, path string) error {
			if raw.Kind == value.KindUndefined || raw.Kind == value.KindNull {
				dst.SetZero()
				return nil
			}
			if !raw.IsFunction() {
				return exportErr(r, raw, path, "a function")
			}
			fn, err := r.wrap(raw)
			if err != nil {
				return err
			}
			dst.Set(r.jsFunc(fn, t))
			return nil
		}
	}
	return func(_ *Runtime, _ value.Value, _ reflect.Value, path string) error {
		return fmt.Errorf("%w: %s: unsupported Go type %s", ErrExport, path, t)
	}
}

// ExportTo converts v into the Go value target points at, by the target's type: a Value (as is), any
// (Export), a string, bool or number kind (JS ToString / ToBoolean / ToNumber; an integer kind must
// receive an integral number in range), *big.Int, time.Time (from a Date), a slice or array (from an
// array-like), a map with string keys (from an object's own enumerable properties), a struct (each
// field from the property its `js` tag or Go name names; an absent property leaves the field alone),
// a pointer (allocated as needed), or a func type (a Go func that calls the JS function and converts
// its result; the func type must end in an error result, which reports a failed call). Errors wrap ErrExport and say where in the value the conversion failed. ExportAs is
// the generic form.
func (r *Runtime) ExportTo(v Value, target any) error {
	if r.faultErr != nil {
		return r.faultErr
	}
	rv := reflect.ValueOf(target)
	if rv.Kind() != reflect.Pointer || rv.IsNil() {
		return fmt.Errorf("%w: target must be a non-nil pointer, got %T", ErrExport, target)
	}
	raw, err := r.raw(v)
	if err != nil {
		return err
	}
	r.vm.HoldCollection()
	defer r.vm.ReleaseCollection()
	return decoderOf(rv.Type().Elem())(r, raw, rv.Elem(), "value")
}

// jsFunc builds a Go func of type t that calls fn with its arguments (ToValue) and converts the result
// into t's first result (ExportTo). t's last result is an error: a JS throw or a failed conversion
// is returned there.
func (r *Runtime) jsFunc(fn Value, t reflect.Type) reflect.Value {
	nval := t.NumOut() - 1
	var dec decoder
	if nval > 0 {
		dec = decoderOf(t.Out(0))
	}
	return reflect.MakeFunc(t, func(in []reflect.Value) []reflect.Value {
		args := make([]reflect.Value, 0, len(in))
		for i, a := range in {
			if t.IsVariadic() && i == len(in)-1 {
				for j := 0; j < a.Len(); j++ {
					args = append(args, a.Index(j))
				}
				continue
			}
			args = append(args, a)
		}
		res, err := r.callGo(fn, args)
		out := make([]reflect.Value, t.NumOut())
		for i := range out {
			out[i] = reflect.New(t.Out(i)).Elem()
		}
		if err == nil && dec != nil {
			r.vm.HoldCollection()
			err = dec(r, res.val(), out[0], "result")
			r.vm.ReleaseCollection()
		}
		if err != nil {
			out[len(out)-1] = reflect.ValueOf(&err).Elem()
		}
		return out
	})
}

// ── generics: typed entry points that skip reflection where the type allows ──────────────────────

// ExportAs is ExportTo returning the value: n, err := js.ExportAs[int](r, v). A Value, string,
// bool, float64 or int target converts with no reflection at all; other types use their cached plan.
func ExportAs[T any](r *Runtime, v Value) (T, error) {
	raw, err := r.raw(v)
	if err != nil {
		var zero T
		return zero, err
	}
	r.vm.HoldCollection()
	defer r.vm.ReleaseCollection()
	return decodeAs[T](r, raw, "value")
}

// decodeAs converts a raw value to T; the caller holds collection.
func decodeAs[T any](r *Runtime, raw value.Value, path string) (T, error) {
	var out T
	switch p := any(&out).(type) {
	case *Value:
		var err error
		*p, err = r.wrap(raw)
		return out, err
	case *string:
		*p = r.view(raw).String()
		return out, nil
	case *bool:
		*p = r.view(raw).ToBoolean()
		return out, nil
	case *float64:
		*p = r.vm.ToNumber(raw)
		return out, nil
	case *int:
		f := r.vm.ToNumber(raw)
		if f != math.Trunc(f) || math.IsInf(f, 0) || f < math.MinInt64 || f >= math.MaxInt64 {
			return out, exportErr(r, raw, path, "an integer in range for int")
		}
		*p = int(f)
		return out, nil
	}
	return decodeReflected[T](r, raw, path)
}

// decodeReflected is decodeAs through T's cached plan, apart so that decodeAs's own result does not
// escape for the types it converts without one.
func decodeReflected[T any](r *Runtime, raw value.Value, path string) (T, error) {
	var out T
	err := decoderOf(reflect.TypeFor[T]())(r, raw, reflect.ValueOf(&out).Elem(), path)
	return out, err
}

// encodeAs converts x to a raw value, skipping reflection for the common result types; the caller
// holds collection.
func encodeAs[T any](r *Runtime, x T) (value.Value, error) {
	switch v := any(x).(type) {
	case float64:
		return value.Number(v), nil
	case int:
		return value.Number(float64(v)), nil
	case bool:
		return value.Bool(v), nil
	case string:
		return r.str(v)
	case Value:
		return r.raw(v)
	}
	return r.toRaw(x)
}

// encoded is a typed host function's result: an encoding failure is the engine fault it is.
func (r *Runtime) encoded(v value.Value, err error) (value.Value, error) {
	if err != nil {
		return value.Undefined, r.toThrow(r.convertErr(err))
	}
	return v, nil
}

// CallAs calls fn with args (each converted by ToValue) and converts the result to R:
// n, err := js.CallAs[int](r, add, 2, 3).
func CallAs[R any](r *Runtime, fn Value, args ...any) (R, error) {
	rargs := make([]reflect.Value, len(args))
	for i, a := range args {
		rargs[i] = reflect.ValueOf(&a).Elem()
	}
	res, err := r.callGo(fn, rargs)
	if err != nil {
		var zero R
		return zero, err
	}
	return ExportAs[R](r, res)
}

// HostFunction is a typed Go function ready to expose to JS, made by Fn0..Fn3 or Fn1E..Fn3E:
// r.Set("add", js.Fn2(func(a, b int) int { return a + b })). Unlike a func passed to ToValue
// directly, it is called with no reflection: each argument converts straight to its parameter type
// (a string, bool, float64 or int with no reflection at all) and the result straight back. An
// argument that does not convert throws a TypeError; an error result throws it as a JS Error.
type HostFunction interface {
	hostFunc(r *Runtime) jsruntime.HostFunc
}

type (
	fn0[R any]           func() R
	fn1[A, R any]        func(A) R
	fn2[A, B, R any]     func(A, B) R
	fn3[A, B, C, R any]  func(A, B, C) R
	fn1e[A, R any]       func(A) (R, error)
	fn2e[A, B, R any]    func(A, B) (R, error)
	fn3e[A, B, C, R any] func(A, B, C) (R, error)
)

// Fn0 exposes f as a JS function of no arguments (see HostFunction).
func Fn0[R any](f func() R) HostFunction { return fn0[R](f) }

// Fn1 exposes f as a JS function of one argument (see HostFunction).
func Fn1[A, R any](f func(A) R) HostFunction { return fn1[A, R](f) }

// Fn2 exposes f as a JS function of two arguments (see HostFunction).
func Fn2[A, B, R any](f func(A, B) R) HostFunction { return fn2[A, B, R](f) }

// Fn3 exposes f as a JS function of three arguments (see HostFunction).
func Fn3[A, B, C, R any](f func(A, B, C) R) HostFunction { return fn3[A, B, C, R](f) }

// Fn1E is Fn1 for a function that can fail: a non-nil error throws.
func Fn1E[A, R any](f func(A) (R, error)) HostFunction { return fn1e[A, R](f) }

// Fn2E is Fn2 for a function that can fail: a non-nil error throws.
func Fn2E[A, B, R any](f func(A, B) (R, error)) HostFunction { return fn2e[A, B, R](f) }

// Fn3E is Fn3 for a function that can fail: a non-nil error throws.
func Fn3E[A, B, C, R any](f func(A, B, C) (R, error)) HostFunction { return fn3e[A, B, C, R](f) }

// argAs decodes argument i (undefined when absent) as T, or returns the TypeError to throw.
func argAs[T any](r *Runtime, args []value.Value, i int) (T, error) {
	raw := value.Undefined
	if i < len(args) {
		raw = args[i]
	}
	v, err := decodeAs[T](r, raw, argPath(i))
	if err != nil {
		return v, r.toThrow(r.ThrowTypeError("%v", err))
	}
	return v, nil
}

// typed runs a typed host function's body with the facade's host-call bookkeeping: the depth count
// (jobs drain only at the outermost level), a collection hold over the raw arguments, and a panic
// turned into a throw.
func (r *Runtime) typed(body func() (value.Value, error)) (res value.Value, err error) {
	depth, frames := r.depth, len(r.bodies)
	r.depth++
	r.vm.HoldCollection()
	r.bodies = append(r.bodies, goCode)
	// A body that does not return, panicking, has the deferred call end it and recover.
	ended := false
	defer func() {
		if !ended {
			r.endTyped(depth, frames)
			if p := recover(); p != nil {
				res, err = value.Undefined, r.fromPanic(p)
			}
		}
	}()
	res, err = body()
	ended = true
	r.endTyped(depth, frames)
	return res, err
}

func (r *Runtime) endTyped(depth, frames int) {
	r.bodies = r.bodies[:frames]
	r.vm.ReleaseCollection()
	r.depth = depth
}

func (r *Runtime) result(err error, out value.Value) (value.Value, error) {
	if err != nil {
		return value.Undefined, r.toThrow(err)
	}
	return out, nil
}

func (f fn0[R]) hostFunc(r *Runtime) jsruntime.HostFunc {
	return func(_ *jsruntime.VM, _ value.Value, _ []value.Value) (value.Value, error) {
		return r.typed(func() (value.Value, error) { return r.encoded(encodeAs(r, f())) })
	}
}

func (f fn1[A, R]) hostFunc(r *Runtime) jsruntime.HostFunc {
	return func(_ *jsruntime.VM, _ value.Value, args []value.Value) (value.Value, error) {
		return r.typed(func() (value.Value, error) {
			a, err := argAs[A](r, args, 0)
			if err != nil {
				return value.Undefined, err
			}
			return r.encoded(encodeAs(r, f(a)))
		})
	}
}

func (f fn2[A, B, R]) hostFunc(r *Runtime) jsruntime.HostFunc {
	return func(_ *jsruntime.VM, _ value.Value, args []value.Value) (value.Value, error) {
		return r.typed(func() (value.Value, error) {
			a, err := argAs[A](r, args, 0)
			if err != nil {
				return value.Undefined, err
			}
			b, err := argAs[B](r, args, 1)
			if err != nil {
				return value.Undefined, err
			}
			return r.encoded(encodeAs(r, f(a, b)))
		})
	}
}

func (f fn3[A, B, C, R]) hostFunc(r *Runtime) jsruntime.HostFunc {
	return func(_ *jsruntime.VM, _ value.Value, args []value.Value) (value.Value, error) {
		return r.typed(func() (value.Value, error) {
			a, err := argAs[A](r, args, 0)
			if err != nil {
				return value.Undefined, err
			}
			b, err := argAs[B](r, args, 1)
			if err != nil {
				return value.Undefined, err
			}
			c, err := argAs[C](r, args, 2)
			if err != nil {
				return value.Undefined, err
			}
			return r.encoded(encodeAs(r, f(a, b, c)))
		})
	}
}

func (f fn1e[A, R]) hostFunc(r *Runtime) jsruntime.HostFunc {
	return func(_ *jsruntime.VM, _ value.Value, args []value.Value) (value.Value, error) {
		return r.typed(func() (value.Value, error) {
			a, err := argAs[A](r, args, 0)
			if err != nil {
				return value.Undefined, err
			}
			out, ferr := f(a)
			if ferr != nil {
				return r.result(ferr, value.Undefined)
			}
			return r.encoded(encodeAs(r, out))
		})
	}
}

func (f fn2e[A, B, R]) hostFunc(r *Runtime) jsruntime.HostFunc {
	return func(_ *jsruntime.VM, _ value.Value, args []value.Value) (value.Value, error) {
		return r.typed(func() (value.Value, error) {
			a, err := argAs[A](r, args, 0)
			if err != nil {
				return value.Undefined, err
			}
			b, err := argAs[B](r, args, 1)
			if err != nil {
				return value.Undefined, err
			}
			out, ferr := f(a, b)
			if ferr != nil {
				return r.result(ferr, value.Undefined)
			}
			return r.encoded(encodeAs(r, out))
		})
	}
}

func (f fn3e[A, B, C, R]) hostFunc(r *Runtime) jsruntime.HostFunc {
	return func(_ *jsruntime.VM, _ value.Value, args []value.Value) (value.Value, error) {
		return r.typed(func() (value.Value, error) {
			a, err := argAs[A](r, args, 0)
			if err != nil {
				return value.Undefined, err
			}
			b, err := argAs[B](r, args, 1)
			if err != nil {
				return value.Undefined, err
			}
			c, err := argAs[C](r, args, 2)
			if err != nil {
				return value.Undefined, err
			}
			out, ferr := f(a, b, c)
			if ferr != nil {
				return r.result(ferr, value.Undefined)
			}
			return r.encoded(encodeAs(r, out))
		})
	}
}

// callGo calls fn with Go arguments, each converted by ToValue.
func (r *Runtime) callGo(fn Value, args []reflect.Value) (Value, error) {
	vals := make([]Value, len(args))
	for i, a := range args {
		v, err := r.ToValue(a.Interface())
		if err != nil {
			return Value{}, err
		}
		vals[i] = v
	}
	return r.Call(fn, Value{r: r, v: value.Undefined}, vals...)
}

var argPaths = [...]string{"argument 0", "argument 1", "argument 2", "argument 3", "argument 4", "argument 5", "argument 6", "argument 7"}

// argPath names argument i in a conversion error without allocating for the usual few.
func argPath(i int) string {
	if i < len(argPaths) {
		return argPaths[i]
	}
	return "argument " + strconv.Itoa(i)
}
