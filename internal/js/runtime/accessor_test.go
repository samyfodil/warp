package runtime

// Tests for accessor (getter/setter) properties via Object.defineProperty and descriptor reflection.

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

func TestRunAccessors(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		// A getter runs on read, with `this` = the receiver.
		{"getter runs", `var o = {}; Object.defineProperty(o, "x", {get: function () { return 42; }}); o.x`, 42},
		{"getter sees this", `var o = {base: 5}; Object.defineProperty(o, "x", {get: function () { return this.base + 1; }}); o.x`, 6},
		{"getter with no setter, write ignored (sloppy)", `var o = {}; Object.defineProperty(o, "x", {get: function () { return 9; }}); o.x = 100; o.x`, 9},

		// A setter runs on write, with `this` = the receiver and the value as its argument.
		{"setter runs", `var o = {v: 0}; Object.defineProperty(o, "x", {set: function (val) { this.v = val * 2; }}); o.x = 21; o.v`, 42},
		{"getter + setter pair", `var o = {}; var store = 0; Object.defineProperty(o, "x", {get: function () { return store; }, set: function (v) { store = v + 1; }}); o.x = 10; o.x`, 11},

		// Inherited accessors work: a getter on the prototype runs with this = the instance.
		{"inherited getter", `function A() {} Object.defineProperty(A.prototype, "x", {get: function () { return this.n * 10; }}); var a = new A(); a.n = 4; a.x`, 40},
		{"inherited setter fires (no own shadow)", `function A() {} var sink = 0; Object.defineProperty(A.prototype, "x", {set: function (v) { sink = v; }}); var a = new A(); a.x = 7; sink`, 7},

		// getOwnPropertyDescriptor reports an accessor descriptor.
		{"descriptor reports get/set", `var o = {}; var g = function () {}; Object.defineProperty(o, "x", {get: g, enumerable: true, configurable: true}); var d = Object.getOwnPropertyDescriptor(o, "x"); (d.get === g && d.set === undefined && d.enumerable === true && d.configurable === true && d.value === undefined) ? 1 : 0`, 1},

		// A redefine that omits get preserves the existing getter.
		{"redefine preserves omitted accessor half", `var o = {}; Object.defineProperty(o, "x", {get: function () { return 3; }, configurable: true}); Object.defineProperty(o, "x", {set: function () {}}); Object.getOwnPropertyDescriptor(o, "x").get() `, 3},

		// Accessors are non-enumerable here (not requested) -> not in keys; and delete works.
		{"accessor delete (configurable)", `var o = {}; Object.defineProperty(o, "x", {get: function () { return 1; }, configurable: true}); (delete o.x) === true && Object.getOwnPropertyDescriptor(o, "x") === undefined ? 1 : 0`, 1},

		// Mixing value and get is a TypeError.
		{"value+get is TypeError", `var r = 0; try { Object.defineProperty({}, "x", {value: 1, get: function () {}}); } catch (e) { if (e instanceof TypeError) r = 1; } r`, 1},

		// Object-literal accessor syntax.
		{"literal getter", `var o = {get x() { return 7; }}; o.x`, 7},
		{"literal getter sees this", `var o = {n: 4, get dbl() { return this.n * 2; }}; o.dbl`, 8},
		{"literal setter", `var o = {v: 0, set x(val) { this.v = val + 1; }}; o.x = 10; o.v`, 11},
		{"literal get+set same key", `var o = {_v: 0, get x() { return this._v; }, set x(val) { this._v = val * 3; }}; o.x = 4; o.x`, 12},
		{"literal accessor mixed with data", `var o = {a: 5, get b() { return this.a + 1; }}; o.a + o.b`, 11},
		{"literal accessor is enumerable", `var o = {get x() { return 1; }}; Object.keys(o).length`, 1},
		{"literal accessor descriptor", `var o = {get x() { return 1; }}; var d = Object.getOwnPropertyDescriptor(o, "x"); (typeof d.get === "function" && d.set === undefined && d.enumerable === true && d.configurable === true) ? 1 : 0`, 1},

		// Computed accessor keys: { get [expr]() {…} } / { set [expr](v) {…} }.
		{"computed getter key", `var k = "x"; var o = {get [k]() { return 9; }}; o.x`, 9},
		{"computed setter key", `var k = "v"; var o = {set [k](val) { this.stored = val; }}; o.v = 5; o.stored`, 5},
		{"computed get+set same key", `var k = "p"; var o = {_v: 0, get [k]() { return this._v; }, set [k](val) { this._v = val + 1; }}; o.p = 7; o.p`, 8},
		{"computed key from expression", `var o = {get ["a" + "b"]() { return 3; }}; o.ab`, 3},
		{"computed numeric key ToString", `var o = {get [1 + 1]() { return 42; }}; o["2"]`, 42},
		{"computed accessor enumerable", `var k = "x"; var o = {get [k]() { return 1; }}; Object.keys(o).length`, 1},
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
