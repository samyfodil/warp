package js

import "testing"

// undetectableProgram tests dda, an undetectable callable object, beside ordinary values, in functions
// a loop runs until every tier has compiled them; the last round's rows are its value.
const undetectableProgram = `
const s = v => v === dda ? 'D' : typeof v === 'function' ? 'F' : typeof v === 'object' && v !== null ? 'O' : String(v);
function truthy(x) { return x ? 1 : 0; }
function not(x) { return !x; }
function tof(x) { return typeof x; }
function isU(x) { return typeof x === 'undefined'; }
function isO(x) { return typeof x === 'object'; }
function isF(x) { return typeof x == 'function'; }
function looseNull(x) { return x == null; }
function looseUndef(x) { return x != undefined; }
function strictU(x) { return x === undefined; }
function strictN(x) { return x === null; }
function eq(x, y) { return x == y; }
function and(x) { return s(x && 'a'); }
function or(x) { return s(x || 'b'); }
function nullish(x) { return s(x ?? 'c'); }
function ifs(x) { if (x) return 'T'; return 'F'; }
function brU(x) { if (typeof x !== 'undefined') return 'D'; return 'U'; }
function brN(x) { if (x == null) return 'N'; return 'V'; }
const vals = [dda, {}, function () {}, null, undefined];
let rows;
for (let i = 0; i < 3000; i++) {
	rows = [];
	for (const x of vals) {
		rows.push([truthy(x), not(x), tof(x), isU(x), isO(x), isF(x), looseNull(x), looseUndef(x), strictU(x),
			strictN(x), eq(x, null), eq(undefined, x), and(x), or(x), nullish(x), ifs(x), brU(x), brN(x)].join());
	}
}
const dv = new DataView(new ArrayBuffer(2));
dv.setUint8(0, 1);
dv.setUint8(1, 2);
let ctor;
try { new dda(); ctor = 'constructed'; } catch (e) { ctor = e.constructor.name; }
let ext, protoGets = 0;
Object.defineProperty(dda, 'prototype', { get() { protoGets++; }, configurable: true });
try { class C extends dda {} ext = 'extended'; } catch (e) { ext = e.constructor.name; }
delete dda.prototype;
rows.push([Boolean(dda), [dda, 1, dda].filter(x => x).length, dda(), dda(''), dda('q'), dda('self') === dda,
	ctor, ext + protoGets, Object.getPrototypeOf(dda) === P, Object.getOwnPropertyNames(dda).length, dda.hello(), dda === dda,
	dda == dda, dda !== undefined, dda !== null,
	Object.getOwnPropertyDescriptor(Object.defineProperty({}, 'x', { enumerable: dda, value: 1 }), 'x').enumerable,
	dv.getUint16(0, dda)].join());
rows.join('\n');
`

const undetectableWant = `0,true,undefined,true,false,false,true,false,false,false,true,true,D,b,D,F,U,N
1,false,object,false,true,false,false,true,false,false,false,false,a,O,O,T,D,V
1,false,function,false,false,true,false,true,false,false,false,false,a,F,F,T,D,V
0,true,object,false,true,false,true,false,false,true,true,true,null,b,c,F,D,N
0,true,undefined,true,false,false,true,false,true,false,true,true,undefined,b,c,F,U,N
false,1,,,q,true,TypeError,TypeError0,true,0,hi,true,true,true,true,false,258`

var undetectableTiers = []struct {
	name string
	opts []Option
}{
	{"interp", []Option{WithInterpreterOnly()}},
	{"native", nil},
	{"jit", []Option{WithJIT()}},
	{"tier2", []Option{WithJIT(), WithTier2("b")}},
}

// newUndetectable makes, in r, an undetectable callable object of prototype P, a global it defines,
// which returns null called with no argument or "", itself for "self", and else its argument, as
// test262's $262.IsHTMLDDA does; named and indexed intercept it when set.
func newUndetectable(t *testing.T, r *Runtime, named, indexed Interceptor) Value {
	t.Helper()
	proto, err := r.RunScript("proto.js", "var P = { hello() { return 'hi'; } }; P")
	if err != nil {
		t.Fatal(err)
	}
	tmpl := r.NewObjectTemplate()
	tmpl.SetHandler(named, indexed)
	tmpl.MarkAsUndetectable()
	if err := tmpl.SetCallAsFunctionHandler(func(c FunctionCall) (Value, error) {
		a := c.Argument(0)
		switch {
		case a.IsUndefined() || a.String() == "":
			return r.ToValue(nil)
		case a.String() == "self":
			return c.Data, nil
		}
		return a, nil
	}); err != nil {
		t.Fatal(err)
	}
	dda, err := tmpl.NewInstance(proto)
	if err != nil {
		t.Fatal(err)
	}
	return dda
}

// TestUndetectable checks an undetectable object's ToBoolean, typeof and == on each tier.
func TestUndetectable(t *testing.T) {
	for _, tier := range undetectableTiers {
		t.Run(tier.name, func(t *testing.T) {
			r, err := New(tier.opts...)
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			if err := r.Set("dda", newUndetectable(t, r, nil, nil)); err != nil {
				t.Fatal(err)
			}
			v, err := r.RunScript("undetectable.js", undetectableProgram)
			if err != nil {
				t.Fatal(err)
			}
			if got := v.String(); got != undetectableWant {
				t.Fatalf("got\n%s\nwant\n%s", got, undetectableWant)
			}
		})
	}
}

// indexInterceptor answers a read of an array index with "item" and the index.
type indexInterceptor struct{}

func (indexInterceptor) Get(o, key Value) (Value, bool, error) {
	v, err := o.r.ToValue("item" + key.String())
	return v, err == nil, err
}
func (indexInterceptor) Set(o, key, v Value, contextual, throwOnError bool) (bool, error) {
	return false, nil
}
func (indexInterceptor) Query(o, key Value) (PropertyFlags, bool, error) {
	return Enumerable, true, nil
}
func (indexInterceptor) Delete(o, key Value) (bool, bool, error)      { return false, false, nil }
func (indexInterceptor) Define(o, key, desc Value) (bool, error)      { return false, nil }
func (indexInterceptor) Descriptor(o, key Value) (Value, bool, error) { return Value{}, false, nil }
func (indexInterceptor) Keys(o Value) ([]Value, error)                { return nil, nil }

// TestUndetectableIntercepted checks an undetectable callable object whose indexed properties an
// interceptor answers, read-only, as a browser's document.all is.
func TestUndetectableIntercepted(t *testing.T) {
	for _, tier := range undetectableTiers {
		t.Run(tier.name, func(t *testing.T) {
			r, err := New(tier.opts...)
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			if err := r.Set("dda", newUndetectable(t, r, nil, indexInterceptor{})); err != nil {
				t.Fatal(err)
			}
			v, err := r.RunScript("undetectable.js", undetectableProgram+`;
dda[4] = 1;
let strict;
try { (function () { 'use strict'; dda[4] = 1; })(); strict = 'set'; } catch (e) { strict = e.constructor.name; }
[rows.join('\n'), dda[3], dda.hello(), Object.getPrototypeOf(dda) === P, dda[4], strict].join('\n')`)
			if err != nil {
				t.Fatal(err)
			}
			want := undetectableWant + "\nitem3\nhi\ntrue\nitem4\nTypeError"
			if got := v.String(); got != want {
				t.Fatalf("got\n%s\nwant\n%s", got, want)
			}
		})
	}
}
