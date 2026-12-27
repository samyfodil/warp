package js

import "testing"

// TestCalledProxyTargetSurvivesCollection calls a proxy that only Go holds, one a handler's apply
// getter made, and constructs one that only Go holds, a super constructor its construct getter drops
// from the class. Each getter allocates enough to collect: the proxy's target, held by the call alone
// after its trap's lookup, must live through it.
func TestCalledProxyTargetSurvivesCollection(t *testing.T) {
	for _, tc := range []struct{ name, src string }{
		{"apply", `
new Proxy(function () {}, {
	get apply() {
		const f = function () {};
		f.tag = 'ok';
		return new Proxy(f, { get apply() { churn(); return (t) => t.tag; } });
	},
})()`},
		{"construct", `
function mk() {
	const f = function () { this.v = 'ok'; };
	f.prototype = null;
	class B extends new Proxy(f, { get construct() { Object.setPrototypeOf(B, Function.prototype); churn(); return undefined; } }) {
		constructor() { super(); }
	}
	return B;
}
new (mk())().v`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, err := New()
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			v, err := r.RunScript("proxycall.js", `
function churn() {
	for (let round = 0; round < 6; round++) {
		let a = [];
		for (let k = 0; k < 20000; k++) a.push({ x: 'junk' + k });
	}
}
`+tc.src)
			if err != nil {
				t.Fatal(err)
			}
			if got := v.String(); got != "ok" {
				t.Fatalf("got %q, want %q", got, "ok")
			}
		})
	}
}
