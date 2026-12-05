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

// accessorShapes is the probe suite for the accessor read lever: target accessor shapes plus
// no-regression controls (data read, method call, proto read, closure upvalue, arithmetic floor).
// Each src takes %d for N.
var accessorShapes = []struct {
	name string
	src  string
	want func(n int) float64
}{
	// TARGET: an own accessor read directly in the loop body.
	{
		"class_getter",
		`(function(){
			class C { get x(){ return this._x; } }
			var c = new C(); c._x = 5;
			var s = 0;
			for (var i = 0; i < %d; i = i + 1) { s = s + c.x; }
			return s;
		})()`,
		func(n int) float64 { return 5 * float64(n) },
	},
	// TARGET: the accessor read wrapped in a helper fn.
	{
		"accessor_call",
		`(function(){
			class C { get x(){ return this._x; } }
			function readX(o){ return o.x; }
			var c = new C(); c._x = 5;
			var s = 0;
			for (var i = 0; i < %d; i = i + 1) { s = s + readX(c); }
			return s;
		})()`,
		func(n int) float64 { return 5 * float64(n) },
	},
	// CONTROL: x is a plain data property.
	{
		"data_prop_control",
		`(function(){
			class C { constructor(){ this.x = 5; } }
			var c = new C();
			var s = 0;
			for (var i = 0; i < %d; i = i + 1) { s = s + c.x; }
			return s;
		})()`,
		func(n int) float64 { return 5 * float64(n) },
	},
	// CONTROL: an ordinary method call on the same receiver shape.
	{
		"obj_own_method",
		`(function(){
			class C { constructor(){ this._x = 5; } m(){ return this._x; } }
			var c = new C();
			var s = 0;
			for (var i = 0; i < %d; i = i + 1) { s = s + c.m(); }
			return s;
		})()`,
		func(n int) float64 { return 5 * float64(n) },
	},
	// CONTROL: getter on the prototype, the realistic class-getter shape (own-scan miss, proto probe).
	{
		"proto_getter",
		`(function(){
			var proto = { get x(){ return this._x; } };
			var c = Object.create(proto); c._x = 5;
			var s = 0;
			for (var i = 0; i < %d; i = i + 1) { s = s + c.x; }
			return s;
		})()`,
		func(n int) float64 { return 5 * float64(n) },
	},
	// CONTROL: the canonical this_method shape; o.x is written after construction.
	{
		"this_method",
		`(function(){
			class C { m() { return this.x; } }
			var o = new C();
			o.x = 1;
			var s = 0;
			for (var i = 0; i < %d; i = i + 1) { s = s + o.m(); }
			return s;
		})()`,
		func(n int) float64 { return float64(n) },
	},
	// CONTROL: proto-inherited data read, no accessor.
	{
		"proto_scan",
		`(function(){
			var proto = { x: 5 };
			var c = Object.create(proto);
			var s = 0;
			for (var i = 0; i < %d; i = i + 1) { s = s + c.x; }
			return s;
		})()`,
		func(n int) float64 { return 5 * float64(n) },
	},
	// CONTROL: closure upvalue read+write per pass, no property scan.
	{
		"closure_read_write",
		`(function(){
			var s = 0;
			var f = function(){ for (var i = 0; i < %d; i = i + 1) { s = s + i; } };
			f();
			return s;
		})()`,
		func(n int) float64 {
			var s float64
			for i := 0; i < n; i++ {
				s += float64(i)
			}
			return s
		},
	},
	// FLOOR: plain arithmetic loop.
	{
		"loop_sum",
		`(function(){
			var s = 0;
			for (var i = 0; i < %d; i = i + 1) { s = s + i; }
			return s;
		})()`,
		func(n int) float64 {
			var s float64
			for i := 0; i < n; i++ {
				s += float64(i)
			}
			return s
		},
	},
}

// runAccessorTier compiles+runs src once on a given tier (native iff useNative).
func runAccessorTier(t *testing.T, src string, useNative bool) (value.Value, *VM) {
	t.Helper()
	ast, err := parser.Parse("accessor.js", src)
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
	defer v.Close()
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
	return ret, v
}

// TestAccessorICOracle cross-checks bytecode vs native for every shape at a small N and asserts
// the native tier actually ran native.
func TestAccessorICOracle(t *testing.T) {
	const n = 37
	for _, sh := range accessorShapes {
		sh := sh
		t.Run(sh.name, func(t *testing.T) {
			src := fmt.Sprintf(sh.src, n)
			want := sh.want(n)
			bc, _ := runAccessorTier(t, src, false)
			if !bc.IsNumber() || bc.Number() != want {
				t.Fatalf("bytecode: got %v want %v", bc, want)
			}
			native, v := runAccessorTier(t, src, true)
			if !v.lastRanNative {
				t.Fatal("did not run native (silent bytecode fallback)")
			}
			if !native.IsNumber() || native.Number() != want {
				t.Fatalf("got %v want %v", native, want)
			}
		})
	}
}

