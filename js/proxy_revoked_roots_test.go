package js

import "testing"

// TestProxyRevokedMidOperation copies, serializes, enumerates, sets on and locks proxies whose trap
// revokes the proxy partway through the operation, while the target's traps then run JS that
// allocates enough to collect. Each later step reads the proxy's handler again and throws, as V8
// does: the revoked handler, which nothing holds any more, is never used.
func TestProxyRevokedMidOperation(t *testing.T) {
	revoked := func(trap string) string {
		return "TypeError: Cannot perform '" + trap + "' on a proxy that has been revoked"
	}
	for _, tc := range []struct{ name, expr, want string }{
		{"spread", `Object.keys({ ...revocable(churnTarget(), keysRevoke) }).join()`, revoked("getOwnPropertyDescriptor")},
		{"rest", `(() => { const { ...r } = revocable(churnTarget(), keysRevoke); return Object.keys(r).join(); })()`, revoked("getOwnPropertyDescriptor")},
		{"stringify", `JSON.stringify(revocable(churnTarget(), keysRevoke))`, revoked("getOwnPropertyDescriptor")},
		{"keys", `Object.keys(revocable(churnTarget(), keysRevoke)).join()`, revoked("getOwnPropertyDescriptor")},
		{"for-in keys", `forIn(revocable(churnTarget(), keysRevoke))`, revoked("getPrototypeOf")},
		{"for-in visit", `forIn(revocable(churnTarget(), descRevoke))`, revoked("getPrototypeOf")},
		{"set", `(() => { const p = revocable(churnTarget(), descRevoke); p.x = 1; return 'set'; })()`, revoked("defineProperty")},
		{"lookupGetter", `Object.prototype.__lookupGetter__.call(revocable(churnTarget(), descRevoke), 'x')`, revoked("getPrototypeOf")},
		{"seal", `Object.seal(revocable({ a: 1, b: 2 }, keysRevoke))`, revoked("defineProperty")},
		{"freeze", `Object.freeze(revocable({ a: 1, b: 2 }, (rv) => ({ getOwnPropertyDescriptor(t, k) { rv(); return Reflect.getOwnPropertyDescriptor(t, k); } })))`, revoked("defineProperty")},
		{"stack setter", `Object.getOwnPropertyDescriptor(Error.prototype, 'stack').set.call(revocable(churnTarget(), descRevoke), 's')`, revoked("defineProperty")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, err := New()
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			v, err := r.RunScript("revoked.js", `
function churn() {
	for (let round = 0; round < 6; round++) {
		let a = [];
		for (let k = 0; k < 20000; k++) a.push({ s: ['junk', k, 'x'.repeat(30)].join('') });
	}
}
function revocable(target, traps) {
	const box = {};
	const r = Proxy.revocable(target, traps(() => box.revoke()));
	box.revoke = r.revoke;
	return r.proxy;
}
const churnTarget = (own = {}) => new Proxy(own, {
	ownKeys(t) { churn(); return Reflect.ownKeys(t); },
	getOwnPropertyDescriptor(t, k) { churn(); return Reflect.getOwnPropertyDescriptor(t, k); },
});
const keysRevoke = (rv) => ({ ownKeys() { rv(); return ['a', 'b']; } });
const descRevoke = (rv) => ({ ownKeys: () => ['a'], getOwnPropertyDescriptor() { rv(); return undefined; } });
const forIn = (o) => { const out = []; for (const k in o) out.push(k); return out.join(); };
const tryIt = (f) => { try { return String(f()); } catch (e) { return e.constructor.name + ': ' + e.message; } };
tryIt(() => `+tc.expr+`)`)
			if err != nil {
				t.Fatal(err)
			}
			if got := v.String(); got != tc.want {
				t.Fatalf("got %q\nwant %q", got, tc.want)
			}
		})
	}
}
