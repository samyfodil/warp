package js

import "testing"

func templateRT(t *testing.T, opts []Option, name string, fn Func) *Runtime {
	t.Helper()
	r := newRT(t, opts...)
	tmpl, err := r.NewFunctionTemplate(name, 0, fn)
	if err != nil {
		t.Fatal(err)
	}
	g, err := r.GlobalObject()
	if err != nil {
		t.Fatal(err)
	}
	make, err := r.NewScopedMethod("make", 1, func(c FunctionCall) (Value, error) { return tmpl.New(c.Argument(0)) })
	if err != nil {
		t.Fatal(err)
	}
	if err := g.Set("make", make); err != nil {
		t.Fatal(err)
	}
	return r
}

// Each function of a template gets its own data, has the template's name and length, and is not a
// constructor; data must be an object.
func TestFunctionTemplate(t *testing.T) {
	r := templateRT(t, nil, "get", func(c FunctionCall) (Value, error) { return c.Data, nil })
	v, err := r.RunString(`
		const a = make({ n: 1 }), b = make([2]);
		const o = { k: 3 }; const c = make(o);
		let notCtor = false; try { new a() } catch (e) { notCtor = e instanceof TypeError }
		let bad = false; try { make(1) } catch (e) { bad = e instanceof TypeError }
		[a().n, b()[0], c() === o, a !== c, a.name, a.length, notCtor, bad].join(" ")`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := v.String(), "1 2 true true get 0 true true"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// A function's data does not keep the cycle it closes alive: emitter -> listener -> data -> emitter
// is garbage once unreachable, so churning through 150 MB of them fits an 8 MB arena.
func TestFunctionTemplateCycleCollected(t *testing.T) {
	r := templateRT(t, []Option{WithMemoryLimit(8 << 20)}, "listener", func(c FunctionCall) (Value, error) {
		return c.Data.Get("n")
	})
	v, err := r.RunString(`
		let sum = 0;
		for (let i = 0; i < 20000; i++) {
			const e = { n: 1, buf: new Array(1000).fill(i), listeners: [] };
			e.listeners.push(make(e));
			sum += e.listeners[0]();
		}
		sum`)
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := v.ToNumber(); n != 20000 {
		t.Fatalf("sum %v, want 20000", n)
	}
}

// A function a template made calls the template's Go function after Go has dropped the template and
// the collector has freed the template's own function, as V8's do: the functions share its
// host-table entry. Freed with the template's function, the entry left an undetectable object's
// call handler without a Go function in generational mode, at its first minor collection.
//
// Ablate: drop keepHostID from NewHostInstance — the call fails, its host function gone.
func TestFunctionTemplateOutlivesTemplate(t *testing.T) {
	for _, gen := range []bool{false, true} {
		r := newRT(t, WithGenerational(gen), WithIncrementalMarking(false))
		data, err := r.RunString(`({ n: 7 })`)
		if err != nil {
			t.Fatal(err)
		}
		fn := func() Value {
			tmpl, err := r.NewFunctionTemplate("get", 0, func(c FunctionCall) (Value, error) { return c.Data.Get("n") })
			if err != nil {
				t.Fatal(err)
			}
			fn, err := tmpl.New(data)
			if err != nil {
				t.Fatal(err)
			}
			return fn
		}()
		if err := r.Set("fn", fn); err != nil {
			t.Fatal(err)
		}
		for range 3 {
			r.goGC()
			if _, err := r.RunString(`{ let s = 0; for (let i = 0; i < 100000; i++) s += ({ a: "x" + i }).a.length }`); err != nil {
				t.Fatal(err)
			}
			r.ReduceMemory()
		}
		v, err := r.RunString(`fn()`)
		if err != nil {
			t.Fatalf("gen %v: %v", gen, err)
		}
		if n, _ := v.ToNumber(); n != 7 {
			t.Fatalf("gen %v: fn() = %v, want 7", gen, v)
		}
	}
}

func BenchmarkFunctionTemplateNew(b *testing.B) {
	r, err := New()
	if err != nil {
		b.Fatal(err)
	}
	defer r.Close()
	tmpl, err := r.NewFunctionTemplate("l", 0, func(c FunctionCall) (Value, error) { return c.Data, nil })
	if err != nil {
		b.Fatal(err)
	}
	g, _ := r.GlobalObject()
	make, _ := r.NewScopedMethod("make", 1, func(c FunctionCall) (Value, error) { return tmpl.New(c.Argument(0)) })
	if err := g.Set("make", make); err != nil {
		b.Fatal(err)
	}
	fn, err := r.RunString(`(n) => { let s = 0; for (let i = 0; i < n; i++) { const o = {i}; s += make(o)().i; } return s; }`)
	if err != nil {
		b.Fatal(err)
	}
	n, _ := r.ToValue(b.N)
	b.ResetTimer()
	if _, err := fn.Call(Value{}, n); err != nil {
		b.Fatal(err)
	}
}
