package runtime

import "testing"

// TestPrivateFieldArrowThis: an arrow in a private field's initializer takes `this` from the
// instance being initialized, as one in a public field does, wherever the class is declared. The
// constructor the initializer is prepended to must expose its `this` for the arrow; when it did not,
// the arrow found an enclosing function's (node's diagnostics_channel WeakRefMap, whose
// FinalizationRegistry callback is such an arrow, deleted from undefined).
func TestPrivateFieldArrowThis(t *testing.T) {
	for _, tc := range []struct{ name, src string }{
		{"in an arrow", `const mk = () => { class C { #h = () => this; p() { return this.#h(); } } return new C(); };
			const o = mk(); o.p() === o`},
		{"derived, in a function", `const mk = function () { class B {} class C extends B { #h = () => this; p() { return this.#h(); } } return new C(); };
			const o = mk(); o.p() === o`},
		{"called detached", `const mk = () => { class C { #h = () => this; get h() { return this.#h; } } return new C(); };
			const o = mk(); const f = o.h; f() === o`},
		{"nested arrow", `const mk = () => { class C { #h = () => () => this; p() { return this.#h()(); } } return new C(); };
			const o = mk(); o.p() === o`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := evalStr(t, tc.src); got != "true" {
				t.Errorf("got %s", got)
			}
		})
	}
}