// TestAccessorICCanaries exercises the soundness edges a getter-IC fast path must survive: redefinition,
// data->accessor transition, shadowing, a throwing or side-effecting getter, polymorphic receivers.
func TestAccessorICCanaries(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		{
			"getter redefined mid-loop",
			`(function(){
				var o = {};
				Object.defineProperty(o, 'x', {get: function(){ return 1; }, configurable: true});
				var s = 0;
				for (var i = 0; i < 20; i = i + 1) {
					if (i == 10) { Object.defineProperty(o, 'x', {get: function(){ return 100; }, configurable: true}); }
					s = s + o.x;
				}
				return s;
			})()`,
			10*1 + 10*100,
		},
		{
			"data to accessor transition mid-loop",
			`(function(){
				var o = {x: 1};
				var s = 0;
				for (var i = 0; i < 20; i = i + 1) {
					if (i == 10) { Object.defineProperty(o, 'x', {get: function(){ return 42; }, configurable: true}); }
					s = s + o.x;
				}
				return s;
			})()`,
			10*1 + 10*42,
		},
		{
			"own accessor shadows proto accessor",
			`(function(){
				var proto = { get x(){ return 1; } };
				var o = Object.create(proto);
				var s = 0;
				for (var i = 0; i < 20; i = i + 1) {
					if (i == 10) { Object.defineProperty(o, 'x', {get: function(){ return 9; }, configurable: true}); }
					s = s + o.x;
				}
				return s;
			})()`,
			10*1 + 10*9,
		},
		{
			"getter throws mid-loop, caught",
			`(function(){
				var o = { get x(){ if (this._t) { throw 77; } return 1; } };
				var s = 0;
				for (var i = 0; i < 20; i = i + 1) {
					if (i == 10) { o._t = true; }
					try { s = s + o.x; } catch (e) { s = s + e; }
				}
				return s;
			})()`,
			10*1 + 10*77,
		},
		{
			"getter side effect ordering, called once per read",
			`(function(){
				var calls = 0;
				var o = { get x(){ calls = calls + 1; return calls; } };
				var s = 0;
				for (var i = 0; i < 20; i = i + 1) { s = s + o.x; }
				return s == (20*21/2) ? calls : -1;
			})()`,
			20,
		},
		{
			"getter reads mutating this._x",
			`(function(){
				var o = { get x(){ return this._x; } };
				o._x = 0;
				var s = 0;
				for (var i = 0; i < 20; i = i + 1) { o._x = i; s = s + o.x; }
				return s;
			})()`,
			190,
		},
		{
			"alternating receivers",
			`(function(){
				var a = { get x(){ return 1; } };
				var b = { get x(){ return 2; } };
				var s = 0;
				for (var i = 0; i < 20; i = i + 1) { var o = (i % 2 == 0) ? a : b; s = s + o.x; }
				return s;
			})()`,
			10*1 + 10*2,
		},
		{
			// The getter is replaced on the prototype mid-loop (new TagAccessor cell, same slot); the lowered arm
			// reloads the accessor cell ref every read, so the new getter is visible at once.
			"proto getter redefined mid-loop",
			`(function(){
				var proto = {};
				Object.defineProperty(proto, 'x', {get: function(){ return 1; }, configurable: true});
				var o = Object.create(proto); o.pad = 0;
				var s = 0;
				for (var i = 0; i < 20; i = i + 1) {
					if (i == 10) { Object.defineProperty(proto, 'x', {get: function(){ return 50; }, configurable: true}); }
					s = s + o.x;
				}
				return s;
			})()`,
			10*1 + 10*50,
		},
		{
			// Prototype replaced mid-loop: the cached protoToken check must miss and the read resolve on the new proto.
			"proto replaced mid-loop",
			`(function(){
				var protoA = { get x(){ return 1; } };
				var o = Object.create(protoA); o.pad = 0;
				var s = 0;
				for (var i = 0; i < 20; i = i + 1) {
					if (i == 10) { Object.setPrototypeOf(o, { x: 7 }); }
					s = s + o.x;
				}
				return s;
			})()`,
			10*1 + 10*7,
		},
		{
			// Getter two levels up: the probe caches only the immediate proto's slots, so this stays on the service path.
			"grandparent proto getter",
			`(function(){
				var grand = { get x(){ return this._x; } };
				var parent = Object.create(grand);
				var o = Object.create(parent); o._x = 3;
				var s = 0;
				for (var i = 0; i < 20; i = i + 1) { s = s + o.x; }
				return s;
			})()`,
			60,
		},
		{
			// Setter-only accessor on the proto: the read yields undefined, folded to a number for the oracle.
			"setter-only accessor read",
			`(function(){
				var proto = {};
				Object.defineProperty(proto, 'x', {set: function(v){}, configurable: true});
				var o = Object.create(proto); o.pad = 0;
				var s = 0;
				for (var i = 0; i < 20; i = i + 1) { s = s + (o.x === undefined ? 1 : 0); }
				return s;
			})()`,
			20,
		},
	}
	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			bc, _ := runAccessorTier(t, c.src, false)
			if !bc.IsNumber() || bc.Number() != c.want {
				t.Fatalf("bytecode: got %v want %v", bc, c.want)
			}
			native, v := runAccessorTier(t, c.src, true)
			if !v.lastRanNative {
				t.Fatal("did not run native")
			}
			if !native.IsNumber() || native.Number() != c.want {
				t.Fatalf("got %v want %v (bytecode=%v)", native, c.want, bc)
			}
		})
	}
}

