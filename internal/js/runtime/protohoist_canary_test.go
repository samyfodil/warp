//go:build amd64 || arm64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
	"github.com/samyfodil/warp/internal/value"
	"strconv"
)

// Soundness canaries for the loop-hoistable proto-probe read-side loads (lower_object.go pb2..pb7).
// They use the Object.create(proto) shape with mid-loop proto mutations that must force the hoisted
// clone to deopt and recompute; every shape is checked native==bytecode, PGO on and off.
func runProtoCanary(t *testing.T, src string, want float64) {
	t.Helper()
	ast, err := parser.Parse("proto.js", src)
	if err != nil {
		t.Fatal(err)
	}
	art, err := compiler.Compile(ast)
	if err != nil {
		t.Fatal(err)
	}

	run := func(native bool) value.Value {
		m := mem.New(1<<30, 1<<22)
		var v *VM
		if native {
			v = New(m, WithNative())
		} else {
			v = New(m)
		}
		if err := v.LoadProgram(art); err != nil {
			t.Fatal(err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		ret, err := v.Run()
		if err != nil {
			t.Fatal(err)
		}
		return ret
	}
	bc := run(false)
	nv := run(true)
	if !bc.IsNumber() || bc.Number() != want {
		t.Fatalf("bytecode got %v want %v", bc, want)
	}
	if !nv.IsNumber() || nv.Number() != want {
		t.Fatalf("native got %v want %v", nv, want)
	}
}

const protoN = 3000

func TestProtoHoistCanaries(t *testing.T) {
	mid := protoN / 2
	// baseline: inherited data read in a loop (the hoisted-clone shape).
	t.Run("baseline", func(t *testing.T) {
		runProtoCanary(t, `(function(){
			var proto = {p0: 7};
			var o = Object.create(proto);
			var s = 0;
			for (var i = 0; i < `+strconv.Itoa(protoN)+`; i = i + 1) { s = s + o.p0; }
			return s;
		})()`, float64(protoN*7))
	})
	// proto slot VALUE redefined mid-loop: token/idx unchanged, slot value changes. The value
	// re-read must catch it (the redefine is a service exit → clone deopts).
	t.Run("proto-value-redefined-mid", func(t *testing.T) {
		runProtoCanary(t, `(function(){
			var proto = {p0: 1};
			var o = Object.create(proto);
			var s = 0;
			for (var i = 0; i < `+strconv.Itoa(protoN)+`; i = i + 1) {
				if (i == `+strconv.Itoa(mid)+`) { proto.p0 = 100; }
				s = s + o.p0;
			}
			return s;
		})()`, float64(mid*1+(protoN-mid)*100))
	})
	// own property GAINED mid-loop that shadows the inherited slot: the own scan must catch it.
	t.Run("own-shadow-gained-mid", func(t *testing.T) {
		runProtoCanary(t, `(function(){
			var proto = {p0: 1};
			var o = Object.create(proto);
			var s = 0;
			for (var i = 0; i < `+strconv.Itoa(protoN)+`; i = i + 1) {
				if (i == `+strconv.Itoa(mid)+`) { o.p0 = 50; }
				s = s + o.p0;
			}
			return s;
		})()`, float64(mid*1+(protoN-mid)*50))
	})
	// delete + re-add on the proto mid-loop: the slot is tombstoned then re-created (new idx).
	t.Run("proto-delete-readd-mid", func(t *testing.T) {
		runProtoCanary(t, `(function(){
			var proto = {p0: 1};
			var o = Object.create(proto);
			var s = 0;
			for (var i = 0; i < `+strconv.Itoa(protoN)+`; i = i + 1) {
				if (i == `+strconv.Itoa(mid)+`) { delete proto.p0; proto.p0 = 9; }
				s = s + o.p0;
			}
			return s;
		})()`, float64(mid*1+(protoN-mid)*9))
	})
	// a GETTER on the proto named the same as the cached data slot, installed mid-loop: the proto
	// accessor bit must suppress the data-slot fast path and route through the service.
	t.Run("proto-getter-installed-mid", func(t *testing.T) {
		runProtoCanary(t, `(function(){
			var proto = {p0: 2};
			var o = Object.create(proto);
			var s = 0;
			for (var i = 0; i < `+strconv.Itoa(protoN)+`; i = i + 1) {
				if (i == `+strconv.Itoa(mid)+`) { Object.defineProperty(proto, 'p0', { get: function(){ return 3; } }); }
				s = s + o.p0;
			}
			return s;
		})()`, float64(mid*2+(protoN-mid)*3))
	})
	// proto REPLACED mid-loop (Object.setPrototypeOf): the proto ref (token) changes → the token
	// guard must miss and route to the service which recaches the new proto.
	t.Run("proto-replaced-mid", func(t *testing.T) {
		runProtoCanary(t, `(function(){
			var a = {p0: 1};
			var b = {p0: 40};
			var o = Object.create(a);
			var s = 0;
			for (var i = 0; i < `+strconv.Itoa(protoN)+`; i = i + 1) {
				if (i == `+strconv.Itoa(mid)+`) { Object.setPrototypeOf(o, b); }
				s = s + o.p0;
			}
			return s;
		})()`, float64(mid*1+(protoN-mid)*40))
	})
}

// TestProtoHoistGCStress: an inherited read that returns a HEAP OBJECT (so a hoisted, live-across-
// exit result must be a correctly-classed GC root) surviving a collection at every safepoint. A
// mis-marked hoisted proto ref / name / value would surface as a use-after-free (wrong sum / crash).
func TestProtoHoistGCStress(t *testing.T) {
	src := `(function(){
		var proto = { obj: { v: 11 } };
		var o = Object.create(proto);
		var s = 0;
		for (var i = 0; i < ` + strconv.Itoa(protoN) + `; i = i + 1) { s = s + o.obj.v; }
		return s;
	})()`
	ast, err := parser.Parse("gc.js", src)
	if err != nil {
		t.Fatal(err)
	}
	art, err := compiler.Compile(ast)
	if err != nil {
		t.Fatal(err)
	}
	m := mem.New(1<<30, 1<<22)
	m.SetGCStress(true) // collect at every safepoint if supported
	v := New(m, WithNative())
	if err := v.LoadProgram(art); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	ret, err := v.Run()
	if err != nil {
		t.Fatal(err)
	}
	if !ret.IsNumber() || ret.Number() != float64(protoN*11) {
		t.Fatalf("gc-stress got %v want %v", ret, float64(protoN*11))
	}
}
