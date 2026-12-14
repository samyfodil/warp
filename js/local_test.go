package js

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

const localChurn = `function churn() {
	let keep = [];
	for (let i = 0; i < 400000; i++) {
		keep.push({ i, s: "x" + i });
		if (keep.length === 10000) keep = [];
	}
}`

// A scoped host function's locals stay rooted while the JS it calls collects: its receiver, its
// arguments, a private value it read, an object and a string it made, and the result of a call back
// into JS all read back intact after collections ran, and the result it returns reaches the caller.
// Nested scoped calls pop only their own locals. A lent host function's Values do the same.
func TestScopedFunctionLocalsSurviveCollection(t *testing.T) {
	for _, c := range []struct {
		lent, strict bool
	}{{false, false}, {false, true}, {true, false}, {true, true}} {
		lent, strict := c.lent, c.strict
		ZZStrictLocals = strict
		r := newRT(t, WithMemoryLimit(8<<20))
		newFn := r.NewScopedFunction
		if lent {
			newFn = r.NewLentFunction
		}
		key := NewPrivate("local.test")
		gcs := 0
		r.OnGC(func(start bool) {
			if start {
				gcs++
			}
		})
		inner := must(t)(newFn("inner", func(call FunctionCall) (Value, error) {
			o := must(t)(r.NewObject())
			if err := o.Set("n", call.Argument(0)); err != nil {
				return Value{}, err
			}
			if _, err := r.RunString("churn()"); err != nil {
				return Value{}, err
			}
			return o, nil
		}))
		outer := must(t)(newFn("outer", func(call FunctionCall) (Value, error) {
			arg := call.Argument(0)
			priv := must(t)(arg.GetPrivate(key))
			made := must(t)(r.NewObject())
			s := must(t)(r.ToValue(fmt.Sprint("made-", call.This.tGet(t, "tag").String())))
			if err := made.Set("s", s); err != nil {
				return Value{}, err
			}
			got := must(t)(r.Call(must(t)(r.Get("inner")), Value{}, arg.tGet(t, "id")))
			before := gcs
			if _, err := r.RunString("churn()"); err != nil {
				return Value{}, err
			}
			if gcs == before {
				return Value{}, errors.New("no collection ran")
			}
			return r.ToValue(fmt.Sprint(priv.String(), "|", made.tGet(t, "s").String(), "|", s.String(), "|",
				got.tGet(t, "n").String(), "|", arg.tGet(t, "id").String(), "|", call.This.tGet(t, "tag").String()))
		}))
		if err := r.Set("inner", inner); err != nil {
			t.Fatal(err)
		}
		if err := r.Set("outer", outer); err != nil {
			t.Fatal(err)
		}
		if err := r.Set("tagPriv", must(t)(r.NewFunction("tagPriv", func(call FunctionCall) (Value, error) {
			return Value{}, call.Argument(0).SetPrivate(key, call.Argument(1))
		}))); err != nil {
			t.Fatal(err)
		}
		v, err := r.RunString(localChurn + `
			const o = { id: "id" + 7 }; tagPriv(o, "p" + 1);
			const recv = { tag: "t" + 2, outer };
			recv.outer(o);`)
		if err != nil {
			t.Fatalf("lent %v strict %v: %v", lent, strict, err)
		}
		if want := "p1|made-t2|made-t2|id7|id7|t2"; v.String() != want {
			t.Fatalf("lent %v strict %v: %q, want %q", lent, strict, v.String(), want)
		}
		if n := r.vm.HostLocalCount(); n != 0 {
			t.Fatalf("lent %v strict %v: %d locals left on the stack", lent, strict, n)
		}
	}
	ZZStrictLocals = false
}

