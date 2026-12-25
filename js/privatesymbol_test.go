package js

import (
	"strconv"
	"strings"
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
			want := "42,true,true,true,42 | 1,0,1,{\"a\":1}, | ,false,0 | ,false, | ,false,f,"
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
		n42, err := r.ToValue(42)
		if err != nil {
			t.Fatal(err)
		}
		x, err := r.NewObject()
		if err != nil {
			t.Fatal(err)
		}
		if name == "proxy" {
			// JS code's assignment, which SetKey is, cannot give a proxy one; the embedder's can.
			if err := o.SetKey(p, 42); err == nil || !strings.Contains(err.Error(), "Cannot pass private property name to proxy trap") {
				t.Fatalf("proxy: SetKey = %v, want V8's TypeError", err)
			}
			if err := o.SetPrivateSymbol(p, n42); err != nil {
				t.Fatalf("proxy: SetPrivateSymbol: %v", err)
			}
		} else if err := o.SetKey(p, 42); err != nil {
			t.Fatalf("%s: SetKey: %v", name, err)
		}
		if v := o.tGetKey(t, p).tInt(t); v != 42 {
			t.Fatalf("%s: GetKey after SetKey = %d", name, v)
		}
		if name == "proxy" {
			err = o.SetPrivateSymbol(p, x)
		} else {
			err = o.SetKeyValue(p, x)
		}
		if err != nil {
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
	if err := px.SetPrivateSymbol(s, px); err == nil {
		t.Fatal("SetPrivateSymbol took a regular symbol")
	}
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

// JS code cannot give a proxy a private symbol, as V8's cannot: a [[Set]] by one stores on the
// receiver and fails when that is a proxy (strict code throws, Reflect.set is false), a define on a
// proxy fails, and no trap runs. Reads see nothing then. node 23's outputs.
func TestPrivateSymbolProxy(t *testing.T) {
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
			if err := r.Set("sym", sym); err != nil {
				t.Fatal(err)
			}
			got, err := r.RunString(`
				const log = [], out = [];
				const h = {};
				for (const t of ["get", "set", "has", "deleteProperty", "defineProperty", "getOwnPropertyDescriptor", "ownKeys"]) {
					h[t] = (...a) => { log.push(t); return Reflect[t](...a); };
				}
				const p = new Proxy({}, h);
				const r = (label, f) => { try { out.push(label + " " + String(f())); } catch (e) { out.push(label + " " + e.name + " " + e.message); } };
				r("strict set", () => { "use strict"; p[sym] = 1; return "ok"; });
				r("sloppy set", () => { p[sym] = 1; return "ok"; });
				r("reflect set", () => Reflect.set(p, sym, 2));
				r("get", () => p[sym]);
				r("reflect define", () => Reflect.defineProperty(p, sym, { value: 3, writable: true, configurable: true }));
				r("define", () => Object.defineProperty(p, sym, { value: 1, writable: true, configurable: true }) === p);
				r("get after define", () => p[sym]);
				r("has", () => sym in p);
				r("gopd", () => JSON.stringify(Object.getOwnPropertyDescriptor(p, sym)));
				r("delete", () => delete p[sym]);
				r("keys", () => Reflect.ownKeys(p).length);
				const t = {}, p2 = new Proxy(t, {});
				r("target set", () => { "use strict"; t[sym] = 5; return p2[sym]; });
				r("inherit proxy", () => { "use strict"; const o = Object.create(p); o[sym] = 6; return o[sym]; });
				r("super set", () => { "use strict"; const o = { __proto__: p, m() { super[sym] = 2; return this[sym]; } }; return o.m(); });
				r("set receiver proxy", () => Reflect.set({}, sym, 3, p));
				r("set receiver plain", () => { const rc = {}; return [Reflect.set(p, sym, 3, rc), rc[sym]].join(); });
				r("revoked", () => { "use strict"; const { proxy, revoke } = Proxy.revocable({}, {}); revoke(); proxy[sym] = 1; return proxy[sym]; });
				out.push("traps " + log.join(","));
				out.join("\n");
			`)
			if err != nil {
				t.Fatal(err)
			}
			want := `strict set TypeError Cannot pass private property name to proxy trap
sloppy set ok
reflect set false
get undefined
reflect define false
define TypeError Cannot pass private property name to proxy trap
get after define undefined
has false
gopd undefined
delete true
keys 0
target set undefined
inherit proxy 6
super set 2
set receiver proxy false
set receiver plain true,3
revoked TypeError Cannot pass private property name to proxy trap
traps ownKeys`
			if got.String() != want {
				t.Errorf("got\n%s\nwant\n%s", got.String(), want)
			}
		})
	}
}

