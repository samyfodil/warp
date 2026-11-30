//go:build amd64 || arm64

package runtime

import (
	"fmt"
	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
	"github.com/samyfodil/warp/internal/value"
	"testing"
)

// runObjPropOnce compiles+runs the obj_receiver-shaped program once on the lowered native tier.
func runObjPropOnce(t *testing.T, src string) value.Value {
	t.Helper()
	ast, err := parser.Parse("objprop.js", src)
	if err != nil {
		t.Fatal(err)
	}
	art, err := compiler.Compile(ast)
	if err != nil {
		t.Fatal(err)
	}
	m := mem.New(1<<30, 1<<22)
	v := New(m, WithNative())
	if err := v.LoadProgram(art); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatalf("InstallBuiltins: %v", err)
	}
	ret, err := v.Run()
	if err != nil {
		t.Fatal(err)
	}
	return ret
}

// objPropSrc builds `var o = {p0:1,...,slot:1}; var s = 0; for (...) { s = s + (o.slot - 0); }`
// with the read at index `slot` among `total` own properties — the loop-carried ALIASED receiver
// shape (o escapes into a mutable var, so objState marks it non-fresh -> the scan/IC path).
func objPropSrc(slot, total, n int) string {
	obj := "{"
	for i := 0; i < total; i++ {
		if i > 0 {
			obj += ", "
		}
		obj += fmt.Sprintf("p%d: %d", i, i)
	}
	obj += "}"
	return fmt.Sprintf(`(function(){
		var o = %s;
		var s = 0;
		for (var i = 0; i < %d; i = i + 1) { s = s + (o.p%d - 0); }
		return s;
	})()`, obj, n, slot)
}

// runObjPropTier compiles+runs src once on a given tier (native iff useNative), returning the result.
func runObjPropTier(t *testing.T, src string, useNative bool) value.Value {
	t.Helper()
	ast, err := parser.Parse("objprop.js", src)
	if err != nil {
		t.Fatal(err)
	}
	art, err := compiler.Compile(ast)
	if err != nil {
		t.Fatal(err)
	}
	m := mem.New(1<<30, 1<<22)
	var opts []Option
	if useNative {
		opts = append(opts, WithNative())
	}
	v := New(m, opts...)
	if err := v.LoadProgram(art); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatalf("InstallBuiltins: %v", err)
	}
	ret, err := v.Run()
	if err != nil {
		t.Fatal(err)
	}
	return ret
}