// A local kept past its call panics on use with errLocalEscaped, never reading what it referenced:
// once the stack shrank below it, once its index holds another value, and under ZZStrictLocals even
// when the same value sits at its index again. Keep makes it a pinned Value that survives
// collections; a panic in the body pops the call's locals, and the escape surfaces as an error.
func TestScopedFunctionLocalEscape(t *testing.T) {
	escaped := func(f func()) (hit bool) {
		defer func() {
			if p := recover(); p != nil {
				err, ok := p.(error)
				if !ok || !errors.Is(err, errLocalEscaped) {
					panic(p)
				}
				hit = true
			}
		}()
		f()
		return false
	}
	for _, strict := range []bool{false, true} {
		ZZStrictLocals = strict
		r := newRT(t, WithMemoryLimit(8<<20))
		var leaked, kept Value
		save := must(t)(r.NewScopedFunction("save", func(call FunctionCall) (Value, error) {
			leaked = call.Argument(0)
			kept = call.Argument(0).Keep()
			return Value{}, nil
		}))
		use := must(t)(r.NewScopedFunction("use", func(call FunctionCall) (Value, error) {
			return r.ToValue(leaked.tGet(t, "id").String())
		}))
		boom := must(t)(r.NewScopedFunction("boom", func(call FunctionCall) (Value, error) {
			must(t)(r.NewObject())
			panic("boom")
		}))
		pass := must(t)(r.NewScopedFunction("pass", func(call FunctionCall) (Value, error) {
			return call.Argument(0).Call(Value{}, leaked)
		}))
		for name, f := range map[string]Value{"save": save, "use": use, "boom": boom, "pass": pass} {
			if err := r.Set(name, f); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := r.RunString(localChurn + `save({ id: "a" + 1 });`); err != nil {
			t.Fatal(err)
		}
		if !escaped(func() { t.Log(leaked.String()) }) {
			t.Fatalf("strict %v: a local used after its call read through", strict)
		}
		if _, err := r.RunString(`use({ other: 1 })`); !escapedErr(err) {
			t.Fatalf("strict %v: a local whose index holds another value: %v", strict, err)
		}
		if _, err := r.RunString(`pass((x) => x)`); !escapedErr(err) {
			t.Fatalf("strict %v: a local passed to a call after its own call: %v", strict, err)
		}
		_, err := r.RunString(`const same = { id: "b" + 2 }; save(same); use(same)`)
		if strict && !escapedErr(err) {
			t.Fatalf("strict: a local whose index holds the same value again: %v", err)
		}
		if !strict && err != nil {
			t.Fatalf("a local whose index holds the same value again reads it: %v", err)
		}
		if _, err := r.RunString(`churn(); churn();`); err != nil {
			t.Fatal(err)
		}
		if got := kept.tGet(t, "id").String(); got != "b2" {
			t.Fatalf("strict %v: kept %q", strict, got)
		}
		if _, err := r.RunString(`boom()`); err == nil {
			t.Fatalf("strict %v: a panicking body did not throw", strict)
		}
		if n := r.vm.HostLocalCount(); n != 0 {
			t.Fatalf("strict %v: %d locals left after a panic", strict, n)
		}
	}
	ZZStrictLocals = false
}

// escapedErr reports whether err is the throw of a host body that used an escaped local.
func escapedErr(err error) bool {
	return err != nil && strings.Contains(err.Error(), errLocalEscaped.Error())
}

// A scoped host function that reads its arguments, a property and a private value and makes a
// string allocates nothing in Go per call; the same function unscoped pins every Value.
func TestScopedFunctionAllocatesNothing(t *testing.T) {
	r := newRT(t)
	key := NewPrivate("local.alloc")
	body := func(call FunctionCall) (Value, error) {
		o := call.Argument(0)
		p, err := o.GetPrivate(key)
		if err != nil {
			return Value{}, err
		}
		x, err := o.Get("x")
		if err != nil {
			return Value{}, err
		}
		if p.IsUndefined() || x.IsUndefined() {
			return Value{}, errors.New("missing")
		}
		return call.Argument(1), nil
	}
	scoped := must(t)(r.NewScopedFunction("scoped", body))
	pinned := must(t)(r.NewFunction("pinned", body))
	if err := r.Set("scoped", scoped); err != nil {
		t.Fatal(err)
	}
	if err := r.Set("pinned", pinned); err != nil {
		t.Fatal(err)
	}
	if err := r.Set("tagPriv", must(t)(r.NewFunction("tagPriv", func(call FunctionCall) (Value, error) {
		return Value{}, call.Argument(0).SetPrivate(key, call.Argument(1))
	}))); err != nil {
		t.Fatal(err)
	}
	if _, err := r.RunString(`var o = { x: {} }; tagPriv(o, {}); var s = "s" + 1;
		function run(f, n) { for (let i = 0; i < n; i++) f(o, s); }`); err != nil {
		t.Fatal(err)
	}
	perCall := func(name string) float64 {
		fewer, err := Compile("few.js", "run("+name+", 100)")
		if err != nil {
			t.Fatal(err)
		}
		more, err := Compile("more.js", "run("+name+", 1100)")
		if err != nil {
			t.Fatal(err)
		}
		run := func(p *Program) func() {
			return func() {
				if _, err := r.RunProgram(p); err != nil {
					t.Fatal(err)
				}
			}
		}
		run(more)()
		return (testing.AllocsPerRun(20, run(more)) - testing.AllocsPerRun(20, run(fewer))) / 1000
	}
	if n := perCall("scoped"); n > 0.01 {
		t.Fatalf("a scoped call allocates %.2f objects", n)
	}
	if n := perCall("pinned"); n < 1 {
		t.Fatalf("an unscoped call allocates %.2f objects: the comparison measures nothing", n)
	}
}

// State a scoped host function builds lazily under Unscoped, a function whose closure captures an
// object made with it, keeps working after the call that built it and collections; built without
// Unscoped, the same closure's capture escapes.
func TestUnscopedKeepsLazyState(t *testing.T) {
	ZZStrictLocals = true
	defer func() { ZZStrictLocals = false }()
	for _, unscoped := range []bool{true, false} {
		r := newRT(t, WithMemoryLimit(8<<20))
		var lazy Value
		build := func() error {
			box, err := r.NewObject()
			if err != nil {
				return err
			}
			if err := box.Set("n", 41); err != nil {
				return err
			}
			lazy, err = r.NewFunction("lazy", func(FunctionCall) (Value, error) {
				return r.ToValue(box.tGet(t, "n").String())
			})
			return err
		}
		get := must(t)(r.NewScopedFunction("get", func(FunctionCall) (Value, error) {
			if lazy.IsUndefined() {
				var err error
				if unscoped {
					err = r.Unscoped(build)
				} else {
					err = build()
				}
				if err != nil {
					return Value{}, err
				}
			}
			return lazy, nil
		}))
		if err := r.Set("get", get); err != nil {
			t.Fatal(err)
		}
		v, err := r.RunString(localChurn + `get(); churn(); get()()`)
		if unscoped && (err != nil || v.String() != "41") {
			t.Fatalf("built under Unscoped: %v %v", v, err)
		}
		if !unscoped && !escapedErr(err) {
			t.Fatalf("built in the scoped call: %v %v", v, err)
		}
	}
}

// A scoped host function that calls a JS callback with arguments, binds it, and builds an array
// allocates nothing in Go per call: Call's, Bind's and NewArray's raw arguments are a window of a
// reused stack.
func TestScopedCallBackAllocatesNothing(t *testing.T) {
	r := newRT(t)
	f := must(t)(r.NewScopedFunction("f", func(call FunctionCall) (Value, error) {
		cb, a := call.Argument(0), call.Argument(1)
		if _, err := r.Call(cb, Value{}, a, a); err != nil {
			return Value{}, err
		}
		if _, err := r.Bind(cb, 0, a); err != nil {
			return Value{}, err
		}
		return r.NewArray(a, a)
	}))
	if err := r.Set("f", f); err != nil {
		t.Fatal(err)
	}
	if _, err := r.RunString(`var o = {}, n = 0; function cb(x, y) { n += x === y; }
		function run(k) { for (let i = 0; i < k; i++) f(cb, o); }`); err != nil {
		t.Fatal(err)
	}
	prog := func(k int) func() {
		p, err := Compile("run.js", fmt.Sprintf("run(%d)", k))
		if err != nil {
			t.Fatal(err)
		}
		return func() {
			if _, err := r.RunProgram(p); err != nil {
				t.Fatal(err)
			}
		}
	}
	few, more := prog(100), prog(1100)
	more()
	if n := (testing.AllocsPerRun(20, more) - testing.AllocsPerRun(20, few)) / 1000; n > 0.01 {
		t.Fatalf("a call back allocates %.2f objects", n)
	}
}

// A scoped constructor sees new.target and its fresh This as locals: a subclass's new.target, the
// instance it initializes, and undefined on a plain call.
func TestScopedConstructor(t *testing.T) {
	ZZStrictLocals = true
	defer func() { ZZStrictLocals = false }()
	r := newRT(t)
	ctor := must(t)(r.NewScopedConstructor("Point", func(call FunctionCall) (Value, error) {
		if call.NewTarget.IsUndefined() {
			return r.ToValue("plain")
		}
		name := must(t)(call.NewTarget.Get("name"))
		if err := call.This.Set("x", call.Argument(0)); err != nil {
			return Value{}, err
		}
		return Value{}, call.This.Set("made", name)
	}))
	if err := r.Set("Point", ctor); err != nil {
		t.Fatal(err)
	}
	v, err := r.RunString(`class P3 extends Point {}
		const a = new Point(1), b = new P3(2);
		[a.x, a.made, b.x, b.made, b instanceof P3, Point()].join()`)
	if err != nil {
		t.Fatal(err)
	}
	if want := "1,Point,2,P3,true,plain"; v.String() != want {
		t.Fatalf("%q, want %q", v.String(), want)
	}
}

// A lent host function's Value kept with Keep outlives the call and the collections after it; one
// kept without Keep panics on use under ZZStrictLocals, where a lent function is a scoped one.
func TestLentFunctionKeep(t *testing.T) {
	r := newRT(t, WithMemoryLimit(8<<20))
	var kept, escaped Value
	f := must(t)(r.NewLentFunction("f", func(call FunctionCall) (Value, error) {
		o := must(t)(r.NewObject())
		if err := o.Set("s", "kept"+call.Argument(0).String()); err != nil {
			return Value{}, err
		}
		kept = o.Keep()
		return Value{}, nil
	}))
	if err := r.Set("f", f); err != nil {
		t.Fatal(err)
	}
	if _, err := r.RunString(localChurn + `f(1); churn(); churn();`); err != nil {
		t.Fatal(err)
	}
	if got := kept.tGet(t, "s").String(); got != "kept1" {
		t.Fatalf("a kept lent Value reads %q", got)
	}
	ZZStrictLocals = true
	defer func() { ZZStrictLocals = false }()
	r2 := newRT(t)
	g := must(t)(r2.NewLentFunction("g", func(FunctionCall) (Value, error) {
		escaped = must(t)(r2.NewObject())
		return Value{}, nil
	}))
	if _, err := g.Call(Value{}); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if p := recover(); p != errLocalEscaped {
			t.Fatalf("an escaped lent Value under strict locals: recovered %v", p)
		}
	}()
	escaped.Set("x", 1)
}
