package runtime

// Tests for the property-descriptor reflection built-ins (Object.defineProperty / etc.) and
// their interaction with the per-property attribute flags.

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

func TestRunPropertyDescriptors(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		{"defineProperty sets value", `var o = {}; Object.defineProperty(o, "x", {value: 5, writable: true}); o.x`, 5},
		{"defineProperty returns O", `var o = {}; Object.defineProperty(o, "x", {value: 1}) === o ? 1 : 0`, 1},
		// A bare {value} defaults every attribute to false → non-configurable, so delete fails.
		{"defineProperty defaults non-configurable", `var o = {}; Object.defineProperty(o, "x", {value: 5}); (delete o.x) === false && o.x === 5 ? 1 : 0`, 1},
		{"configurable allows delete", `var o = {}; Object.defineProperty(o, "x", {value: 5, configurable: true}); (delete o.x) === true ? 1 : 0`, 1},

		{"getOwnPropertyDescriptor data", `var o = {}; Object.defineProperty(o, "x", {value: 7, writable: false, enumerable: false, configurable: true}); var d = Object.getOwnPropertyDescriptor(o, "x"); (d.value === 7 && d.writable === false && d.enumerable === false && d.configurable === true) ? 1 : 0`, 1},
		{"descriptor of an ordinary property", `var o = {a: 1}; var d = Object.getOwnPropertyDescriptor(o, "a"); (d.value === 1 && d.writable && d.enumerable && d.configurable) ? 1 : 0`, 1},
		{"getOwnPropertyDescriptor absent", `Object.getOwnPropertyDescriptor({}, "nope") === undefined ? 1 : 0`, 1},

		{"redefine preserves omitted attrs", `var o = {}; Object.defineProperty(o, "x", {value: 1, writable: true, configurable: true}); Object.defineProperty(o, "x", {enumerable: true}); var d = Object.getOwnPropertyDescriptor(o, "x"); (d.value === 1 && d.writable === true && d.configurable === true && d.enumerable === true) ? 1 : 0`, 1},

		{"defineProperties", `var o = {}; Object.defineProperties(o, {a: {value: 1, enumerable: true}, b: {value: 2}}); o.a + o.b`, 3},

		// writable enforcement (sloppy: the write is silently ignored).
		{"non-writable ignores assignment", `var o = {}; Object.defineProperty(o, "x", {value: 1, writable: false}); o.x = 5; o.x`, 1},
		{"writable allows assignment", `var o = {}; Object.defineProperty(o, "x", {value: 1, writable: true}); o.x = 5; o.x`, 5},
		{"non-enumerable not in keys", `var o = {a: 1}; Object.defineProperty(o, "h", {value: 2}); Object.keys(o).length`, 1},
		{"propertyIsEnumerable true", `({a: 1}).propertyIsEnumerable("a") ? 1 : 0`, 1},
		{"propertyIsEnumerable false", `var o = {}; Object.defineProperty(o, "h", {value: 1}); o.propertyIsEnumerable("h") ? 0 : 1`, 1},
		{"propertyIsEnumerable absent", `({}).propertyIsEnumerable("nope") ? 0 : 1`, 1},

		{"getOwnPropertyNames includes non-enumerable", `var o = {a: 1}; Object.defineProperty(o, "h", {value: 2}); Object.getOwnPropertyNames(o).length`, 2},

		{"Object.create links prototype", `var p = {greet: 1}; var o = Object.create(p); o.greet === 1 && Object.getPrototypeOf(o) === p ? 1 : 0`, 1},
		{"Object.create(null)", `var o = Object.create(null); Object.getPrototypeOf(o) === null ? 1 : 0`, 1},
		{"Object.create with props", `var o = Object.create({}, {x: {value: 8}}); o.x`, 8},
		{"setPrototypeOf", `var o = {}; var p = {v: 9}; Object.setPrototypeOf(o, p); o.v`, 9},

		// Accessor descriptors: see accessor_test.go.
		{"accessor descriptor works", `var o = {}; Object.defineProperty(o, "x", {get: function () { return 5; }}); o.x`, 5},

		// Error paths.
		{"defineProperty on non-object throws TypeError", `var r = 0; try { Object.defineProperty(5, "x", {value: 1}); } catch (e) { if (e instanceof TypeError) r = 1; } r`, 1},
		{"bad descriptor throws TypeError", `var r = 0; try { Object.defineProperty({}, "x", 5); } catch (e) { if (e instanceof TypeError) r = 1; } r`, 1},
	}
	runDescriptorCases(t, cases)
}

