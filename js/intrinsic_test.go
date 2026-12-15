package js

import "testing"

// Intrinsic answers the realm's own intrinsics, unaffected by what scripts did to the globals.
func TestIntrinsic(t *testing.T) {
	r := newRT(t)
	want, err := r.RunString(`
		const p = Object.getPrototypeOf(Object.getPrototypeOf(async function* () {}).prototype);
		globalThis.Error = function () {};
		p`)
	if err != nil {
		t.Fatal(err)
	}
	for name, src := range map[string]string{
		"AsyncIteratorPrototype":          "",
		"IteratorPrototype":               `Object.getPrototypeOf(Object.getPrototypeOf([][Symbol.iterator]()))`,
		"ArrayPrototype":                  `Array.prototype`,
		"ErrorPrototype":                  `Object.getPrototypeOf(RangeError.prototype)`,
		"ArrayProto_values":               `Array.prototype.values`,
		"AsyncFunctionPrototype":          `Object.getPrototypeOf(async function () {})`,
		"AsyncGeneratorFunctionPrototype": `Object.getPrototypeOf(async function* () {})`,
	} {
		w := want
		if src != "" {
			if w, err = r.RunString(src); err != nil {
				t.Fatal(err)
			}
		}
		got, err := r.Intrinsic(name)
		if err != nil {
			t.Fatal(err)
		}
		if !got.SameAs(w) {
			t.Errorf("Intrinsic(%q) is not the realm's", name)
		}
	}
	if v, err := r.Intrinsic("Nope"); err != nil || !v.IsUndefined() {
		t.Errorf("Intrinsic(Nope) = %v, %v; want undefined", v, err)
	}
}
