package js

import "testing"

// TestCallArgumentsSurviveCollection passes values that live in Go alone to a callee that runs script
// before its frame takes them: a thenable job's then gets the resolving functions it made, a reaction
// gives its capability's resolve or reject what the handler answered or threw, a promise resolved
// with what a handler or an async function answered looks up its then, and a lone f(...x) reads x's
// own elements. Each callee, or the answer,
// is a proxy whose handler reads its trap through a getter that allocates enough to collect (and
// empties x), after enough throws a builtin catches that the sites of earlier ones keep no thrown
// value: the values must live through it.
func TestCallArgumentsSurviveCollection(t *testing.T) {
	for _, tc := range []struct{ name, src, want string }{
		{"thenable job", `
Promise.resolve({ then: proxyOf((t, th, a) => a[0]({ v: 'resolved' })) }).then((o) => { globalThis.out = o.v; });
`, "resolved"},
		{"capability resolve", `
P.resolve(1).then(() => ({ v: 'resolved' })).then((o) => { globalThis.out = o.v; });
`, "resolved"},
		{"capability reject", `
P.resolve(1).then(() => { throw { v: 'resolved' }; }).catch((o) => { globalThis.out = o.v; });
`, "resolved"},
		{"handler answer", `
Promise.resolve(1).then(() => new Proxy({ v: 'resolved' }, getV)).then((o) => { globalThis.out = o.v; });
`, "resolved"},
		{"async answer", `
(async () => new Proxy({ v: 'resolved' }, getV))().then((o) => { globalThis.out = o.v; });
`, "resolved"},
		{"lone spread", `
const args = [];
for (let i = 0; i < 8; i++) args.push({ x: 'item' + i });
const p = new Proxy(function () {}, {
	get apply() { args.length = 0; churn(); return (t, th, a) => a.map((o) => o.x).join(); },
});
globalThis.out = p(...args);
`, "item0,item1,item2,item3,item4,item5,item6,item7"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, err := New()
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			if _, err := r.RunScript("call.js", `
function churn() {
	for (let i = 0; i < 10; i++) new Promise(() => { throw i; }).catch(() => {});
	for (let round = 0; round < 6; round++) {
		let a = [];
		for (let k = 0; k < 20000; k++) a.push({ x: 'junk' + k });
	}
}
const proxyOf = (fn) => new Proxy(function () {}, { get apply() { churn(); return fn; } });
const getV = { get get() { churn(); return (t, k) => (k === 'v' ? t.v : undefined); } };
class P extends Promise {
	constructor(ex) {
		super((res, rej) => ex(proxyOf((t, th, a) => res(a[0])), proxyOf((t, th, a) => rej(a[0]))));
	}
}
`+tc.src); err != nil {
				t.Fatal(err)
			}
			if err := r.RunJobs(); err != nil {
				t.Fatal(err)
			}
			v, err := r.RunScript("out.js", `globalThis.out`)
			if err != nil {
				t.Fatal(err)
			}
			if got := v.String(); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}
