package js

import (
	"errors"
	"testing"
)

// TestClosedRuntimeRefusesValues: an embedder that keeps Values past Close gets ErrClosed from every
// call that takes one, and the zero or "no" answer from those with no error result, instead of
// reading the arena Close released.
func TestClosedRuntimeRefusesValues(t *testing.T) {
	r, err := New()
	if err != nil {
		t.Fatal(err)
	}
	vals := must(t)(r.RunString(`
		globalThis.junk = [];
		for (let i = 0; i < 20000; i++) junk.push({ i, s: "item " + i });
		[function add(a, b) { return a + b }, { a: 1, s: "x".repeat(100) + junk.length }, "y".repeat(64) + junk.length,
		 new Map([[1, 2]]), [1, 2, 3], Symbol("s"), 10n ** 30n]`))
	get := func(i int64) Value {
		t.Helper()
		v, err := vals.GetIndex(i)
		if err != nil {
			t.Fatal(err)
		}
		return v.Keep()
	}
	fn, obj, str, m, arr, sym, big := get(0), get(1), get(2), get(3), get(4), get(5), get(6)
	g, err := r.NewGlobal(obj)
	if err != nil {
		t.Fatal(err)
	}
	prog, err := r.Compile("p.js", "1 + 1")
	if err != nil {
		t.Fatal(err)
	}
	q := must(t)(r.NewCallbackQueue())
	if err := r.QueueCallback(q, fn); err != nil {
		t.Fatal(err)
	}
	tmpl, err := r.NewFunctionTemplate("T", 0, func(FunctionCall) (Value, error) { return Value{}, nil })
	if err != nil {
		t.Fatal(err)
	}
	otmpl := r.NewObjectTemplate()
	mod, err := r.NewSourceModule("/m.js", "export const x = 1;")
	if err != nil {
		t.Fatal(err)
	}
	synth, err := r.NewSyntheticModule("s", []string{"y"}, func(*Module) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	ta := must(t)(r.RunString(`new Uint32Array(8)`)).Keep()
	view, ok := r.NewView(ta)
	if !ok {
		t.Fatal("no View")
	}
	r.Close()
	r.Close()

	closed := func(name string, err error) {
		t.Helper()
		if !errors.Is(err, ErrClosed) {
			t.Errorf("%s after Close: %v, want ErrClosed", name, err)
		}
	}
	_, err = fn.Call(Value{}, r.Number(1), r.Number(2))
	closed("Value.Call", err)
	_, err = r.Call(fn, Value{}, r.Number(1))
	closed("Runtime.Call", err)
	_, err = r.New(fn)
	closed("Runtime.New", err)
	_, err = obj.Get("a")
	closed("Get", err)
	closed("Set", obj.Set("a", 2))
	closed("Delete", obj.Delete("a"))
	_, err = obj.Has("a")
	closed("Has", err)
	_, err = obj.Keys()
	closed("Keys", err)
	_, _, _, err = obj.OwnDataProperty(str)
	closed("OwnDataProperty", err)
	_, err = arr.GetIndex(0)
	closed("GetIndex", err)
	closed("SetIndex", arr.SetIndex(0, r.Number(9)))
	_, err = arr.Length()
	closed("Length", err)
	_, err = m.MapGet(r.Number(1))
	closed("MapGet", err)
	closed("MapSet", m.MapSet(r.Number(1), str))
	_, err = m.Size()
	closed("Size", err)
	_, err = str.AppendString(nil)
	closed("AppendString", err)
	_, err = str.AppendUnits(nil)
	closed("AppendUnits", err)
	_, err = obj.ToNumber()
	closed("ToNumber", err)
	_, err = str.ToInt32()
	closed("ToInt32", err)
	_, err = r.RunString("1")
	closed("RunString", err)
	_, err = r.RunProgram(prog)
	closed("RunProgram", err)
	_, err = r.Get("junk")
	closed("Runtime.Get", err)
	closed("Runtime.Set", r.Set("x", 1))
	_, err = r.NewObject()
	closed("NewObject", err)
	_, err = r.String("s")
	closed("String", err)
	_, err = r.NewFunction("f", func(FunctionCall) (Value, error) { return Value{}, nil })
	closed("NewFunction", err)
	_, err = r.GlobalObject()
	closed("GlobalObject", err)
	closed("RunJobs", r.RunJobs())
	_, err = r.NewGlobal(obj)
	closed("NewGlobal", err)
	closed("QueueCallback", r.QueueCallback(q, fn))
	closed("QueueJob", r.QueueJob(fn))
	closed("QueueJobWith", r.QueueJobWith(fn, str))
	closed("RunCallbacks", r.RunCallbacks(q))
	_, _, _, err = r.CallbackAt(q, 0)
	closed("CallbackAt", err)
	closed("ClearFastPath", r.ClearFastPath(fn))
	_, err = tmpl.New(Value{})
	closed("FunctionTemplate.New", err)
	_, err = otmpl.NewInstance(Value{})
	closed("ObjectTemplate.NewInstance", err)
	closed("Instantiate", mod.Instantiate())
	_, err = mod.Evaluate()
	closed("Evaluate", err)
	closed("SetExport", synth.SetExport("y", str))
	_, err = r.LessThan(str, str)
	closed("LessThan", err)
	_, err = r.TransferArrayBuffer(ta)
	closed("TransferArrayBuffer", err)
	_, err = str.Reader()
	closed("Reader", err)
	_, err = r.BuildString(func(*StringBuilder) error { return nil })
	closed("BuildString", err)
	closed("ResolvePromise", r.ResolvePromise(obj, str))
	s := r.NewValueSerializer(nil)
	s.WriteHeader()
	closed("WriteValue", s.WriteValue(obj))
	_, err = r.NewValueDeserializer([]byte{0xff, 0x0f, 0x6f, 0x7b, 0x00}, nil).ReadValue()
	closed("ReadValue", err)
	if r.CallbacksQueued(q) || r.CallbackCount(q) != 0 {
		t.Error("callback queue read after Close")
	}
	if view.Bytes() != nil || view.Uint32(0) != 0 {
		t.Error("View read after Close")
	}
	if _, ok := r.NewView(ta); ok {
		t.Error("NewView after Close")
	}
	if _, ok := r.Bytes(ta); ok {
		t.Error("Bytes after Close")
	}
	if fs := obj.Fields(); fs.Len() != 0 {
		t.Error("Fields after Close")
	}

	if s := str.String(); s != "" {
		t.Errorf("String after Close: %q", s)
	}
	if s := sym.String(); s != "" {
		t.Errorf("symbol String after Close: %q", s)
	}
	if b := big.ToBigInt(); b != nil {
		t.Errorf("ToBigInt after Close: %v", b)
	}
	if x := obj.Export(); x != nil {
		t.Errorf("Export after Close: %v", x)
	}
	if str.StrictEquals(str) || obj.SameAs(obj) || str.ToBoolean() || arr.IsArray() || fn.TypeOf() != "" {
		t.Error("a predicate answered after Close")
	}
	if v := obj.Keep(); v.r != r {
		t.Error("Keep after Close lost its Runtime")
	}
	if _, ok := g.Value(); ok {
		t.Error("Global.Value after Close")
	}
	if r.MemoryUsed() != 0 || r.HeapSize() != 0 {
		t.Error("heap reported after Close")
	}
}
