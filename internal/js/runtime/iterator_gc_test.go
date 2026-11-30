package runtime

import "testing"

// TestRestDrainSurvivesCollection: `[a, ...rest] = it` drains the iterator into a fresh array in Go
// (OpIterToArray), calling next() for every element; a next() that collects, a user method or a
// generator's, leaves the array and the elements already in it intact.
//
// Ablate: drop iterToArray's holdRoots -- the sweep frees the rest array under the drain, which then
// writes into reused memory (an uncaught exception, or a corrupt heap).
func TestRestDrainSurvivesCollection(t *testing.T) {
	for name, src := range map[string]string{
		"user next": `var it = { i: 0, [Symbol.iterator]() { return this; }, next() { churn(); return this.i < 3 ? { value: { k: "x" + this.i++ }, done: false } : { done: true }; } };
			var [a, ...rest] = it;`,
		"generator": `function* g() { yield { k: "x0" }; churn(); yield { k: "x1" }; churn(); yield { k: "x2" }; }
			var [a, ...rest] = g();`,
	} {
		t.Run(name, func(t *testing.T) {
			v := finRegVM(t, finRegChurn+src)
			if got := finRegProbe(t, v, `rest.length + ":" + rest[0].k + "," + rest[1].k`); got != "2:x1,x2" {
				t.Errorf("rest = %q, want 2:x1,x2", got)
			}
		})
	}
}
