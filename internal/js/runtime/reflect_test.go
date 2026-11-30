package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// runStd runs src on a fresh VM with the standard library installed, returning the completion value.
func runStd(t *testing.T, src string) value.Value {
	t.Helper()
	m := mem.New(1<<20, 1<<16)
	v := loadVM(t, m, src)
	if err := v.InstallBuiltins(); err != nil {
		t.Fatalf("InstallBuiltins: %v", err)
	}
	got, err := v.Run()
	if err != nil {
		t.Fatalf("run %q: %v", src, err)
	}
	return got
}

func TestReflect(t *testing.T) {
	num := []struct {
		src  string
		want float64
	}{
		{`Reflect.get({a: 5}, "a")`, 5},
		{`var o = {}; Reflect.set(o, "b", 3); o.b`, 3},
		{`Reflect.ownKeys({x: 1, y: 2, z: 3}).length`, 3},
		{`var o = {a: 1}; Reflect.defineProperty(o, "c", {value: 9, enumerable: true}); o.c`, 9},
		{`Reflect.apply(function(a, b){ return a + b + this.k; }, {k: 100}, [2, 3])`, 105},
		{`function C(x){ this.x = x; } Reflect.construct(C, [7]).x`, 7},
	}
	for _, c := range num {
		wantNumber(t, c.src, runStd(t, c.src), c.want)
	}

	boolc := []struct {
		src  string
		want bool
	}{
		{`Reflect.has({a: 1}, "a")`, true},
		{`Reflect.has({a: 1}, "b")`, false},
		{`var o = {a: 1}; Reflect.deleteProperty(o, "a")`, true},
		{`var o = {a: 1}; Reflect.deleteProperty(o, "a"); "a" in o`, false},
		{`Reflect.getPrototypeOf(Object.create(null)) === null`, true},
		{`var o = {}; Reflect.preventExtensions(o); Reflect.isExtensible(o)`, false},
		// a new property on a non-extensible object: Reflect returns false (no throw)
		{`var o = {}; Object.preventExtensions(o); Reflect.defineProperty(o, "x", {value: 1})`, false},
		// redefining a non-configurable property incompatibly: false
		{`var o = {}; Object.defineProperty(o, "x", {value: 1, configurable: false}); Reflect.defineProperty(o, "x", {value: 2})`, false},
		// Reflect.* on a non-object throws a TypeError
		{`var r = false; try { Reflect.get(5, "x"); } catch (e) { r = e instanceof TypeError; } r`, true},
	}
	for _, c := range boolc {
		if got := runStd(t, c.src); got != value.Bool(c.want) {
			t.Errorf("run(%q) = %v, want %v", c.src, got, c.want)
		}
	}
}

// TestInOperatorAndDelete covers the `in` operator with symbol keys (not ToString'd) and strict-mode
// delete of a non-configurable property (throws, vs a sloppy false).
func TestInOperatorAndDelete(t *testing.T) {
	cases := []struct {
		src  string
		want bool
	}{
		// `in` with a symbol key keeps the symbol's identity
		{`var k = Symbol(); var o = {}; o[k] = 1; k in o`, true},
		{`var k = Symbol(); var o = {}; k in o`, false},
		{`Symbol.iterator in []`, true}, // arrays have a @@iterator method
		// strict-mode delete of a non-configurable property throws a TypeError
		{`"use strict"; var o = {}; Object.defineProperty(o, "x", {value: 1, configurable: false});
		  var r = false; try { delete o.x; } catch (e) { r = e instanceof TypeError; } r`, true},
		// sloppy-mode delete of a non-configurable property is a silent false (no throw)
		{`var o = {}; Object.defineProperty(o, "x", {value: 1, configurable: false}); delete o.x`, false},
		// deleting a configurable property still works
		{`var o = {a: 1}; delete o.a; "a" in o`, false},
	}
	for _, c := range cases {
		if got := runStd(t, c.src); got != value.Bool(c.want) {
			t.Errorf("run(%q) = %v, want %v", c.src, got, c.want)
		}
	}
}
