package js

import "testing"

// TestValueAccessor: NewValueAccessor's functions are named and sized as node's exposeGetterAndSetter
// and defineReplaceableLazyAttribute make theirs (methods without a prototype `new` refuses, or plain
// functions with one), read and replace the value, and load a lazy one on its first read only.
func TestValueAccessor(t *testing.T) {
	r := newRT(t)
	g := must(t)(r.GlobalObject())
	obj := must(t)(r.RunScript("obj", `({k: 1})`))
	get, set, err := r.NewValueAccessor(ValueAccessor{GetName: "get", SetName: "set", Value: obj})
	if err != nil {
		t.Fatal(err)
	}
	if err := g.DefineAccessorProperty("v", get, set, false, true); err != nil {
		t.Fatal(err)
	}
	loads := 0
	lget, lset, err := r.NewValueAccessor(ValueAccessor{GetName: "get lazy", SetName: "set lazy", Plain: true,
		Load: func(FunctionCall) (Value, error) {
			loads++
			return r.ToValue(loads)
		}})
	if err != nil {
		t.Fatal(err)
	}
	if err := g.DefineAccessorProperty("lazy", lget, lset, true, true); err != nil {
		t.Fatal(err)
	}
	const src = `
		const fns = (k) => { const d = Object.getOwnPropertyDescriptor(globalThis, k); return [d.get, d.set]; };
		const shape = (f) => [f.name, f.length, Object.getOwnPropertyNames(f).join(), 'prototype' in f,
			(() => { try { Reflect.construct(String, [], f); return 'ctor'; } catch (e) { return e.constructor.name; } })()].join(' ');
		const out = [];
		for (const k of ['v', 'lazy']) for (const f of fns(k)) out.push(shape(f));
		let n = 0;
		for (let i = 0; i < 100; i++) n += v.k + lazy;
		out.push(n);
		v = 'x';
		out.push(v, fns('v')[0](), fns('v')[1]('y'), v, fns('v')[1](), v);
		lazy = 7;
		out.push(lazy, Object.getOwnPropertyDescriptor(globalThis, 'lazy').enumerable);
		out.join('|')`
	got := must(t)(r.RunScript("accessor", src)).String()
	const want = "get 0 length,name false TypeError|set 1 length,name false TypeError|" +
		"get lazy 0 length,name,prototype true ctor|set lazy 1 length,name,prototype true ctor|" +
		"200|x|x||y|||7|true"
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	if loads != 1 {
		t.Fatalf("%d loads, want 1", loads)
	}
}