// TestRunRedefineValidation covers ValidateAndApplyPropertyDescriptor: redefining a non-configurable
// property in a way the spec forbids throws a TypeError; the legal redefines still succeed.
func TestRunRedefineValidation(t *testing.T) {
	// nonConf installs a bare {value} (every attribute false → non-configurable, non-writable).
	throws := func(redefine string) string {
		return `var o = {}; Object.defineProperty(o, "x", {value: 1}); var r = 0; try { ` + redefine + ` } catch (e) { if (e instanceof TypeError) r = 1; } r`
	}
	cases := []struct {
		name string
		src  string
		want float64
	}{
		// Illegal redefines of a non-configurable property → TypeError.
		{"cannot make configurable", throws(`Object.defineProperty(o, "x", {configurable: true});`), 1},
		{"cannot flip enumerable", throws(`Object.defineProperty(o, "x", {enumerable: true});`), 1},
		{"cannot make writable", throws(`Object.defineProperty(o, "x", {writable: true});`), 1},
		{"cannot change non-writable value", throws(`Object.defineProperty(o, "x", {value: 2});`), 1},
		{"cannot turn data into accessor", throws(`Object.defineProperty(o, "x", {get: function () { return 2; }});`), 1},

		// Legal redefines of a non-configurable property → no throw, the change applies.
		{"same value is allowed", `var o = {}; Object.defineProperty(o, "x", {value: 1}); Object.defineProperty(o, "x", {value: 1}); o.x`, 1},
		{"redefine writable-but-non-config value", `var o = {}; Object.defineProperty(o, "x", {value: 1, writable: true}); Object.defineProperty(o, "x", {value: 9}); o.x`, 9},
		{"can make a writable prop non-writable", `var o = {}; Object.defineProperty(o, "x", {value: 1, writable: true}); Object.defineProperty(o, "x", {writable: false}); o.x = 5; o.x`, 1},

		// A configurable property can be redefined freely, including data <-> accessor.
		{"configurable allows reconfigure", `var o = {}; Object.defineProperty(o, "x", {value: 1, configurable: true}); Object.defineProperty(o, "x", {get: function () { return 7; }}); o.x`, 7},
		{"configurable allows enumerable flip", `var o = {}; Object.defineProperty(o, "x", {value: 1, configurable: true, enumerable: false}); Object.defineProperty(o, "x", {enumerable: true}); o.propertyIsEnumerable("x") ? 1 : 0`, 1},

		// Non-configurable accessor: get/set are locked.
		{"cannot change a locked getter", `var o = {}; var g = function () { return 1; }; Object.defineProperty(o, "x", {get: g}); var r = 0; try { Object.defineProperty(o, "x", {get: function () { return 2; }}); } catch (e) { if (e instanceof TypeError) r = 1; } r`, 1},
		{"resetting the same getter is allowed", `var o = {}; var g = function () { return 4; }; Object.defineProperty(o, "x", {get: g}); Object.defineProperty(o, "x", {get: g}); o.x`, 4},
	}
	runDescriptorCases(t, cases)
}

// runDescriptorCases runs each {src→want number} case on a fresh VM with the built-ins installed.
func runDescriptorCases(t *testing.T, cases []struct {
	name string
	src  string
	want float64
}) {
	t.Helper()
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
