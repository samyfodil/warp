package runtime

import (
	"strconv"
	"testing"
	"unsafe"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

func nameCacheVM(t *testing.T, src string) (*VM, value.Value) {
	t.Helper()
	v := loadVM(t, mem.New(1<<22, 1<<16), src)
	if err := v.InstallBuiltins(); err != nil {
		t.Fatalf("InstallBuiltins: %v", err)
	}
	got, err := v.Run()
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	return v, got
}

// TestNameCacheAddressReused: a name whose bytes sit where another name's did reads its own property,
// not the one the name cache holds for the address.
//
// Ablate: cachedName trusting the address (no ViewString compare) -- the read answers 1.
func TestNameCacheAddressReused(t *testing.T) {
	vm, o := nameCacheVM(t, `({ ab: 1, cd: 2 })`)
	buf := []byte("ab")
	name := unsafe.String(&buf[0], len(buf))
	if got, err := vm.GetProperty(o, name); err != nil || vm.ToNumber(got) != 1 {
		t.Fatalf("o.ab = %v, %v; want 1", got, err)
	}
	copy(buf, "cd")
	if got, err := vm.GetProperty(o, name); err != nil || vm.ToNumber(got) != 2 {
		t.Fatalf("o.cd through the reused address = %v, %v; want 2", got, err)
	}
	if err := vm.SetProperty(o, name, value.Number(5)); err != nil {
		t.Fatal(err)
	}
	if got, _ := vm.GetProperty(o, "ab"); vm.ToNumber(got) != 1 {
		t.Fatalf("a set of cd through the reused address wrote ab: %v", got)
	}
	if got, _ := vm.GetProperty(o, "cd"); vm.ToNumber(got) != 5 {
		t.Fatalf("o.cd = %v after the set, want 5", got)
	}
}

// TestNameCacheSemantics: reads and writes by name through the name cache keep [[Get]] and sloppy
// [[Set]]: accessors on the object and its prototype run, a frozen property stays and the write does
// not throw, a new property is added, arrays answer length and indices, and a proxy's traps run.
func TestNameCacheSemantics(t *testing.T) {
	vm, env := nameCacheVM(t, `
		var log = [];
		var proto = { get g() { return "pg"; }, set s(v) { log.push("s" + v); } };
		var o = Object.create(proto);
		o.d = 1;
		var frozen = Object.freeze({ f: 1 });
		var arr = [10, 20, 30];
		var px = new Proxy({}, { get(t, k) { log.push("get " + String(k)); return 7; } });
		({ o, frozen, arr, px, log })`)
	get := func(obj value.Value, name string) value.Value {
		t.Helper()
		v, err := vm.GetProperty(obj, name)
		if err != nil {
			t.Fatalf("get %s: %v", name, err)
		}
		return v
	}
	o, frozen, arr, px, log := get(env, "o"), get(env, "frozen"), get(env, "arr"), get(env, "px"), get(env, "log")
	for i := range 3 { // the second and third rounds hit the cache
		if got := vm.ToString(get(o, "g")); got != "pg" {
			t.Fatalf("round %d: o.g = %q, want the prototype getter's pg", i, got)
		}
		if err := vm.SetProperty(o, "s", value.Number(float64(i))); err != nil {
			t.Fatal(err)
		}
		if err := vm.SetProperty(o, "d", value.Number(float64(i+2))); err != nil {
			t.Fatal(err)
		}
		if got := vm.ToNumber(get(o, "d")); got != float64(i+2) {
			t.Fatalf("round %d: o.d = %v, want %d", i, got, i+2)
		}
		if err := vm.SetProperty(frozen, "f", value.Number(9)); err != nil {
			t.Fatalf("round %d: a sloppy write to a frozen property threw: %v", i, err)
		}
		if got := vm.ToNumber(get(frozen, "f")); got != 1 {
			t.Fatalf("round %d: frozen.f = %v, want 1", i, got)
		}
		if got := vm.ToNumber(get(arr, "length")); got != 3 {
			t.Fatalf("round %d: arr.length = %v", i, got)
		}
		if got := vm.ToNumber(get(arr, "1")); got != 20 {
			t.Fatalf("round %d: arr[1] = %v", i, got)
		}
		if got := vm.ToNumber(get(px, "k")); got != 7 {
			t.Fatalf("round %d: px.k = %v, want the trap's 7", i, got)
		}
	}
	if err := vm.SetProperty(o, "fresh", value.Number(3)); err != nil {
		t.Fatal(err)
	}
	if got := vm.ToNumber(get(o, "fresh")); got != 3 {
		t.Fatalf("o.fresh = %v, want 3", got)
	}
	join, err := vm.GetProperty(log, "join")
	if err != nil {
		t.Fatal(err)
	}
	s, err := vm.Call(join, log, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := vm.ToString(s), "s0,get k,s1,get k,s2,get k"; got != want {
		t.Fatalf("log = %q, want %q", got, want)
	}
}

// TestNameCacheCollisions: more names than the cache has entries each read their own property.
func TestNameCacheCollisions(t *testing.T) {
	const n = 3 << nameCacheBits
	vm, o := nameCacheVM(t, `var o = {}; for (var i = 0; i < `+strconv.Itoa(n)+`; i++) o["p" + i] = i; o`)
	names := make([]string, n)
	for i := range names {
		names[i] = "p" + strconv.Itoa(i)
	}
	for round := range 2 {
		for i, name := range names {
			got, err := vm.GetProperty(o, name)
			if err != nil || vm.ToNumber(got) != float64(i) {
				t.Fatalf("round %d: o.%s = %v, %v", round, name, got, err)
			}
		}
	}
}

// TestKeyCache: reads and writes by an interned string key through the key cache are ObjectGet's and
// ObjectSet's; an array's "length" and index keys, and a typed array's canonical numeric keys, which
// the cache leaves to them as GetPropertyCached's contract asks, answer as those objects do.
func TestKeyCache(t *testing.T) {
	vm, env := nameCacheVM(t, `
		var proto = { get g() { return "pg"; } };
		var o = Object.create(proto);
		o.d = 1;
		Object.prototype["-0"] = "proto";
		({ o, frozen: Object.freeze({ f: 1 }), arr: [10, 20, 30], ta: new Uint8Array(2) })`)
	key := func(s string) value.Value {
		k, err := vm.InternKey(s)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	get := func(o, k value.Value) value.Value {
		t.Helper()
		if v, ok, err := vm.GetKeyCached(o, k); ok {
			if err != nil {
				t.Fatal(err)
			}
			return v
		}
		v, err := vm.ObjectGet(o, k)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	set := func(o, k, v value.Value) error {
		if ok, err := vm.SetKeyCached(o, k, v); ok {
			return err
		}
		return vm.ObjectSet(o, k, v)
	}
	o, frozen, arr, ta := get(env, key("o")), get(env, key("frozen")), get(env, key("arr")), get(env, key("ta"))
	for i := range 3 {
		if v := get(ta, key("-0")); v != value.Undefined {
			t.Fatalf("round %d: ta[\"-0\"] = %v, want undefined", i, vm.ToString(v))
		}
		if s := vm.ToString(get(o, key("g"))); s != "pg" {
			t.Fatalf("round %d: o.g = %q", i, s)
		}
		if err := set(o, key("d"), value.Number(float64(i+5))); err != nil {
			t.Fatal(err)
		}
		if n := vm.ToNumber(get(o, key("d"))); n != float64(i+5) {
			t.Fatalf("round %d: o.d = %v", i, n)
		}
		if n := vm.ToNumber(get(arr, key("1"))); n != 20 {
			t.Fatalf("round %d: arr[\"1\"] = %v, want 20", i, n)
		}
		if n := vm.ToNumber(get(arr, key("length"))); n != 3 {
			t.Fatalf("round %d: arr.length = %v", i, n)
		}
		if err := set(frozen, key("f"), value.Number(2)); err == nil {
			t.Fatalf("round %d: a strict write to a frozen property did not throw", i)
		}
	}
	if _, ok, _ := vm.GetKeyCached(o, value.Number(1)); ok {
		t.Fatal("a number key took the key cache")
	}
}
