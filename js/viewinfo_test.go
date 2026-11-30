package js

import "testing"

func TestViewInfo(t *testing.T) {
	r := newRT(t)
	for _, c := range []struct {
		src      string
		ok       bool
		off, len int
	}{
		{`new Uint8Array(new ArrayBuffer(8), 2, 3)`, true, 2, 3},
		{`new Uint16Array(new ArrayBuffer(8), 2, 3)`, true, 2, 6},
		{`new DataView(new ArrayBuffer(8), 1)`, true, 1, 7},
		{`new Uint8Array(new ArrayBuffer(4, { maxByteLength: 8 }), 1)`, false, 0, 0},
		{`(() => { const b = new ArrayBuffer(4, { maxByteLength: 8 }); const v = new Uint8Array(b, 2, 2); b.resize(1); return v; })()`, false, 0, 0},
		{`new ArrayBuffer(4)`, false, 0, 0},
		{`({ buffer: 1, byteOffset: 2, byteLength: 3 })`, false, 0, 0},
	} {
		v := must(t)(r.RunString(c.src))
		buf, off, n, ok := r.ViewInfo(v)
		if ok != c.ok || off != c.off || n != c.len {
			t.Fatalf("%s: ok %v off %d len %d", c.src, ok, off, n)
		}
		if ok {
			want := must(t)(v.Get("buffer"))
			if !buf.SameAs(want) {
				t.Fatalf("%s: not the view's buffer", c.src)
			}
		}
	}
}

func TestNewIterResult(t *testing.T) {
	r := newRT(t)
	res := must(t)(r.NewIterResult(must(t)(r.ToValue("x")), false))
	if err := r.Set("res", res); err != nil {
		t.Fatal(err)
	}
	// The properties are data properties made in place: a setter on Object.prototype does not run.
	got := must(t)(r.RunString(`Object.defineProperty(Object.prototype, "done", { set() { throw 1; }, configurable: true });
		const d = must => JSON.stringify(Object.getOwnPropertyDescriptor(res, must));
		const out = [Object.keys(res).join(), d("value"), d("done"), Object.getPrototypeOf(res) === Object.prototype].join(" ");
		delete Object.prototype.done; out`)).String()
	want := `value,done {"value":"x","writable":true,"enumerable":true,"configurable":true} {"value":false,"writable":true,"enumerable":true,"configurable":true} true`
	if got != want {
		t.Fatalf("got %s", got)
	}
}

func TestSetIndex(t *testing.T) {
	r := newRT(t)
	a := must(t)(r.RunString(`const a = [1, 2]; Object.defineProperty(Array.prototype, 5, { set(v) { this.hit = v; }, configurable: true }); a`))
	for i, x := range []Value{must(t)(r.ToValue("x")), {}, must(t)(r.ToValue(7))} {
		if err := a.SetIndex(int64(i*2+1), x); err != nil {
			t.Fatal(err)
		}
	}
	got := must(t)(r.RunString(`const out = JSON.stringify([a.length, a[1], 3 in a, a[3], a.hit]); delete Array.prototype[5]; out`)).String()
	if got != `[4,"x",true,null,7]` {
		t.Fatalf("got %s", got)
	}
	if err := must(t)(r.ToValue(1)).SetIndex(0, Value{}); err == nil {
		t.Fatal("SetIndex on a primitive succeeded")
	}
}

// TestThenBound: the derived promise takes the handler's result or throw with the bound arguments
// ahead of the settled value, passes the outcome through where the handler is undefined, and a
// non-promise is refused.
func TestThenBound(t *testing.T) {
	r := newRT(t)
	join := must(t)(r.NewFunction("join", func(c FunctionCall) (Value, error) {
		s := ""
		for _, a := range c.Arguments {
			s += a.String() + ";"
		}
		return r.ToValue(s)
	}))
	throw := must(t)(r.NewFunction("throw", func(c FunctionCall) (Value, error) {
		return Value{}, r.Throw(c.Argument(1))
	}))
	p, q := must(t)(r.NewPendingPromise()), must(t)(r.NewPendingPromise())
	d1 := must(t)(r.ThenBound(p, join, Value{}, must(t)(r.ToValue("a")), must(t)(r.ToValue(1))))
	d2 := must(t)(r.ThenBound(p, Value{}, throw, must(t)(r.ToValue("b"))))
	d3 := must(t)(r.ThenBound(q, join, throw, must(t)(r.ToValue("c"))))
	d4 := must(t)(r.ThenBound(q, join, Value{}))
	for _, kv := range []struct {
		k string
		v Value
	}{{"d1", d1}, {"d2", d2}, {"d3", d3}, {"d4", d4}} {
		if err := r.Set(kv.k, kv.v); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := r.RunString(`var out = []; for (const [k, d] of Object.entries({ d1, d2, d3, d4 })) d.then((v) => out.push(k + " ok " + v), (e) => out.push(k + " err " + e));`); err != nil {
		t.Fatal(err)
	}
	if err := r.ResolvePromise(p, must(t)(r.ToValue("x"))); err != nil {
		t.Fatal(err)
	}
	if err := r.RejectPromise(q, must(t)(r.ToValue("why"))); err != nil {
		t.Fatal(err)
	}
	if got := must(t)(r.RunString(`out.join()`)).String(); got != "d1 ok a;1;x;,d2 ok x,d3 err why,d4 err why" {
		t.Fatalf("got %s", got)
	}
	if _, err := r.ThenBound(must(t)(r.NewObject()), join, Value{}); err == nil {
		t.Fatal("ThenBound on a non-promise succeeded")
	}
}

func TestIsPromise(t *testing.T) {
	r := newRT(t)
	for src, want := range map[string]bool{
		`Promise.resolve(1)`:                       true,
		`new (class extends Promise {})(() => {})`: true,
		`({ then() {} })`:                          false,
		`Object.create(Promise.prototype)`:         false,
		`1`:                                        false,
	} {
		if got := must(t)(r.RunString(src)).IsPromise(); got != want {
			t.Fatalf("%s: IsPromise = %v", src, got)
		}
	}
	if (Value{}).IsPromise() {
		t.Fatal("the zero Value is a promise")
	}
}
