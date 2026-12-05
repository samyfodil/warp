package js

import (
	"strconv"
	"testing"
)

// A private symbol's property is the object's own element: readable, writable, deletable and
// testable through the symbol (hasOwnProperty included), inherited by no one, trapped by no proxy and
// listed by no reflection, spread or JSON.
func TestPrivateSymbol(t *testing.T) {
	for _, tier := range []struct {
		name string
		opts []Option
	}{{"native", nil}, {"bytecode", []Option{WithInterpreterOnly()}}} {
		t.Run(tier.name, func(t *testing.T) {
			r := newRT(t, tier.opts...)
			sym, err := r.NewPrivateSymbol("node:test")
			if err != nil {
				t.Fatal(err)
			}
			if err := r.Set("p", sym); err != nil {
				t.Fatal(err)
			}
			got, err := r.RunString(`
				const o = { a: 1 };
				o[p] = 42;
				const proto = { [p]: 'inherited?' };
				const child = Object.create(o);
				let trapped = 0;
				const px = new Proxy({}, { get() { trapped++ }, set() { trapped++; return true }, has() { trapped++; return true }, ownKeys() { trapped++; return [] } });
				px[p] = 7;
				const frozen = Object.freeze({});
				frozen[p] = 'f';
				const before = [o[p], p in o, Object.hasOwn(o, p), o.hasOwnProperty(p), Object.getOwnPropertyDescriptor(o, p)?.value];
				const listed = [Reflect.ownKeys(o).length, Object.getOwnPropertySymbols(o).length, Object.keys({ ...o }).length,
					JSON.stringify(o), Object.assign({}, o)[p]];
				const proxyRead = [px[p], p in px, trapped];
				const inherit = [child[p], p in child, Object.create(proto)[p]];
				delete o[p];
				[before, listed, proxyRead, inherit, [o[p], p in o, frozen[p], (1)[p]]].map(String).join(' | ');
			`)
			if err != nil {
				t.Fatal(err)
			}
			want := "42,true,true,true,42 | 1,0,1,{\"a\":1}, | 7,true,0 | ,false, | ,false,f,"
			if got.String() != want {
				t.Errorf("got  %s\nwant %s", got.String(), want)
			}
		})
	}
}

// GetKey, SetKey, SetKeyValue and OwnDataProperty take a private symbol as JS does, without its
// traps: a proxy sees none of them, a frozen object still takes one, and a regular symbol still traps.
func TestPrivateSymbolAPI(t *testing.T) {
	r := newRT(t)
	p, err := r.NewPrivateSymbol("node:test")
	if err != nil {
		t.Fatal(err)
	}
	s, err := r.NewSymbol("regular")
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Set("p", p); err != nil {
		t.Fatal(err)
	}
	objs, err := r.RunString(`
		globalThis.trapped = 0;
		[{}, Object.freeze({}), new Proxy({}, {
			get(t, k) { trapped++; return Reflect.get(t, k) },
			set(t, k, v) { trapped++; return Reflect.set(t, k, v) },
			getOwnPropertyDescriptor(t, k) { trapped++; return Reflect.getOwnPropertyDescriptor(t, k) },
			defineProperty(t, k, d) { trapped++; return Reflect.defineProperty(t, k, d) },
		})]`)
	if err != nil {
		t.Fatal(err)
	}
	trapped := func() int64 {
		n, err := r.Get("trapped")
		if err != nil {
			t.Fatal(err)
		}
		return n.tInt(t)
	}
	for i, name := range []string{"object", "frozen", "proxy"} {
		o := objs.tGet(t, strconv.Itoa(i))
		if _, _, found, err := o.OwnDataProperty(p); err != nil || found {
			t.Fatalf("%s: empty OwnDataProperty found=%v err=%v", name, found, err)
		}
		if v := o.tGetKey(t, p); !v.IsUndefined() {
			t.Fatalf("%s: empty GetKey = %v", name, v)
		}
		if err := o.SetKey(p, 42); err != nil {
			t.Fatalf("%s: SetKey: %v", name, err)
		}
		if v := o.tGetKey(t, p).tInt(t); v != 42 {
			t.Fatalf("%s: GetKey after SetKey = %d", name, v)
		}
		x, err := r.NewObject()
		if err != nil {
			t.Fatal(err)
		}
		if err := o.SetKeyValue(p, x); err != nil {
			t.Fatalf("%s: SetKeyValue: %v", name, err)
		}
		v, isData, found, err := o.OwnDataProperty(p)
		if err != nil || !isData || !found || !v.StrictEquals(x) {
			t.Fatalf("%s: OwnDataProperty = %v %v %v %v", name, v, isData, found, err)
		}
		if err := r.Set("o", o); err != nil {
			t.Fatal(err)
		}
		if seen, err := r.RunString(`[o[p] !== undefined, Reflect.ownKeys(o).length].join()`); err != nil || seen.String() != "true,0" {
			t.Fatalf("%s: from JS = %v %v", name, seen, err)
		}
	}
	if n := trapped(); n != 0 {
		t.Fatalf("a private symbol ran %d proxy traps", n)
	}
	px := objs.tGet(t, "2")
	if err := px.SetKey(s, 1); err != nil {
		t.Fatal(err)
	}
	px.tGetKey(t, s)
	if _, _, _, err := px.OwnDataProperty(s); err != nil {
		t.Fatal(err)
	}
	if n := trapped(); n < 3 {
		t.Fatalf("a regular symbol ran %d proxy traps, want at least 3", n)
	}
	num, err := r.ToValue(1)
	if err != nil {
		t.Fatal(err)
	}
	if v := num.tGetKey(t, p); !v.IsUndefined() {
		t.Fatalf("GetKey on a number = %v", v)
	}
}
