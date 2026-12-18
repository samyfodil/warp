package js

import "testing"

// ArrayIterationIntact holds in a new runtime and stops holding once a script patches
// %Array.prototype%[@@iterator] or %ArrayIteratorPrototype%.next, gives an iterator a return method,
// or reparents %ArrayIteratorPrototype%; a script that touches none of them leaves it.
func TestArrayIterationIntact(t *testing.T) {
	r := newRT(t)
	must(t)(r.RunString(`const a = [1, 2]; for (const x of a) {} [...a]; Array.prototype.foo = 1; a.next = 2;`))
	if !r.ArrayIterationIntact() {
		t.Fatal("ArrayIterationIntact false with the protocol untouched")
	}
	for _, patch := range []string{
		`Array.prototype[Symbol.iterator] = Array.prototype[Symbol.iterator]`,
		`const it = Object.getPrototypeOf([][Symbol.iterator]()); it.next = it.next`,
		`Object.getPrototypeOf(Object.getPrototypeOf([][Symbol.iterator]())).return = () => ({})`,
		`Object.prototype.return = () => ({})`,
		`Object.setPrototypeOf(Object.getPrototypeOf([][Symbol.iterator]()), { return() { return {}; } })`,
	} {
		r := newRT(t)
		must(t)(r.RunString(patch))
		if r.ArrayIterationIntact() {
			t.Errorf("ArrayIterationIntact true after %s", patch)
		}
	}
}
