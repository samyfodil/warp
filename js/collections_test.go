package js

import (
	"math"
	"strings"
	"testing"
)

// The Map and Set operations run the builtins' algorithms whatever the collection's prototype chain
// holds, see a subclass's instances as collections and nothing else, and throw the builtin's
// TypeError on another receiver.
//
// Ablate: have IsCollection test the Set tag for a Map (IsMap false on a Map).
func TestCollections(t *testing.T) {
	r := newRT(t)
	str := func(s string) Value {
		v, err := r.ToValue(s)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	v, err := r.RunString(`
		class SafeMap extends Map {}
		const made = [new SafeMap([["a", 1], ["b", 2]]), new Set([1, 2, 3]), {}, new WeakMap()];
		const patched = () => { throw new Error("patched"); };
		SafeMap.prototype.get = SafeMap.prototype.set = Map.prototype.delete = Set.prototype.add = patched;
		made`)
	if err != nil {
		t.Fatal(err)
	}
	items, err := r.Iterate(v)
	if err != nil {
		t.Fatal(err)
	}
	mp, set, obj, weak := items[0], items[1], items[2], items[3]
	if !mp.IsMap() || mp.IsSet() || !set.IsSet() || set.IsMap() || obj.IsMap() || weak.IsMap() || weak.IsSet() {
		t.Fatalf("brands: map %v/%v set %v/%v obj %v weak %v/%v", mp.IsMap(), mp.IsSet(), set.IsSet(), set.IsMap(),
			obj.IsMap(), weak.IsMap(), weak.IsSet())
	}

	got, err := mp.MapGet(str("b"))
	if err != nil || got.String() != "2" {
		t.Fatalf("MapGet b = %v, %v", got, err)
	}
	if got, err = mp.MapGet(str("z")); err != nil || !got.IsUndefined() {
		t.Fatalf("MapGet z = %v, %v", got, err)
	}
	if err := mp.MapSet(str("a"), r.Number(10)); err != nil {
		t.Fatal(err)
	}
	if err := mp.MapSet(r.Number(math.Copysign(0, -1)), str("zero")); err != nil {
		t.Fatal(err)
	}
	if has, err := mp.MapHas(r.Number(0)); err != nil || !has {
		t.Fatalf("MapHas 0 = %v, %v", has, err)
	}
	if was, err := mp.MapDelete(str("b")); err != nil || !was {
		t.Fatalf("MapDelete b = %v, %v", was, err)
	}
	if was, err := mp.MapDelete(str("b")); err != nil || was {
		t.Fatalf("second MapDelete b = %v, %v", was, err)
	}
	entries, _, _, err := r.CollectionEntries(mp)
	if err != nil {
		t.Fatal(err)
	}
	var parts []string
	for _, e := range entries {
		parts = append(parts, e.String())
	}
	if s := strings.Join(parts, ","); s != "a,10,0,zero" {
		t.Fatalf("Map entries = %s", s)
	}
	if n, err := mp.Size(); err != nil || n != 2 {
		t.Fatalf("Size = %d, %v", n, err)
	}
	if err := mp.MapClear(); err != nil {
		t.Fatal(err)
	}
	if n, err := mp.Size(); err != nil || n != 0 {
		t.Fatalf("Size after clear = %d, %v", n, err)
	}

	if err := set.SetAdd(r.Number(4)); err != nil {
		t.Fatal(err)
	}
	if was, err := set.SetDelete(r.Number(1)); err != nil || !was {
		t.Fatalf("SetDelete 1 = %v, %v", was, err)
	}
	if has, err := set.SetHas(r.Number(4)); err != nil || !has {
		t.Fatalf("SetHas 4 = %v, %v", has, err)
	}
	values, _, _, err := r.CollectionEntries(set)
	if err != nil {
		t.Fatal(err)
	}
	parts = parts[:0]
	for _, e := range values {
		parts = append(parts, e.String())
	}
	if s := strings.Join(parts, ","); s != "2,3,4" {
		t.Fatalf("Set entries = %s", s)
	}

	_, err = obj.MapGet(str("a"))
	if err == nil || !strings.Contains(err.Error(), "Map.prototype.get") {
		t.Fatalf("MapGet on an object: %v", err)
	}
	if _, err := set.MapHas(r.Number(2)); err == nil {
		t.Fatal("MapHas on a Set did not throw")
	}
	if _, err := mp.SetHas(r.Number(2)); err == nil {
		t.Fatal("SetHas on a Map did not throw")
	}

	fresh, err := r.NewMap()
	if err != nil {
		t.Fatal(err)
	}
	if err := fresh.MapSet(str("k"), str("v")); err != nil {
		t.Fatal(err)
	}
	g, err := r.GlobalObject()
	if err != nil {
		t.Fatal(err)
	}
	if err := g.Set("fresh", fresh); err != nil {
		t.Fatal(err)
	}
	if v, err := r.RunString(`fresh instanceof Map && fresh.get("k")`); err != nil || v.String() != "v" {
		t.Fatalf("NewMap from JS = %v, %v", v, err)
	}
}
