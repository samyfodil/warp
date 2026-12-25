package js

import "testing"

// TestInstanceofPrototypeSurvivesCollection tests an object against a constructor whose prototype a
// proxy's get trap makes fresh, with no @@hasInstance so the operator walks the chain itself, through
// a getPrototypeOf trap that allocates enough to collect and then makes a long chain of new objects:
// the prototype, which only the walk holds, must live through the trap, or a new object can take its
// cell and the test answers true.
func TestInstanceofPrototypeSurvivesCollection(t *testing.T) {
	r, err := New()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	v, err := r.RunScript("instanceof.js", `
function churn() {
	for (let round = 0; round < 6; round++) {
		let a = [];
		for (let k = 0; k < 20000; k++) a.push({ s: ['junk', k, 'x'.repeat(40)].join('-') });
	}
}
const C = new Proxy(function () {}, {
	get(t, k) {
		if (k === Symbol.hasInstance) return undefined;
		return k === 'prototype' ? {} : Reflect.get(t, k);
	},
});
const o = new Proxy({}, {
	getPrototypeOf() {
		churn();
		let p = null;
		for (let i = 0; i < 100000; i++) p = Object.create(p);
		return p;
	},
});
let hits = 0;
for (let i = 0; i < 40; i++) if (o instanceof C) hits++;
hits`)
	if err != nil {
		t.Fatal(err)
	}
	if got := v.String(); got != "0" {
		t.Fatalf("o instanceof C was true %s times in 40, want never", got)
	}
}