// TestAccessorICGCStress is the GC differential for the getter-call arm: a getter allocating a fresh object
// per call, read in a hot loop under collect-at-every-safepoint. The receiver and getter fn must be rooted by
// the call exit's ref map and the result must survive the `.v` read.
func TestAccessorICGCStress(t *testing.T) {
	shapes := []struct {
		name string
		src  string
		want func(n int) float64
	}{
		{
			// class getter on C.prototype returning a fresh cell.
			"class_getter_fresh_obj",
			`(function(){
				class C { get x(){ return { v: 7 }; } }
				var c = new C();
				var s = 0;
				for (var i = 0; i < %d; i = i + 1) { s = s + c.x.v; }
				return s;
			})()`,
			func(n int) float64 { return 7 * float64(n) },
		},
		{
			// proto getter reading this._x, returning fresh.
			"proto_getter_fresh_this",
			`(function(){
				var proto = { get x(){ return { v: this._x }; } };
				var c = Object.create(proto); c._x = 3;
				var s = 0;
				for (var i = 0; i < %d; i = i + 1) { s = s + c.x.v; }
				return s;
			})()`,
			func(n int) float64 { return 3 * float64(n) },
		},
	}
	const n = 400
	for _, sh := range shapes {
		sh := sh
		t.Run(sh.name, func(t *testing.T) {
			src := fmt.Sprintf(sh.src, n)
			want := sh.want(n)
			bc, _ := runAccessorTier(t, src, false)
			if !bc.IsNumber() || bc.Number() != want {
				t.Fatalf("bytecode: got %v want %v", bc, want)
			}
			ast, err := parser.Parse("gc.js", src)
			if err != nil {
				t.Fatal(err)
			}
			art, err := compiler.Compile(ast)
			if err != nil {
				t.Fatal(err)
			}
			m := mem.New(1<<30, 1<<22)
			m.SetGCStress(true)
			v := New(m, WithNative())
			defer v.Close()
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
			if !v.lastRanNative {
				t.Fatal("did not run native")
			}
			if !ret.IsNumber() || ret.Number() != want {
				t.Fatalf("gc-stress native: got %v want %v", ret, want)
			}
		})
	}
}

// TestAccessorICThrowNoHandler: a throwing proto getter in a handler-less hot loop must propagate out of Run()
// identically on both tiers; the call exit must unwind the parked native frame.
func TestAccessorICThrowNoHandler(t *testing.T) {
	src := `(function(){
		var o = { get x(){ throw 99; } };
		var s = 0;
		for (var i = 0; i < 5; i = i + 1) { s = s + o.x; }
		return s;
	})()`
	thrown := func(t *testing.T, useNative bool) float64 {
		t.Helper()
		ast, err := parser.Parse("throw.js", src)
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
		defer v.Close()
		if err := v.LoadProgram(art); err != nil {
			t.Fatal(err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		_, rerr := v.Run()
		te, ok := rerr.(*ThrownError)
		if !ok {
			t.Fatalf("native=%v: err = %v, want *ThrownError", useNative, rerr)
		}
		if !te.Value.IsNumber() {
			t.Fatalf("native=%v: thrown %v, want number 99", useNative, te.Value)
		}
		return te.Value.Number()
	}
	bc := thrown(t, false)
	if bc != 99 {
		t.Fatalf("bytecode thrown %v, want 99", bc)
	}
	if got := thrown(t, true); got != bc {
		t.Fatalf("native thrown %v, want %v", got, bc)
	}
}
