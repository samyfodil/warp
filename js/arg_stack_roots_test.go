package js

import "testing"

// TestArgumentStackSurvivesCollection calls and constructs a proxy whose apply or construct trap is a
// proxy too, which reads its own apply trap through a getter that allocates enough to collect. The
// argument array the outer proxy made for its trap is held by the argument stack alone until the
// trap's frame takes it, and must live through it.
func TestArgumentStackSurvivesCollection(t *testing.T) {
	for _, tc := range []struct{ name, expr string }{
		{"apply", `new Proxy(function () {}, { apply: trapOf((t, th, a) => a[2][0].v) })({ v: 'ok' })`},
		{"construct", `new (new Proxy(function () {}, { construct: trapOf((t, th, a) => ({ v: a[1][0].v })) }))({ v: 'ok' }).v`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, err := New()
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			v, err := r.RunScript("args.js", `
function churn() {
	for (let round = 0; round < 6; round++) {
		let a = [];
		for (let k = 0; k < 20000; k++) a.push({ x: 'junk' + k });
	}
}
const trapOf = (fn) => new Proxy(function () {}, { get apply() { churn(); return fn; } });
`+tc.expr)
			if err != nil {
				t.Fatal(err)
			}
			if got := v.String(); got != "ok" {
				t.Fatalf("got %q, want %q", got, "ok")
			}
		})
	}
}
