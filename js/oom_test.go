package js

import (
	"errors"
	"math/big"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestErrOutOfMemory(t *testing.T) {
	r := newRT(t, WithMemoryLimit(8<<20))
	_, err := r.RunString(`const keep = []; for (;;) keep.push(new Array(1000).fill(1))`)
	if !errors.Is(err, ErrOutOfMemory) {
		t.Fatalf("err = %v, want ErrOutOfMemory", err)
	}
	v, err := r.RunString(`1 + 1`)
	if err != nil || v.tInt(t) != 2 {
		t.Fatalf("runtime unusable after OOM: %v %v", v, err)
	}
}

// fill pins Go-held values until the arena refuses even a one-character string and an empty object.
func fill(t *testing.T, r *Runtime, keep *[]Value) {
	t.Helper()
	for n := 1 << 20; n >= 1; n /= 2 {
		s := strings.Repeat("x", n)
		for {
			v, err := r.ToValue(s)
			if err != nil {
				if !errors.Is(err, ErrOutOfMemory) {
					t.Fatalf("fill: %v", err)
				}
				break
			}
			*keep = append(*keep, v)
		}
	}
	for {
		v, err := r.NewObject()
		if err != nil {
			break
		}
		*keep = append(*keep, v)
	}
}

// expectOOM runs op on a full arena until it fails, at most a few times (an op may fit in what a
// collection freed), and fails t unless the failure is ErrOutOfMemory, or if op panics.
func expectOOM(t *testing.T, r *Runtime, keep *[]Value, name string, op func() (Value, error)) {
	t.Helper()
	for range 20 {
		fill(t, r, keep)
		var v Value
		var err error
		func() {
			defer func() {
				if p := recover(); p != nil {
					t.Fatalf("%s panicked: %v", name, p)
				}
			}()
			v, err = op()
		}()
		if err != nil {
			if !errors.Is(err, ErrOutOfMemory) {
				t.Fatalf("%s: err = %v, want ErrOutOfMemory", name, err)
			}
			var ee *EngineError
			if !errors.As(err, &ee) {
				t.Fatalf("%s: err = %T, want *EngineError", name, err)
			}
			return
		}
		*keep = append(*keep, v)
	}
	t.Fatalf("%s never failed on a full arena", name)
}

// Neither collection pacing nor the facade collects again after a futile collection, so a Runtime
// that filled its arena is not checked for recovery here.
func TestFacadeOOMNoPanic(t *testing.T) {
	r := newRT(t, WithMemoryLimit(8<<20))
	var keep []Value
	obj := must(t)(r.NewObject())
	proto := must(t)(r.NewObject())
	if err := obj.Set("self", obj); err != nil {
		t.Fatal(err)
	}
	selfKey := must(t)(r.ToValue("self"))
	objectCtor := must(t)(r.Get("Object"))
	keep = append(keep, obj, proto, selfKey, objectCtor)
	_, resolve, _, err := r.NewPromise()
	if err != nil {
		t.Fatal(err)
	}
	type rec struct {
		Name string
		Tags map[string]string
	}
	val := func(err error) (Value, error) { return Value{}, err }
	fn := func(FunctionCall) (Value, error) { return Value{}, nil }
	key := 0
	fresh := func() string { key++; return "key" + strconv.Itoa(key) + strings.Repeat("k", 64) }
	ops := []struct {
		name string
		op   func() (Value, error)
	}{
		{"NewObject", r.NewObject},
		{"NewArray", func() (Value, error) { return r.NewArray(obj, obj) }},
		{"ToValue(string)", func() (Value, error) { return r.ToValue(fresh()) }},
		{"ToValue(struct)", func() (Value, error) { return r.ToValue(rec{fresh(), map[string]string{"a": fresh()}}) }},
		{"ToValue(slice)", func() (Value, error) { return r.ToValue([]string{fresh(), fresh()}) }},
		{"ToValue(func)", func() (Value, error) { return r.ToValue(func(a int) int { return a }) }},
		{"ToValue(error)", func() (Value, error) { return r.ToValue(errors.New(fresh())) }},
		{"ToValue(big.Int)", func() (Value, error) { return r.ToValue(big.NewInt(int64(key))) }},
		{"NewArrayBuffer", func() (Value, error) { return r.NewArrayBuffer(make([]byte, 64)) }},
		{"NewFunction", func() (Value, error) { return r.NewFunction(fresh(), fn) }},
		{"NewConstructor", func() (Value, error) { return r.NewConstructor(fresh(), fn) }},
		{"NewHostObject", func() (Value, error) { return r.NewHostObject(proto, key) }},
		{"NewPromise", func() (Value, error) {
			p, _, _, err := r.NewPromise()
			return p, err
		}},
		{"NewError", func() (Value, error) { return r.NewError("Error", fresh()) }},
		{"NewTypeError", func() (Value, error) { return r.NewTypeError("%s", fresh()) }},
		{"NewGoError", func() (Value, error) { return r.NewGoError(errors.New(fresh())) }},
		{"NewBigInt", func() (Value, error) { return r.NewBigInt(big.NewInt(int64(key))) }},
		{"NewDate", func() (Value, error) { return r.NewDate(time.Now()) }},
		{"NewSymbol", func() (Value, error) { return r.NewSymbol(fresh()) }},
		{"Runtime.Set", func() (Value, error) { return val(r.Set(fresh(), fresh())) }},
		{"Value.Set", func() (Value, error) { return val(obj.Set(fresh(), fresh())) }},
		{"Value.SetKey", func() (Value, error) { return val(obj.SetKey(obj, fresh())) }},
		{"Value.Delete", func() (Value, error) { return val(obj.Delete(fresh())) }},
		{"Value.DefineDataProperty", func() (Value, error) { return val(obj.DefineDataProperty(fresh(), obj, true, true, true)) }},
		{"Value.Keys", func() (Value, error) {
			_, err := obj.Keys()
			return obj, err
		}},
		{"Runtime.Call", func() (Value, error) { return r.Call(objectCtor, Value{}) }},
		{"ThrowTypeError", func() (Value, error) {
			err := r.ThrowTypeError("%s", fresh())
			var ex *Exception
			if errors.As(err, &ex) {
				return ex.Value(), nil
			}
			return Value{}, err
		}},
	}
	for _, o := range ops {
		expectOOM(t, r, &keep, o.name, o.op)
	}
	expectOOM(t, r, &keep, "resolve", func() (Value, error) { return val(resolve(fresh())) })
	// Reading a value the arena already holds allocates nothing in it (a pin is a host root), so these
	// succeed on a full arena.
	for _, o := range []struct {
		name string
		op   func() (Value, error)
	}{
		{"GlobalObject", r.GlobalObject},
		{"Runtime.Get", func() (Value, error) { return r.Get("Object") }},
		{"Value.Get", func() (Value, error) { return obj.Get("self") }},
		{"Value.GetKey", func() (Value, error) { return obj.GetKey(selfKey) }},
		{"Value.Prototype", obj.Prototype},
		{"ExportAs[Value]", func() (Value, error) { return ExportAs[Value](r, obj) }},
		{"Symbol", func() (Value, error) { return r.Symbol("iterator") }},
		{"Symbol(no such)", func() (Value, error) { return r.Symbol("iterator" + strings.Repeat(" ", 64)) }},
	} {
		fill(t, r, &keep)
		if _, err := o.op(); err != nil {
			t.Fatalf("%s on a full arena: %v", o.name, err)
		}
	}

}

func TestHostFunctionOOMIsUncatchable(t *testing.T) {
	r := newRT(t, WithMemoryLimit(8<<20))
	var keep []Value
	if err := r.Set("hog", Func(func(FunctionCall) (Value, error) {
		for {
			v, err := r.ToValue(strings.Repeat("x", 1<<12))
			if err != nil {
				return Value{}, err
			}
			keep = append(keep, v)
		}
	})); err != nil {
		t.Fatal(err)
	}
	v, err := r.RunString(`let caught = "no"; try { hog() } catch (e) { caught = "yes" } caught`)
	if !errors.Is(err, ErrOutOfMemory) {
		t.Fatalf("got %v, %v; want ErrOutOfMemory", v, err)
	}
	var ex *Exception
	if errors.As(err, &ex) {
		t.Fatalf("OOM surfaced as a JS exception: %v", err)
	}
}

func TestNewArrayBufferOOM(t *testing.T) {
	r := newRT(t, WithMemoryLimit(8<<20))
	_, err := r.NewArrayBuffer(make([]byte, 16<<20))
	if !errors.Is(err, ErrOutOfMemory) {
		t.Fatalf("err = %v, want ErrOutOfMemory", err)
	}
	ab, err := r.NewArrayBuffer([]byte{1, 2, 3})
	if err != nil {
		t.Fatal(err)
	}
	if b, ok := r.Bytes(ab); !ok || len(b) != 3 || b[2] != 3 {
		t.Fatalf("bytes %v %v", b, ok)
	}
}

func TestFailedToValueDropsHostFuncs(t *testing.T) {
	r := newRT(t, WithMemoryLimit(8<<20))
	type pair struct {
		F func() int
		S string
	}
	before := r.vm.HostFuncCount()
	_, err := r.ToValue(pair{func() int { return 1 }, strings.Repeat("x", 16<<20)})
	if !errors.Is(err, ErrOutOfMemory) {
		t.Fatalf("err = %v, want ErrOutOfMemory", err)
	}
	if after := r.vm.HostFuncCount(); after != before {
		t.Fatalf("host-function table grew from %d to %d", before, after)
	}
	var keep []Value
	fill(t, r, &keep)
	before = r.vm.HostFuncCount()
	for range 20 {
		if _, err := r.NewFunction("f", func(FunctionCall) (Value, error) { return Value{}, nil }); err != nil {
			break
		}
		before++
		fill(t, r, &keep)
	}
	if after := r.vm.HostFuncCount(); after != before {
		t.Fatalf("a failed NewFunction kept its closure: %d entries, want %d", after, before)
	}
}

func TestValueReadersReturnThrows(t *testing.T) {
	r := newRT(t)
	v, err := r.RunString(`({ get bad() { throw new Error("boom") }, valueOf() { throw new Error("num") } })`)
	if err != nil {
		t.Fatal(err)
	}
	var ex *Exception
	if _, err := v.Get("bad"); !errors.As(err, &ex) {
		t.Fatalf("Get: %v, want *Exception", err)
	}
	if _, err := v.GetKey(must(t)(r.ToValue("bad"))); !errors.As(err, &ex) {
		t.Fatalf("GetKey: %v, want *Exception", err)
	}
	if _, err := v.ToNumber(); !errors.As(err, &ex) {
		t.Fatalf("ToNumber: %v, want *Exception", err)
	}
	if _, err := v.ToInteger(); !errors.As(err, &ex) {
		t.Fatalf("ToInteger: %v, want *Exception", err)
	}
}

func TestForeignValueIsAnError(t *testing.T) {
	r, other := newRT(t), newRT(t)
	foreign := must(t)(other.NewObject())
	if _, err := r.NewArray(foreign); !errors.Is(err, ErrForeignValue) {
		t.Fatalf("NewArray: %v", err)
	}
	if _, err := r.Call(foreign, Value{}); !errors.Is(err, ErrForeignValue) {
		t.Fatalf("Call: %v", err)
	}
	if _, err := r.ToValue(foreign); !errors.Is(err, ErrForeignValue) {
		t.Fatalf("ToValue: %v", err)
	}
	if err := must(t)(r.NewObject()).Set("x", foreign); !errors.Is(err, ErrForeignValue) {
		t.Fatalf("Set: %v", err)
	}
}

func TestExportFuncNeedsErrorResult(t *testing.T) {
	r := newRT(t)
	f := must(t)(r.RunString(`() => 1`))
	var bad func() int
	if err := r.ExportTo(f, &bad); !errors.Is(err, ErrExport) {
		t.Fatalf("func() int: %v, want ErrExport", err)
	}
	good, err := ExportAs[func() (int, error)](r, f)
	if err != nil {
		t.Fatal(err)
	}
	if n, err := good(); n != 1 || err != nil {
		t.Fatalf("got %v, %v", n, err)
	}
}
