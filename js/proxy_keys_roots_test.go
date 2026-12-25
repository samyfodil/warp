package js

import "testing"

// TestProxyKeysSurviveCollection copies, serializes, enumerates and defines on proxies whose traps
// return values they make fresh (ownKeys keys, a prototype, a field's descriptor), while JS that
// allocates enough to collect runs before the values are used: in the ownKeys result's own getters,
// in each key's getOwnPropertyDescriptor trap, or in a proxy target's traps that the invariant
// checks call. What the proxy holds in Go alone meanwhile must live through it.
func TestProxyKeysSurviveCollection(t *testing.T) {
	const keys8 = "key0,key1,key2,key3,key4,key5,key6,key7"
	for _, tc := range []struct{ name, expr, want string }{
		{"spread descriptor", `names({ ...proxy({}, { getOwnPropertyDescriptor: churnDesc }) })`, keys8},
		{"rest descriptor", `(() => { const { ...r } = proxy({}, { getOwnPropertyDescriptor: churnDesc }); return names(r); })()`, keys8},
		{"stringify descriptor", `names(JSON.parse(JSON.stringify(proxy({}, { getOwnPropertyDescriptor: churnDesc }))))`, keys8},
		{"spread target", `names({ ...proxy(churnTarget(), {}) })`, keys8},
		{"for-in prototype", `(() => { const out = []; for (const k in proxy(churnTarget(), { ownKeys: () => [], getPrototypeOf: () => ({ [fresh('p')]: 1 }) })) out.push(k.slice(0, 4)); return out.join(); })()`, "keyp"},
		{"field define", `(() => { const p = proxy(churnTarget(), { defineProperty: () => true }); class B { constructor() { return p; } } class D extends B { [fresh('f')] = 1; } new D(); return 'ok'; })()`, "ok"},
		{"spread trap result", `names({ ...proxy({}, { ownKeys() { return { length: 3, get 0() { return fresh(0); }, get 1() { churn(); return fresh(1); }, get 2() { return fresh(2); } }; } }) })`, "key0,key1,key2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, err := New()
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			v, err := r.RunScript("keys.js", `
function churn() {
	for (let round = 0; round < 6; round++) {
		let a = [];
		for (let k = 0; k < 20000; k++) a.push({ s: ['junk', k, 'x'.repeat(30)].join('') });
	}
}
const fresh = (i) => ['key', i, 'x'.repeat(30)].join('');
const churnDesc = (t, k) => { churn(); return { value: 1, enumerable: true, configurable: true }; };
const proxy = (target, traps) => new Proxy(target, {
	ownKeys() { return Array.from({ length: 8 }, (_, i) => fresh(i)); },
	getOwnPropertyDescriptor() { return { value: 1, enumerable: true, configurable: true }; },
	get() { return 1; },
	...traps,
});
const churnTarget = () => new Proxy({}, {
	isExtensible() { churn(); return true; },
	getOwnPropertyDescriptor() { churn(); return undefined; },
});
const names = (o) => Object.keys(o).map((k) => k.slice(0, 4)).join();
`+tc.expr)
			if err != nil {
				t.Fatal(err)
			}
			if got := v.String(); got != tc.want {
				t.Fatalf("got %q\nwant %q", got, tc.want)
			}
		})
	}
}