// A private symbol's property on an ordinary object as V8 keeps it: a define takes its attributes
// but is never enumerable, a non-configurable one cannot be redefined or deleted, a read-only one
// cannot be assigned, an accessor runs, and a [[Set]] adds one to a frozen object where a define
// cannot. node 23's outputs.
func TestPrivateSymbolDefine(t *testing.T) {
	for _, tier := range []struct {
		name string
		opts []Option
	}{{"native", nil}, {"bytecode", []Option{WithInterpreterOnly()}}} {
		t.Run(tier.name, func(t *testing.T) {
			r := newRT(t, tier.opts...)
			sym, err := r.NewPrivateSymbol("node:untransferableObject")
			if err != nil {
				t.Fatal(err)
			}
			if err := r.Set("sym", sym); err != nil {
				t.Fatal(err)
			}
			got, err := r.RunString(`
				const out = [];
				const r = (label, f) => { try { out.push(label + " " + String(f())); } catch (e) { out.push(label + " " + e.name + " " + e.message); } };
				r("define plain", () => { const o = {}; Object.defineProperty(o, sym, { value: 1, enumerable: true }); return [JSON.stringify(Object.getOwnPropertyDescriptor(o, sym)), Reflect.ownKeys(o).length, Object.getOwnPropertySymbols(o).length].join(" "); });
				r("set gopd", () => { const o = {}; o[sym] = 1; return JSON.stringify(Object.getOwnPropertyDescriptor(o, sym)); });
				r("define accessor", () => { const o = {}; Object.defineProperty(o, sym, { get() { return 7; }, configurable: true }); return [o[sym], typeof Object.getOwnPropertyDescriptor(o, sym).get].join(); });
				r("redefine nonconfig", () => { const o = {}; Object.defineProperty(o, sym, { value: 1 }); Object.defineProperty(o, sym, { value: 2 }); return o[sym]; });
				r("set readonly", () => { "use strict"; const o = {}; Object.defineProperty(o, sym, { value: 1 }); o[sym] = 2; return o[sym]; });
				r("set frozen", () => { "use strict"; const o = Object.freeze({}); o[sym] = 2; return o[sym]; });
				r("reflect set primitive receiver", () => Reflect.set({}, sym, 3, 5));
				r("reflect set plain", () => { const t = {}, rc = {}; return [Reflect.set(t, sym, 3, rc), t[sym], rc[sym]].join(); });
				r("reflect get receiver", () => { const t = {}; t[sym] = 1; return Reflect.get(t, sym, {}); });
				r("define frozen", () => { const o = Object.freeze({}); return Reflect.defineProperty(o, sym, { value: 1 }); });
				r("delete nonconfig", () => { "use strict"; const o = {}; Object.defineProperty(o, sym, { value: 1 }); return delete o[sym]; });
				r("primitive set", () => { "use strict"; const s = "x"; s[sym] = 1; return s[sym]; });
				r("has inherits", () => { const o = {}; o[sym] = 1; return sym in Object.create(o); });
				const d = (o) => [JSON.stringify(Object.getOwnPropertyDescriptor(o, sym)), Reflect.ownKeys(o).length].join(" ");
				r("literal", () => d({ [sym]: 1 }));
				r("literal accessor", () => { const o = { get [sym]() { return 2; } }; return [o[sym], d(o)].join(" "); });
				r("class field", () => { class A { [sym] = 3; } return d(new A()); });
				r("fromEntries", () => d(Object.fromEntries([[sym, 4]])));
				r("defineProperties", () => { const o = {}; Object.defineProperties(o, { [sym]: { value: 5, enumerable: true } }); return d(o); });
				r("freeze then set", () => { "use strict"; const o = {}; o[sym] = 1; Object.freeze(o); o[sym] = 7; return [o[sym], Object.isFrozen(o), d(o)].join(" "); });
				r("seal then delete", () => { "use strict"; const o = {}; o[sym] = 1; Object.seal(o); return [delete o[sym], Object.isSealed(o)].join(" "); });
				r("class method", () => { class A { [sym]() { return 8; } } return [new A()[sym], typeof A.prototype[sym]].join(); });
				r("set repeated", () => { const o = {}; let s = 0; for (let i = 0; i < 50; i++) { o[sym] = i; s += o[sym]; } return [s, d(o)].join(" "); });
				out.join("\n");
			`)
			if err != nil {
				t.Fatal(err)
			}
			want := `define plain {"value":1,"writable":false,"enumerable":false,"configurable":false} 0 0
set gopd {"value":1,"writable":true,"enumerable":false,"configurable":true}
define accessor 7,function
redefine nonconfig TypeError Cannot redefine property: Symbol(node:untransferableObject)
set readonly TypeError Cannot assign to read only property 'Symbol(node:untransferableObject)' of object '#<Object>'
set frozen 2
reflect set primitive receiver false
reflect set plain true,,3
reflect get receiver 1
define frozen false
delete nonconfig TypeError Cannot delete property 'Symbol(node:untransferableObject)' of #<Object>
primitive set TypeError Cannot create property 'Symbol(node:untransferableObject)' on string 'x'
has inherits false
literal {"value":1,"writable":true,"enumerable":false,"configurable":true} 0
literal accessor 2 {"enumerable":false,"configurable":true} 0
class field {"value":3,"writable":true,"enumerable":false,"configurable":true} 0
fromEntries {"value":4,"writable":true,"enumerable":false,"configurable":true} 0
defineProperties  0
freeze then set 7 true {"value":7,"writable":true,"enumerable":false,"configurable":true} 0
seal then delete true true
class method ,function
set repeated 1225 {"value":49,"writable":true,"enumerable":false,"configurable":true} 0`
			if got.String() != want {
				t.Errorf("got\n%s\nwant\n%s", got.String(), want)
			}
		})
	}
}
