package runtime

// Tests for Object.preventExtensions / seal / freeze and the matching isExtensible / isSealed /
// isFrozen predicates — the object-level [[Extensible]] flag (value.ObjNonExtensible) plus the
// per-property configurable/writable flips seal and freeze perform.

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

func TestRunExtensibility(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		// preventExtensions: no new own property; existing ones unaffected.
		{"isExtensible default", `Object.isExtensible({}) ? 1 : 0`, 1},
		{"preventExtensions returns O", `var o = {}; Object.preventExtensions(o) === o ? 1 : 0`, 1},
		{"isExtensible after preventExtensions", `var o = {}; Object.preventExtensions(o); Object.isExtensible(o) ? 0 : 1`, 1},
		{"preventExtensions blocks add (silent)", `var o = {a: 1}; Object.preventExtensions(o); o.b = 2; (o.b === undefined && o.a === 1) ? 1 : 0`, 1},
		{"preventExtensions keeps writable", `var o = {a: 1}; Object.preventExtensions(o); o.a = 5; o.a`, 5},
		{"preventExtensions keeps deletable", `var o = {a: 1}; Object.preventExtensions(o); (delete o.a) === true ? 1 : 0`, 1},

		// seal: non-extensible + every own property non-configurable; values stay writable.
		{"seal returns O", `var o = {}; Object.seal(o) === o ? 1 : 0`, 1},
		{"isSealed default false", `Object.isSealed({a: 1}) ? 0 : 1`, 1},
		{"isSealed after seal", `var o = {a: 1}; Object.seal(o); Object.isSealed(o) ? 1 : 0`, 1},
		{"seal blocks delete", `var o = {a: 1}; Object.seal(o); (delete o.a) === false && o.a === 1 ? 1 : 0`, 1},
		{"seal blocks add", `var o = {a: 1}; Object.seal(o); o.b = 2; o.b === undefined ? 1 : 0`, 1},
		{"seal keeps writable", `var o = {a: 1}; Object.seal(o); o.a = 9; o.a`, 9},
		{"sealed not frozen (still writable)", `var o = {a: 1}; Object.seal(o); Object.isFrozen(o) ? 0 : 1`, 1},

		// freeze: non-extensible + non-configurable + non-writable data props.
		{"freeze returns O", `var o = {}; Object.freeze(o) === o ? 1 : 0`, 1},
		{"isFrozen default false", `Object.isFrozen({a: 1}) ? 0 : 1`, 1},
		{"isFrozen after freeze", `var o = {a: 1}; Object.freeze(o); Object.isFrozen(o) ? 1 : 0`, 1},
		{"freeze blocks write", `var o = {a: 1}; Object.freeze(o); o.a = 5; o.a`, 1},
		{"freeze blocks add", `var o = {a: 1}; Object.freeze(o); o.b = 2; o.b === undefined ? 1 : 0`, 1},
		{"freeze blocks delete", `var o = {a: 1}; Object.freeze(o); (delete o.a) === false ? 1 : 0`, 1},
		{"frozen is also sealed", `var o = {a: 1}; Object.freeze(o); Object.isSealed(o) ? 1 : 0`, 1},
		{"empty frozen object", `Object.isFrozen(Object.freeze({})) ? 1 : 0`, 1},
		{"empty sealed object", `Object.isSealed(Object.seal({})) ? 1 : 0`, 1},

		// Accessor properties: freeze clears configurable (no writable to clear); the getter still runs.
		{"freeze keeps getter working", `var o = {get x() { return 7; }}; Object.freeze(o); o.x`, 7},
		{"frozen accessor object isFrozen", `var o = {get x() { return 1; }}; Object.freeze(o); Object.isFrozen(o) ? 1 : 0`, 1},

		// Object.defineProperty cannot ADD to a non-extensible object — it throws TypeError (unlike a
		// silent ordinary assignment).
		{"defineProperty add to non-extensible throws", `var o = {}; Object.preventExtensions(o); var r = 0; try { Object.defineProperty(o, "x", {value: 1}); } catch (e) { if (e instanceof TypeError) r = 1; } r`, 1},
		{"defineProperty redefine existing on sealed", `var o = {a: 1}; Object.seal(o); Object.defineProperty(o, "a", {value: 2}); o.a`, 2},

		// Non-object arguments: mutators pass through, predicates report the vacuous truth.
		{"isExtensible(primitive) false", `Object.isExtensible(5) ? 0 : 1`, 1},
		{"isSealed(primitive) true", `Object.isSealed(5) ? 1 : 0`, 1},
		{"isFrozen(primitive) true", `Object.isFrozen("s") ? 1 : 0`, 1},
		{"freeze(primitive) returns it", `Object.freeze(5) === 5 ? 1 : 0`, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := mem.New(1<<20, 1<<16)
			v := loadVM(t, m, tc.src)
			if err := v.InstallBuiltins(); err != nil {
				t.Fatalf("InstallBuiltins: %v", err)
			}
			got, err := v.Run()
			if err != nil {
				t.Fatalf("run %q: %v", tc.src, err)
			}
			wantNumber(t, tc.src, got, tc.want)
		})
	}
}
