//go:build amd64 || arm64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// TestFuncObjCellShrink pins the function-object cell's inline capacity: a born function, its length
// and name deferred, is a LazyFuncDirectProps-slot cell (not a full DirectProps one), so its header
// Size is the smaller LazyFuncObjBodySize total, measured by the cell Size rather than timing. Runs
// both tiers: the machine-code birth (handMakeFunc) and the bytecode birth (newFunction) must agree.
func TestFuncObjCellShrink(t *testing.T) {
	const wantTotal = (mem.CellHeaderSize + value.LazyFuncObjBodySize + 7) &^ 7 // 56: 8 header + 48 body
	if wantTotal >= (mem.CellHeaderSize+value.FuncObjBodySize+7)&^7 {
		t.Fatalf("LazyFuncObjBodySize did not shrink below FuncObjBodySize")
	}
	for _, native := range []bool{false, true} {
		p := compileProgram(t, `(function(){ return function(){} })()`)
		m := mem.New(1<<28, 1<<20)
		opts := []Option{}
		if native {
			opts = append(opts, WithNative())
		} else {
		}
		v := New(m, opts...)
		if err := v.LoadProgram(p); err != nil {
			t.Fatalf("load: %v", err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatalf("builtins: %v", err)
		}
		g, err := v.Run()
		if err != nil {
			t.Fatalf("native=%v: %v", native, err)
		}
		if !g.IsFunction() {
			t.Fatalf("native=%v: result is not a function", native)
		}
		if got := int(m.Cell(mem.Ref(g.Ref())).Size); got != wantTotal {
			t.Errorf("native=%v: fn object cell Size = %d, want %d", native, got, wantTotal)
		}
	}
}

// TestZZLazyTail exercises lazy-.prototype materialization edge cases on both tiers. Each snippet
// returns a number that is nonzero only if all its assertions hold.
func TestLazyFuncTail(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		{"read_prototype", `(function(){ var f = function(){}; return f.prototype.constructor === f ? 1 : 0 })()`, 1},
		{"new_uses_proto", `(function(){ function F(){ this.x = 5 }; F.prototype.m = function(){ return this.x }; var o = new F(); return o.m() + (o instanceof F ? 100 : 0) })()`, 105},
		{"write_prototype", `(function(){ var f = function(){}; var p = {tag: 7}; f.prototype = p; return f.prototype.tag })()`, 7},
		{"hasOwn", `(function(){ var f = function(){}; return (f.hasOwnProperty("prototype")?1:0) + (f.hasOwnProperty("caller")?10:0) + (f.hasOwnProperty("arguments")?100:0) })()`, 111},
		{"getOwnNames", `(function(){ var f = function(a,b){}; var n = Object.getOwnPropertyNames(f); return n.indexOf("prototype")>=0 && n.indexOf("length")>=0 && n.indexOf("name")>=0 ? n.length : -1 })()`, 5},
		{"descriptor", `(function(){ var f = function(){}; var d = Object.getOwnPropertyDescriptor(f, "prototype"); return (d.writable?1:0) + (d.enumerable?10:0) + (d.configurable?100:0) })()`, 1},
		{"defineProp", `(function(){ var f = function(){}; Object.defineProperty(f, "prototype", {value: {z:9}}); return f.prototype.z })()`, 9},
		{"in_operator", `(function(){ var f = function(){}; return ("prototype" in f) && ("caller" in f) ? 1 : 0 })()`, 1},
		{"keys_skip", `(function(){ var f = function(){}; f.own = 3; return Object.keys(f).length + (Object.keys(f)[0]==="own"?10:0) })()`, 11},
		{"loop_then_reflect", `(function(){ var f=null; for(var i=0;i<50;i=i+1){ f = function(){ return i }; } return f.prototype.constructor === f ? f() : -1 })()`, 50},
		// --- fn-object cell shrink (FuncDirectProps=3) direct→extension boundary edge cases ---
		// A lazy function born with 2 props (length,name) gains user props past the 3-slot inline
		// capacity: a,b,c,d,e,f spill 3 to the direct block and the rest to a TagPropExt cell. Every
		// value must read back regardless of which block it lives in.
		{"spill_user_props", `(function(){ var f=function(){}; f.a=1;f.b=2;f.c=3;f.d=4;f.e=5;f.g=6; return f.a+f.b+f.c+f.d+f.e+f.g })()`, 21},
		// Own-key order is spec-visible: a lazily-materialized tail takes its BIRTH position (right
		// after length+name; sloppy: arguments, caller, prototype) BEFORE any user prop added while
		// lazy — matching V8 — and user props keep insertion order across the direct→ext block boundary.
		{"spill_order", `(function(){ var f=function(){}; f.a=1;f.b=2;f.c=3;f.d=4;f.e=5; var n=Object.getOwnPropertyNames(f); var ok = n[0]==="length" && n[1]==="name" && n[2]==="arguments" && n[3]==="caller" && n[4]==="prototype" && n.indexOf("prototype")<n.indexOf("a") && n.indexOf("a")<n.indexOf("b") && n.indexOf("b")<n.indexOf("c") && n.indexOf("c")<n.indexOf("d") && n.indexOf("d")<n.indexOf("e"); return ok ? 1 : -1 })()`, 1},
		// .prototype keeps index 2 even when materialized AFTER user props were added. A STRICT
		// function has no own caller/arguments, so the order is exactly V8's [length,name,prototype,a,b].
		{"prototype_index_after_userprops", `(function(){ "use strict"; var f=function(){}; f.a=1;f.b=2; f.prototype; var n=Object.getOwnPropertyNames(f); return n.indexOf("prototype")===2 && n.indexOf("a")===3 && n.indexOf("b")===4 ? 1 : -1 })()`, 1},
		// The tail rotation must permute correctly across the direct→extension boundary: 10 user props
		// (cap-3 direct + 7 in ext) then materialize — order stays [length,name,prototype,u0..u9] (V8).
		{"rotate_across_boundary", `(function(){ "use strict"; var f=function(){}; for(var i=0;i<10;i=i+1) f["u"+i]=i; f.prototype; var n=Object.getOwnPropertyNames(f); var ok=n[2]==="prototype"; for(var j=0;j<10;j=j+1){ if(n[3+j]!=="u"+j) ok=false } return ok?1:0 })()`, 1},
		// An accessor user prop survives the rotation intact (raw {0,accCell} + PropAccessor moved
		// verbatim): order [length,name,prototype,g,z] and the getter still runs.
		{"rotate_preserves_accessor", `(function(){ "use strict"; var f=function(){}; Object.defineProperty(f,"g",{get:function(){return 7},enumerable:true,configurable:true}); f.z=1; f.prototype; var n=Object.getOwnPropertyNames(f); return (n[2]==="prototype"&&n[3]==="g"&&n[4]==="z"?1:0) * f.g })()`, 7},
		// Delete a direct-block prop after the object spilled to ext: the survivors shift down (order
		// preserved) across the smaller boundary and every remaining prop stays readable.
		{"delete_across_boundary", `(function(){ var f=function(){}; f.a=1;f.b=2;f.c=3;f.d=4;f.e=5; delete f.b; return f.a+f.c+f.d+f.e + (("b" in f)?1000:0) + Object.keys(f).length })()`, 17},
		// A class constructor is born EAGER with exactly 3 props (length,name,prototype) — fits the
		// inline capacity with no spill; a static member then spills to ext and reads back.
		{"class_ctor_static", `(function(){ class C { static s(){ return 42 } }; C.extra = 8; return C.s() + C.extra + (C.name==="C"?100:0) })()`, 150},
		// Interleave materialization (reading .prototype) with a user prop crossing the boundary.
		{"materialize_then_spill", `(function(){ var f=function(){}; f.a=1; var pc = f.prototype.constructor===f?10:0; f.b=2; f.c=3; return f.a+f.b+f.c+pc })()`, 16},
	}
	for _, tc := range cases {
		for _, native := range []bool{false, true} {
			p := compileProgram(t, tc.src)
			m := mem.New(1<<28, 1<<20)
			opts := []Option{}
			if native {
				opts = append(opts, WithNative())
			} else {
			}
			v := New(m, opts...)
			if err := v.LoadProgram(p); err != nil {
				t.Fatalf("%s: load: %v", tc.name, err)
			}
			if err := v.InstallBuiltins(); err != nil {
				t.Fatalf("%s: builtins: %v", tc.name, err)
			}
			g, err := v.Run()
			if err != nil {
				t.Fatalf("%s (native=%v): %v", tc.name, native, err)
			}
			if g.Number() != tc.want {
				t.Errorf("%s (native=%v) = %v, want %v", tc.name, native, g.Number(), tc.want)
			}
		}
	}
}
