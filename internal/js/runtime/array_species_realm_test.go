package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

// TestArraySpeciesCreateForeignArrayCtor regresses ArraySpeciesCreate step 4.c: when Get(originalArray, "constructor")
// is a constructor from another realm that is SameValue as that realm's %Array%, C is set to undefined. Step 5
// (Get(C, @@species)) must not run, and the result is built by this realm's ArrayCreate. The witness must be the
// realm's %Array% by identity; Array.prototype.constructor is writable and cannot stand in.
func TestArraySpeciesCreateForeignArrayCtor(t *testing.T) {
	v, other := newRealmVM(t)
	if err := v.DefineGlobal("OTHER", other); err != nil {
		t.Fatal(err)
	}
	got := evalHere(t, v, `
		var callCount = 0;
		var speciesDesc = { get: function() { callCount += 1; } };
		Object.defineProperty(Array, Symbol.species, speciesDesc);
		Object.defineProperty(OTHER.Array, Symbol.species, speciesDesc);
		var out = [];
		["concat", "filter", "map", "slice", "splice"].forEach(function(m) {
			var a = [1];
			a.constructor = OTHER.Array;
			var r = m === "filter" || m === "map" ? a[m](function() { return true; }) : a[m]();
			out.push(m + ":" + (Object.getPrototypeOf(r) === Array.prototype));
		});
		out.join(",") + "|species-reads=" + callCount;
	`)
	want := "concat:true,filter:true,map:true,slice:true,splice:true|species-reads=0"
	if v.ToString(got) != want {
		t.Errorf("got %q, want %q", v.ToString(got), want)
	}

	// Control: a same-realm subclass constructor still reaches step 5.
	ctl := evalHere(t, v, `
		var seen = 0;
		function Sub() { return [].constructor.apply(null, arguments); }
		Object.defineProperty(Sub, Symbol.species, { get: function() { seen += 1; return Array; } });
		var a = [1]; a.constructor = Sub;
		a.slice(); "species-reads=" + seen;
	`)
	if v.ToString(ctl) != "species-reads=1" {
		t.Errorf("same-realm species: got %q, want %q", v.ToString(ctl), "species-reads=1")
	}
	_ = value.Undefined
}
