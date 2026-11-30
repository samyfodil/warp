package js

import (
	"strings"
	"testing"
)

// The slots util.inspect reads through the engine: a promise's state and result, a proxy's target
// and handler, a keyed collection's or iterator's entries, the arguments and module namespace
// brands. None of them runs JS or changes what it reads.
func TestIntrospection(t *testing.T) {
	r := newRT(t)
	v, err := r.RunString(`({
		pending: new Promise(() => {}),
		fulfilled: Promise.resolve(7),
		rejected: (() => { const p = Promise.reject("why"); p.catch(() => {}); return p; })(),
		target: { t: 1 },
		handler: { get: () => { throw new Error("a trap ran"); } },
		revocable: Proxy.revocable({}, {}),
		map: new Map([["a", 1], ["b", 2], ["c", 3]]),
		set: new Set(["x", "y"]),
		key: {},
		args: (function () { return arguments; })(1, 2),
	})`)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]PromiseState{"pending": PromisePending, "fulfilled": PromiseFulfilled, "rejected": PromiseRejected} {
		state, result, ok, err := r.PromiseState(v.tGet(t, name))
		if err != nil {
			t.Fatal(err)
		}
		if !ok || state != want {
			t.Errorf("%s: state %v ok %v", name, state, ok)
		}
		if name == "fulfilled" && result.tInt(t) != 7 || name == "rejected" && result.String() != "why" {
			t.Errorf("%s: result %v", name, result)
		}
	}
	if _, _, ok, err := r.PromiseState(v.tGet(t, "target")); err != nil || ok {
		t.Error("an object is not a promise")
	}

	proxy, err := r.New(r.tGet(t, "Proxy"), v.tGet(t, "target"), v.tGet(t, "handler"))
	if err != nil {
		t.Fatal(err)
	}
	target, handler, ok, err := r.ProxyParts(proxy)
	if err != nil || !ok || !target.SameAs(v.tGet(t, "target")) || !handler.SameAs(v.tGet(t, "handler")) {
		t.Errorf("ProxyParts: %v %v %v", target, handler, ok)
	}
	rev := v.tGet(t, "revocable")
	if _, err := rev.tGet(t, "revoke").Call(Value{}); err != nil {
		t.Fatal(err)
	}
	if target, handler, ok, err := r.ProxyParts(rev.tGet(t, "proxy")); err != nil || !ok || !target.IsNull() || !handler.IsNull() {
		t.Errorf("revoked: %v %v %v", target, handler, ok)
	}
	if _, _, ok, err := r.ProxyParts(v.tGet(t, "target")); err != nil || ok {
		t.Error("an object is not a proxy")
	}

	join := func(vs []Value) string {
		var s []string
		for _, x := range vs {
			s = append(s, x.String())
		}
		return strings.Join(s, ",")
	}
	for _, c := range []struct {
		src   string
		want  string
		pairs bool
		kind  CollectionKind
	}{
		{`o => o.map`, "a,1,b,2,c,3", true, CollectionMap},
		{`o => o.set`, "x,y", false, CollectionSet},
		{`o => o.map.keys()`, "a,b,c", false, CollectionMapIterator},
		{`o => o.map.values()`, "1,2,3", false, CollectionMapIterator},
		{`o => { const i = o.map.entries(); i.next(); return i; }`, "b,2,c,3", true, CollectionMapIterator},
		{`o => { const i = o.map.keys(); [...i]; return i; }`, "", false, CollectionMapIterator},
		{`o => o.set.entries()`, "x,x,y,y", true, CollectionSetIterator},
		{`o => new WeakMap([[o.key, "wv"]])`, "[object Object],wv", true, CollectionWeakMap},
		{`o => new WeakSet([o.key])`, "[object Object]", false, CollectionWeakSet},
		{`o => o.target`, "", false, CollectionNone},
	} {
		fn, err := r.RunString(c.src)
		if err != nil {
			t.Fatal(err)
		}
		coll, err := fn.Call(Value{}, v)
		if err != nil {
			t.Fatal(err)
		}
		entries, pairs, kind, err := r.CollectionEntries(coll)
		if err != nil {
			t.Fatal(err)
		}
		if join(entries) != c.want || pairs != c.pairs || kind != c.kind {
			t.Errorf("%s: %q pairs=%v kind=%v, want %q %v %v", c.src, join(entries), pairs, kind, c.want, c.pairs, c.kind)
		}
	}
	// Reading an iterator's entries does not advance it.
	if res, err := r.RunString(`(() => { const i = new Map([[1, 2]]).keys(); return i; })()`); err != nil {
		t.Fatal(err)
	} else {
		r.CollectionEntries(res)
		if next, err := res.tGet(t, "next").Call(res); err != nil || next.tGet(t, "value").tInt(t) != 1 {
			t.Errorf("the iterator moved: %v %v", next.tGet(t, "value"), err)
		}
	}

	if !r.IsArgumentsObject(v.tGet(t, "args")) || r.IsArgumentsObject(v.tGet(t, "target")) {
		t.Error("IsArgumentsObject")
	}
	if r.IsModuleNamespace(v.tGet(t, "target")) {
		t.Error("IsModuleNamespace of a plain object")
	}
}

func TestInternalClass(t *testing.T) {
	r := newRT(t)
	for src, want := range map[string]string{
		`({})`:                                     "",
		`Object.create(null)`:                      "",
		`new (class { #x = 1 })()`:                 "",
		`[1, 2]`:                                   "",
		`new Error("e")`:                           "ErrorData",
		`() => 1`:                                  "Function",
		`new Date(0)`:                              "Date",
		`/a/g`:                                     "RegExp",
		`new Map()`:                                "Map",
		`new Set()`:                                "Set",
		`new WeakMap()`:                            "WeakMap",
		`new WeakSet()`:                            "WeakSet",
		`new WeakRef({})`:                          "WeakRef",
		`new FinalizationRegistry(() => {})`:       "FinalizationRegistry",
		`Promise.resolve(1)`:                       "Promise",
		`new Proxy({}, {})`:                        "Proxy",
		`new ArrayBuffer(4)`:                       "ArrayBuffer",
		`new Uint8Array(4)`:                        "TypedArray",
		`new DataView(new ArrayBuffer(4))`:         "DataView",
		`new Number(1)`:                            "PrimitiveWrapper",
		`Object(Symbol("s"))`:                      "PrimitiveWrapper",
		`(function* () {})()`:                      "Generator",
		`(async function* () {})()`:                "AsyncGenerator",
		`[][Symbol.iterator]()`:                    "ArrayIterator",
		`""[Symbol.iterator]()`:                    "StringIterator",
		`new Map().keys()`:                         "MapIterator",
		`"a".matchAll(/a/g)`:                       "RegExpStringIterator",
		`(function () { return arguments; })()`:    "Arguments",
		`Object.create([][Symbol.iterator]())`:     "",
		`Object.setPrototypeOf(new Date(0), null)`: "Date",
	} {
		v, err := r.RunString(src)
		if err != nil {
			t.Fatal(src, err)
		}
		if got := r.InternalClass(v); got != want {
			t.Errorf("%s: InternalClass = %q, want %q", src, got, want)
		}
	}
}
