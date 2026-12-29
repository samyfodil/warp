//go:build amd64 || arm64

package runtime

import "testing"

// A derived class's instances have room in the cell for the fields its class chain stores.
func TestDerivedInstanceCapacity(t *testing.T) {
	defer SetShapesForTest(true)()
	const src = `
		class A { constructor() { this.a = 1; this.b = 2; this.c = 3; this.d = 4; this.e = 5; this.f = 6; this.g = 7; this.h = 8; } }
		class B extends A { constructor() { super(); this.i = 9; this.j = 10; } }
		class C extends B { constructor() { super(); this.k = 11; } }
		var x, y;
		for (var r = 0; r < 100; r++) { x = new B(); y = new C(); }
		var s = x.a + x.j + y.a + y.k;`
	for _, native := range []bool{false, true} {
		v := shapeVM(t, src, native)
		for name, want := range map[string]int{"x": 10, "y": 11} {
			o, err := v.getMember(v.GlobalThis().Ref(), name)
			if err != nil {
				t.Fatal(err)
			}
			if got := v.directCap(o.Ref()); got != want {
				t.Fatalf("native %v: %s has a direct capacity of %d, want %d", native, name, got, want)
			}
		}
	}
}
