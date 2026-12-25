package js

import "testing"

// TestForwardedArgumentsSurviveCollection forwards an argument list to a proxy whose handler reads
// its trap through a getter, or constructs with a new.target proxy whose prototype read runs JS.
// That JS empties the array the list came from and allocates enough to collect: the list, held by
// the forwarding builtin alone until a callee frame takes it, must live through it.
func TestForwardedArgumentsSurviveCollection(t *testing.T) {
	for _, tc := range []struct{ name, call string }{
		{"Reflect.apply", `Reflect.apply(p, null, args)`},
		{"Function.prototype.apply", `Function.prototype.apply.call(p, null, args)`},
		{"Function.prototype.call", `p.call(null, ...args)`},
		{"Reflect.construct", `Reflect.construct(p, args).v`},
		{"Reflect.construct new.target", `Reflect.construct(function (...a) { this.v = join(a); }, args, nt).v`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, err := New()
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			v, err := r.RunScript("forward.js", `
const args = [];
for (let i = 0; i < 8; i++) args.push({ x: 'item' + i });
function churn() {
	for (let round = 0; round < 6; round++) {
		let a = [];
		for (let k = 0; k < 20000; k++) a.push({ x: 'junk' + k });
	}
}
const join = (a) => Array.prototype.map.call(a, (o) => o.x).join();
const handler = {
	get apply() { args.length = 0; churn(); return (t, th, a) => join(a); },
	get construct() { args.length = 0; churn(); return (t, a) => ({ v: join(a) }); },
};
const p = new Proxy(function () {}, handler);
const nt = new Proxy(function () {}, {
	get(t, k) { if (k === 'prototype') { args.length = 0; churn(); } return t[k]; },
});
`+tc.call)
			if err != nil {
				t.Fatal(err)
			}
			const want = "item0,item1,item2,item3,item4,item5,item6,item7"
			if got := v.String(); got != want {
				t.Fatalf("got %q\nwant %q", got, want)
			}
		})
	}
}