// TestObjPropICOracle cross-checks the native (lowered, IC) tier against the bytecode-tier oracle,
// with PGO forced both on and off, across the same shapes TestObjPropICCorrectness exercises — the
// bytecode-oracle A/B.
func TestObjPropICOracle(t *testing.T) {
	shapes := []string{
		objPropSrc(0, 1, 50),
		objPropSrc(7, 8, 50),
		`(function(){
			var o = {p0: 1, p1: 2, p2: 3};
			var s = 0;
			for (var i = 0; i < 20; i = i + 1) {
				if (i == 10) { delete o.p0; o.p0 = 99; }
				s = s + o.p0;
			}
			return s;
		})()`,
		`(function(){
			var a = {p0: 1};
			var b = {q: 0, p0: 2};
			var s = 0;
			for (var i = 0; i < 20; i = i + 1) {
				var o = (i % 2 == 0) ? a : b;
				s = s + o.p0;
			}
			return s;
		})()`,
		// Proto-inherited: p0 lives on the prototype, so every read is an own-MISS that must fall
		// through the scan-miss -> SvcGetMember full [[Get]] to the proto (never a bare undefined).
		// o carries own props so it aliases as a non-fresh object with a populated direct block.
		`(function(){
			var proto = {p0: 5};
			var o = Object.create(proto);
			o.q0 = 1; o.q1 = 2;
			var s = 0;
			for (var i = 0; i < 20; i = i + 1) { s = s + o.p0; }
			return s;
		})()`,
		// Accessor conversion mid-loop: p0 starts as a DATA property (IC caches its slot), then is
		// redefined in place as a getter. The cached slot's NAME still matches but its flags flip to
		// PropAccessor — the IC hit-arm's PropAccessor|PropDeleted guard must route to getMemberMiss
		// (invoke the getter), never read the now-accessor box as data.
		`(function(){
			var o = {p0: 1};
			var s = 0;
			for (var i = 0; i < 20; i = i + 1) {
				if (i == 10) { Object.defineProperty(o, 'p0', {get: function(){ return 42; }, configurable: true}); }
				s = s + o.p0;
			}
			return s;
		})()`,
		// Symbol-keyed siblings: the direct block holds symbol-keyed entries alongside the string key.
		// The IC's canonical-ref name compare must skip the symbol entries (different ref) cleanly and
		// never deref/read one as the string property.
		`(function(){
			var o = {}; o[Symbol('x')] = 9; o.p0 = 3; o[Symbol('y')] = 4;
			var s = 0;
			for (var i = 0; i < 20; i = i + 1) { s = s + o.p0; }
			return s;
		})()`,
		// Megamorphic: five distinct layouts (p0 at slots 0..4) thrash the single-entry cache through
		// one read site — every read misses+recaches; correctness must hold with no cross-shape leak.
		`(function(){
			var objs = [{p0:1},{a:0,p0:2},{a:0,b:0,p0:3},{a:0,b:0,c:0,p0:4},{a:0,b:0,c:0,d:0,p0:5}];
			var s = 0;
			for (var i = 0; i < 50; i = i + 1) { s = s + objs[i % 5].p0; }
			return s;
		})()`,
		// PGO IC-site determinism: the aliased `o.p0` read lives INSIDE a local closure `f` that PGO
		// pins+inlines into the hot loop. The inlined body carries f's IC site, so the outer function's
		// re-lowered IC-site count must stay consistent with the frozen source (Relower reuses the same
		// IcBase range and refuses on any count drift). Bytecode==native with PGO on catches a desync.
		`(function(){
			var o = {p0: 7};
			var f = function(a){ return a + o.p0; };
			var s = 0;
			for (var i = 0; i < 1000; i = i + 1) { s = s + f(i); }
			return s;
		})()`,
	}
	for i, src := range shapes {
		bc := runObjPropTier(t, src, false)
		native := runObjPropTier(t, src, true)
		if !bc.IsNumber() || !native.IsNumber() || bc.Number() != native.Number() {
			t.Fatalf("shape %d: bytecode=%v native=%v mismatch", i, bc, native)
		}
	}
}

// TestObjPropICCorrectness checks slot-0 / slot-N reads, both statically and after a shape change
// (delete+re-add moves the slot) and under a polymorphic receiver (two distinct layouts through the
// same call site), on the lowered native tier.
func TestObjPropICCorrectness(t *testing.T) {
	if ret := runObjPropOnce(t, objPropSrc(0, 1, 50)); !ret.IsNumber() || ret.Number() != 0 {
		t.Fatalf("slot-0/1: got %v want 0", ret)
	}
	if ret := runObjPropOnce(t, objPropSrc(7, 8, 50)); !ret.IsNumber() || ret.Number() != 350 {
		t.Fatalf("slot-7/8: got %v want 350", ret)
	}
	// Shape change mid-loop: delete p0 then re-add it, so its slot index changes; still must read live.
	shapeChange := `(function(){
		var o = {p0: 1, p1: 2, p2: 3};
		var s = 0;
		for (var i = 0; i < 20; i = i + 1) {
			if (i == 10) { delete o.p0; o.p0 = 99; }
			s = s + o.p0;
		}
		return s;
	})()`
	if ret := runObjPropOnce(t, shapeChange); !ret.IsNumber() || ret.Number() != 10*1+10*99 {
		t.Fatalf("shape-change: got %v want %v", ret, 10*1+10*99)
	}
	// Polymorphic: same loop, receiver alternates between two different layouts (p0 at different slots).
	poly := `(function(){
		var a = {p0: 1};
		var b = {q: 0, p0: 2};
		var s = 0;
		for (var i = 0; i < 20; i = i + 1) {
			var o = (i % 2 == 0) ? a : b;
			s = s + o.p0;
		}
		return s;
	})()`
	if ret := runObjPropOnce(t, poly); !ret.IsNumber() || ret.Number() != 10*1+10*2 {
		t.Fatalf("poly: got %v want %v", ret, 10*1+10*2)
	}
}
