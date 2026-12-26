package js

import (
	"errors"
	"strconv"
	"testing"
)

func TestHandleScopeNoGoAlloc(t *testing.T) {
	r, err := New()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	fn := func() error { return nil }
	if n := testing.AllocsPerRun(100, func() { r.HandleScope(fn) }); n != 0 {
		t.Fatalf("HandleScope allocated %v times, want 0", n)
	}
	var ex *Exception
	err = r.HandleScope(func() error {
		_, err := r.RunString(`throw new Error("x")`)
		return err
	})
	if !errors.As(err, &ex) {
		t.Fatalf("HandleScope lost the exception: %v", err)
	}
}

func TestStringReadsShareShortStrings(t *testing.T) {
	r, err := New()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	short, _ := r.ToValue("data")
	long, _ := r.ToValue("a string that is longer than thirty-two bytes")
	if short.String() != "data" || long.String() != "a string that is longer than thirty-two bytes" {
		t.Fatal("wrong content")
	}
	var got string
	if n := testing.AllocsPerRun(100, func() { got = short.String() }); n != 0 || got != "data" {
		t.Fatalf("short String allocated %v times, want 0 (%q)", n, got)
	}
	other, _ := r.ToValue("date")
	for range 3 {
		if short.String() != "data" || other.String() != "date" {
			t.Fatal("interned content crossed")
		}
	}
	cons, _ := r.RunString(`"da" + "ta"`)
	if cons.String() != "data" {
		t.Fatalf("rope: %q", cons.String())
	}
}

func TestStringValueAndAppendString(t *testing.T) {
	r, err := New()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	const long = "a string that is longer than thirty-two bytes"
	v, err := r.String(long)
	if err != nil || !v.IsString() || v.String() != long {
		t.Fatalf("String: %v %v", v, err)
	}
	r.Set("s", v)
	if eq, err := r.RunString(`s === "a string that is longer than " + "thirty-two bytes"`); err != nil || !eq.ToBoolean() {
		t.Fatalf("String's value is not the literal: %v %v", eq, err)
	}
	for _, src := range []string{`"da" + "ta".repeat(20)`, `""`, `"\u00e9\ud83d\ude00"`, `"\ud800"`, `42`, `null`, `({})`} {
		x, err := r.RunString(src)
		if err != nil {
			t.Fatal(err)
		}
		got, err := x.AppendString([]byte("pre:"))
		if err != nil || string(got) != "pre:"+x.String() {
			t.Fatalf("%s: AppendString %q, String %q (%v)", src, got, x.String(), err)
		}
	}
	buf := make([]byte, 0, 64)
	if n := testing.AllocsPerRun(100, func() { buf, _ = v.AppendString(buf[:0]) }); n != 0 || string(buf) != long {
		t.Fatalf("AppendString allocated %v times, want 0 (%q)", n, buf)
	}
	f, err := r.NewLentFunction("f", func(c FunctionCall) (Value, error) { return r.String(long) })
	if err != nil {
		t.Fatal(err)
	}
	r.Set("f", f)
	loop, err := r.RunString(`(function () { let k = 0; for (let i = 0; i < 100; i++) k += f().length; return k })`)
	if err != nil {
		t.Fatal(err)
	}
	if n := testing.AllocsPerRun(20, func() { r.Call(loop, Value{}) }); n >= 1 {
		t.Fatalf("100 host calls returning String allocated %v times, want none per call", n)
	}
}

func TestDeleteAndRunCallbacksNoGoAlloc(t *testing.T) {
	r, err := New()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	base, _ := r.RunString(`(function (o, q) {})`)
	del, _ := r.RunString(`(function (o, q) { delete o.b; o.b = 2 })`)
	both, _ := r.RunString(`(function (o, q) { delete o.b; o.b = 2; q.push(function () {}, [1, 2, 3], undefined) })`)
	o, _ := r.RunString(`({a: 1, b: 2, c: 3})`)
	q, _ := r.RunString(`[]`)
	run := func(f Value, cb bool) float64 {
		return testing.AllocsPerRun(200, func() {
			if _, err := r.Call(f, Value{}, o, q); err != nil {
				t.Fatal(err)
			}
			if cb {
				if err := r.RunCallbacks(q); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
	baseN := run(base, false)
	if n := run(del, false); n != baseN {
		t.Fatalf("delete allocated %v Go objects over the %v baseline", n, baseN)
	}
	if n := run(both, true); n != baseN {
		t.Fatalf("delete + RunCallbacks allocated %v Go objects over the %v baseline", n, baseN)
	}
}

// A callback that runs a nested queue sees its own arguments afterwards, and the outer run's later
// callbacks get theirs: the nested run must not write the outer run's argument buffer.
func TestRunCallbacksNested(t *testing.T) {
	r := newRT(t)
	outer, err := r.NewCallbackQueue()
	if err != nil {
		t.Fatal(err)
	}
	inner, err := r.NewCallbackQueue()
	if err != nil {
		t.Fatal(err)
	}
	drain, err := r.NewMethod("drain", 0, func(FunctionCall) (Value, error) {
		return Value{}, r.RunCallbacks(inner)
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Set("drain", drain); err != nil {
		t.Fatal(err)
	}
	fns, err := r.RunString(`var log = [];
		[function (a, b, c) { drain(); log.push(a + b + c + ":" + arguments.length) },
		 function (x) { log.push("in" + x + ":" + arguments.length) },
		 function (p, q) { log.push(p + q + ":" + arguments.length) }]`)
	if err != nil {
		t.Fatal(err)
	}
	at := func(i int64) Value {
		v, err := fns.GetIndex(i)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	num := func(f float64) Value {
		v, err := r.ToValue(f)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	for range 3 {
		for _, q := range []struct {
			queue, fn Value
			args      []Value
		}{
			{outer, at(0), []Value{num(1), num(2), num(3)}},
			{inner, at(1), []Value{num(9)}},
			{inner, at(1), []Value{num(8)}},
			{outer, at(2), []Value{num(10), num(20)}},
		} {
			if err := r.QueueCallback(q.queue, q.fn, q.args...); err != nil {
				t.Fatal(err)
			}
		}
		if err := r.RunCallbacks(outer); err != nil {
			t.Fatal(err)
		}
		got, err := r.RunString(`log.splice(0).join()`)
		if err != nil {
			t.Fatal(err)
		}
		if want := "in9:1,in8:1,6:3,30:2"; got.String() != want {
			t.Fatalf("log = %q, want %q", got.String(), want)
		}
	}
}

// Strings that land in one slot of the short-string table replace each other and each read gives its
// own content.
func TestStringReadsSlotCollisions(t *testing.T) {
	r := newRT(t)
	vals := make([]Value, 4096)
	for i := range vals {
		v, err := r.RunString(`"k" + ` + strconv.Itoa(i))
		if err != nil {
			t.Fatal(err)
		}
		vals[i] = v
	}
	for range 2 {
		for i, v := range vals {
			if got, want := v.String(), "k"+strconv.Itoa(i); got != want {
				t.Fatalf("String() = %q, want %q", got, want)
			}
		}
	}
}
