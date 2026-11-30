//go:build amd64 || arm64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// exoCellTotal is the cell size of an exotic object born with one direct entry.
const exoCellTotal = (mem.CellHeaderSize + value.ExoObjBodySize + 7) &^ 7

// runExoCase runs src on a fresh VM (native or not, GC stress or not) and returns its result.
func runExoCase(t *testing.T, src string, native, stress bool) (value.Value, *mem.Memory) {
	t.Helper()
	g, m, _ := runExoVM(t, src, native, stress)
	return g, m
}

// runExoVM is runExoCase returning the VM too, its jobs run.
func runExoVM(t *testing.T, src string, native, stress bool) (value.Value, *mem.Memory, *VM) {
	t.Helper()
	p := compileProgram(t, src)
	m := mem.New(1<<28, 1<<20)
	var opts []Option
	if native {
		opts = append(opts, WithNative())
	}
	v := New(m, opts...)
	if err := v.LoadProgram(p); err != nil {
		t.Fatalf("load: %v", err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatalf("builtins: %v", err)
	}
	if stress {
		v.mem.SetGCStress(true)
	}
	g, err := v.Run()
	if err != nil {
		t.Fatalf("native=%v stress=%v: %v", native, stress, err)
	}
	if err := v.RunJobs(); err != nil {
		t.Fatalf("native=%v stress=%v: jobs: %v", native, stress, err)
	}
	return g, m, v
}

// TestExoCellBirths pins the cell an array is born in, on every birth path: one direct entry
// (value.ExoDirectProps), not a plain object's DirectProps. Array.prototype keeps a plain cell.
func TestExoCellBirths(t *testing.T) {
	cases := []struct{ name, src string }{
		{"literal", `(function(){ var r; for (var i = 0; i < 300; i++) r = [i, 2, 3]; return r })()`},
		{"empty", `(function(){ var r; for (var i = 0; i < 300; i++) r = []; return r })()`},
		{"reserve", `(function(){ var r = []; r.push(1); r.push(2); return r })()`},
		{"ctor", `(function(){ var r; for (var i = 0; i < 300; i++) r = new Array(3); return r })()`},
		{"rest", `(function(){ function f(a, ...r) { return r } var r; for (var i = 0; i < 300; i++) r = f(1, 2, 3); return r })()`},
		{"slice", `(function(){ var a = [1, 2, 3, 4], r; for (var i = 0; i < 300; i++) r = a.slice(1, 3); return r })()`},
		{"from", `Array.from("abc")`},
		{"map", `[1, 2, 3].map(function(x){ return x * 2 })`},
	}
	for _, tc := range cases {
		for _, native := range []bool{false, true} {
			g, m := runExoCase(t, tc.src, native, false)
			if !g.IsObjectLike() {
				t.Fatalf("%s native=%v: not an object", tc.name, native)
			}
			if got := int(m.Cell(mem.Ref(g.Ref())).Size); got != exoCellTotal {
				t.Errorf("%s native=%v: array cell Size = %d, want %d", tc.name, native, got, exoCellTotal)
			}
		}
	}
	g, m := runExoCase(t, `Array.prototype`, false, false)
	if got := int(m.Cell(mem.Ref(g.Ref())).Size); got != (mem.CellHeaderSize+value.ObjBodySize+7)&^7 {
		t.Errorf("Array.prototype cell Size = %d, want a plain cell", got)
	}
}

// TestExoCellOwnProps covers an exotic cell's own properties across its one-slot direct block and
// the extension cells past it: reads, writes, order, deletes, accessors, reflection and copies.
// Expected values are node v26's.
func TestExoCellOwnProps(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		{"spill", `(function(){ var a=[1,2,3]; a.x=1;a.y=2;a.z=3;a.w=4; return a.x+a.y+a.z+a.w + a.length*100 })()`, 310},
		{"order", `(function(){ var a=[1,2]; a.x=1;a.y=2;a.z=3; return Object.keys(a).join()==="0,1,x,y,z" ? 1 : 0 })()`, 1},
		{"many", `(function(){ var a=[]; for (var i=0;i<20;i++) a["k"+i]=i; var s=0; for (var j=0;j<20;j++) s+=a["k"+j]; return s + Object.keys(a).length*1000 })()`, 20190},
		{"overwrite", `(function(){ var a=[0]; a.p=1;a.q=2;a.r=3; a.p=10;a.r=30; return a.p+a.q+a.r })()`, 42},
		{"delete", `(function(){ var a=[5]; a.x=1;a.y=2;a.z=3; delete a.x; delete a.z; return a.y + (("x" in a)?100:0) + Object.keys(a).join().length*1000 })()`, 3002},
		{"accessor", `(function(){ var a=[]; a.h=5; Object.defineProperty(a,"g",{get:function(){return this.h*2},configurable:true}); a.i=1; return a.g+a.h+a.i })()`, 16},
		{"hasOwn", `(function(){ var a=[1]; a.x=1;a.y=2; return (a.hasOwnProperty("y")?1:0)+(Object.hasOwn(a,"x")?10:0)+(a.hasOwnProperty("z")?100:0) })()`, 11},
		{"forin", `(function(){ var a=[7,8]; a.x=1;a.y=2; var s=""; for (var k in a) s+=k; return s==="01xy" ? 1 : 0 })()`, 1},
		{"assign", `(function(){ var a=[1,2]; a.x=3;a.y=4; var o=Object.assign({},a); return o[0]+o[1]+o.x+o.y + Object.keys(o).length*100 })()`, 410},
		{"spread", `(function(){ var a=[1]; a.x=2;a.y=3; var o={...a}; return o[0]+o.x+o.y })()`, 6},
		{"json", `(function(){ var a=[1,2]; a.x=3; return JSON.stringify(a)==="[1,2]" ? 1 : 0 })()`, 1},
		{"freeze", `(function(){ "use strict"; var a=[1]; a.x=1;a.y=2; Object.freeze(a); try { a.y=5 } catch(e) { return a.y + (Object.isFrozen(a)?10:0) } return -1 })()`, 12},
		{"descriptor", `(function(){ var a=[]; a.x=1; Object.defineProperty(a,"y",{value:2,enumerable:false}); var d=Object.getOwnPropertyDescriptor(a,"y"); return a.y + (d.enumerable?100:0) + Object.getOwnPropertyNames(a).length*10 })()`, 32},
		{"pushAfter", `(function(){ var a=[]; a.x=1;a.y=2; a.push(3); a.push(4); return a.length*10 + a[1] + a.x + a.y })()`, 27},
		{"methods", `(function(){ return [3,1,2].sort().join("") === "123" && Object.getOwnPropertyNames(Array.prototype).length > 30 ? 1 : 0 })()`, 1},
		{"subclass", `(function(){ class A extends Array { constructor(){ super(); this.tag=7; this.u=1 } } var a=new A(); a.push(1); return a.tag + a.u + a.length*10 + (a instanceof A ? 100 : 0) })()`, 118},
		{"match", `(function(){ var m=/b(c)/.exec("abcd"); m.extra=1; return m.index + m.input.length*10 + m.extra*100 + m[1].length*1000 })()`, 1141},
		{"matchCompiled", `(function(){ var t=/x(\d)/; t.compile("y(\\w)"); var m="ayb".match(t); return (JSON.stringify(m)==='["yb","b"]'?1:0) + m.index*10 + m.input.length*100 + (m.groups===undefined?1000:0) })()`, 1311},
		{"restUse", `(function(){ function f(a, ...r){ r.x = 1; return r.length*10 + r[0] + r[1] + r.x } var s=0; for (var i=0;i<300;i++) s += f(1,2,3); return s })()`, 7800},
		{"loopIC", `(function(){ var s=0; for (var i=0;i<200;i++) { var a=[i]; a.x=i; a.y=1; a.z=2; s+=a.x+a.y+a.z } return s })()`, 20500},
	}
	for _, tc := range cases {
		for _, native := range []bool{false, true} {
			for _, stress := range []bool{false, true} {
				g, _ := runExoCase(t, tc.src, native, stress)
				if g.Number() != tc.want {
					t.Errorf("%s (native=%v stress=%v) = %v, want %v", tc.name, native, stress, g.Number(), tc.want)
				}
			}
		}
	}
}

// TestExoCellPromises pins the cell a promise is born in on every birth path, and covers a promise's
// own properties past its one direct entry, an own then included. Expected values are node v26's.
func TestExoCellPromises(t *testing.T) {
	births := []struct{ name, src string }{
		{"resolve", `Promise.resolve(1)`},
		{"ctor", `new Promise(function(){})`},
		{"then", `(function(){ var p = Promise.resolve(1), r; for (var i = 0; i < 300; i++) r = p.then(function(){}); return r })()`},
		{"async", `(async function(){})()`},
	}
	for _, tc := range births {
		for _, native := range []bool{false, true} {
			g, m := runExoCase(t, tc.src, native, false)
			if got := int(m.Cell(mem.Ref(g.Ref())).Size); got != exoCellTotal {
				t.Errorf("%s native=%v: promise cell Size = %d, want %d", tc.name, native, got, exoCellTotal)
			}
		}
	}
	cases := []struct {
		name string
		src  string
		want float64
	}{
		{"ownThen", `var o={r:0}; var p=Promise.resolve(1); p.a=1;p.b=2; p.then=function(res){ res(40+p.a+p.b-1) }; Promise.resolve().then(function(){ return p }).then(function(v){ o.r=v }); o`, 42},
		{"subclass", `class P extends Promise { constructor(e){ super(e); this.x=1; this.y=2; this.z=3 } } var o={r:0}; var p=new P(function(r){ r(5) }); p.then(function(v){ o.r = v + p.x + p.y + p.z + (p instanceof P ? 100 : 0) }); o`, 111},
		{"await", `var o={r:0}; (async function(){ var s=0; for (var i=0;i<50;i++) { s += await Promise.resolve(i) } o.r = s })(); o`, 1225},
		{"all", `var o={r:0}; Promise.all([1,Promise.resolve(2),3]).then(function(a){ a.x=1; a.y=2; o.r = a[0]+a[1]+a[2]+a.x+a.y }); o`, 9},
		{"props", `var o={r:0}; var p=Promise.resolve(3); p.u=1;p.v=2;p.w=3; o.r = p.u+p.v+p.w + Object.keys(p).length*10; o`, 36},
	}
	for _, tc := range cases {
		for _, native := range []bool{false, true} {
			for _, stress := range []bool{false, true} {
				g, _, v := runExoVM(t, tc.src, native, stress)
				r, err := v.GetProperty(g, "r")
				if err != nil {
					t.Fatalf("%s: %v", tc.name, err)
				}
				if r.Number() != tc.want {
					t.Errorf("%s (native=%v stress=%v) = %v, want %v", tc.name, native, stress, r.Number(), tc.want)
				}
			}
		}
	}
}

// TestExoCellTypedArrays pins the cells typed arrays, ArrayBuffers and DataViews are born in on
// their birth paths (the kernels' included), and covers their own properties past the direct
// entry. Expected values are node v26's.
func TestExoCellTypedArrays(t *testing.T) {
	births := []struct{ name, src string }{
		{"u8", `(function(){ var r; for (var i = 0; i < 300; i++) r = new Uint8Array(4); return r })()`},
		{"u8buf", `(function(){ var b = new ArrayBuffer(8), r; for (var i = 0; i < 300; i++) r = new Uint8Array(b, 1, 2); return r })()`},
		{"subarray", `(function(){ var u = new Uint8Array(8), r; for (var i = 0; i < 300; i++) r = u.subarray(1, 3); return r })()`},
		{"buffer", `new Uint8Array(4).buffer`},
		{"ab", `new ArrayBuffer(8)`},
		{"f64", `new Float64Array(2)`},
		{"dataview", `new DataView(new ArrayBuffer(4))`},
	}
	for _, tc := range births {
		for _, native := range []bool{false, true} {
			g, m := runExoCase(t, tc.src, native, false)
			if got := int(m.Cell(mem.Ref(g.Ref())).Size); got != exoCellTotal {
				t.Errorf("%s native=%v: cell Size = %d, want %d", tc.name, native, got, exoCellTotal)
			}
		}
	}
	cases := []struct {
		name string
		src  string
		want float64
	}{
		{"props", `(function(){ var u=new Uint8Array([1,2]); u.x=3;u.y=4;u.z=5; return u[0]+u[1]+u.x+u.y+u.z + Object.keys(u).length*100 })()`, 515},
		{"subProps", `(function(){ var s=0; var u=new Uint8Array(8); for (var i=0;i<100;i++) { var v=u.subarray(i%4, 8); v.tag=i; v.k=1; s+=v.tag+v.k+v.length } return s })()`, 5700},
		{"abProps", `(function(){ var b=new ArrayBuffer(4); b.a=1;b.b=2; return b.a+b.b+b.byteLength })()`, 7},
		{"subclass", `(function(){ class B extends Uint8Array { constructor(n){ super(n); this.p=1; this.q=2 } } var b=new B(3); b[0]=7; return b.p+b.q+b[0]+b.length*10 + (b instanceof B ? 100 : 0) })()`, 140},
	}
	for _, tc := range cases {
		for _, native := range []bool{false, true} {
			for _, stress := range []bool{false, true} {
				g, _ := runExoCase(t, tc.src, native, stress)
				if g.Number() != tc.want {
					t.Errorf("%s (native=%v stress=%v) = %v, want %v", tc.name, native, stress, g.Number(), tc.want)
				}
			}
		}
	}
}

// TestExoCellCollections pins the cells Maps and Sets (handCollectionNew) and generator objects are
// born in, and covers their own properties past the direct entry. Expected values are node v26's.
func TestExoCellCollections(t *testing.T) {
	births := []struct {
		name, src string
		native    bool
	}{
		{"map", `(function(){ var r; for (var i = 0; i < 300; i++) r = new Map(); return r })()`, true},
		{"set", `(function(){ var r; for (var i = 0; i < 300; i++) r = new Set(); return r })()`, true},
		{"gen", `(function*(){ yield 1 })()`, false},
		{"genNative", `(function*(){ yield 1 })()`, true},
	}
	for _, tc := range births {
		g, m := runExoCase(t, tc.src, tc.native, false)
		if got := int(m.Cell(mem.Ref(g.Ref())).Size); got != exoCellTotal {
			t.Errorf("%s native=%v: cell Size = %d, want %d", tc.name, tc.native, got, exoCellTotal)
		}
	}
	cases := []struct {
		name string
		src  string
		want float64
	}{
		{"mapProps", `(function(){ var s=0; for (var i=0;i<100;i++) { var m=new Map(); m.a=1;m.b=2;m.c=3; m.set(i,2); s+=m.a+m.b+m.c+m.get(i)+m.size*10 } return s })()`, 1800},
		{"setProps", `(function(){ var s=new Set([1,2]); s.x=4;s.y=5; return s.x+s.y+s.size*100 + Object.keys(s).length*1000 })()`, 2209},
		{"genProps", `(function(){ var g=(function*(){ yield 1; yield 2 })(); g.x=5; g.y=6; var s=0; for (var v of g) s+=v; return s+g.x+g.y })()`, 14},
		{"subclass", `(function(){ class M extends Map { constructor(){ super(); this.p=1; this.q=2 } } var m=new M(); m.set("k",3); return m.p+m.q+m.get("k") + (m instanceof M ? 100 : 0) })()`, 106},
	}
	for _, tc := range cases {
		for _, native := range []bool{false, true} {
			for _, stress := range []bool{false, true} {
				g, _ := runExoCase(t, tc.src, native, stress)
				if g.Number() != tc.want {
					t.Errorf("%s (native=%v stress=%v) = %v, want %v", tc.name, native, stress, g.Number(), tc.want)
				}
			}
		}
	}
}

// TestExoCellRegExps pins the cell a RegExp literal's object is born in: one direct entry, its own
// lastIndex, and covers own properties past it. Expected values are node v26's.
func TestExoCellRegExps(t *testing.T) {
	for _, native := range []bool{false, true} {
		g, m := runExoCase(t, `(function(){ var r; for (var i = 0; i < 300; i++) r = /a(b)/g; return r })()`, native, false)
		if got := int(m.Cell(mem.Ref(g.Ref())).Size); got != exoCellTotal {
			t.Errorf("literal native=%v: cell Size = %d, want %d", native, got, exoCellTotal)
		}
	}
	cases := []struct {
		name string
		src  string
		want float64
	}{
		{"exec", `(function(){ var s=0; for (var i=0;i<50;i++) { var r=/a(b)/g; r.x=i; r.y=1; s += r.exec("xab").index + r.lastIndex + r.x + r.y } return s })()`, 1475},
		{"sticky", `(function(){ var r=/b/y; r.lastIndex=1; var ok=r.test("ab"); r.extra=2; return (ok?1:0) + r.lastIndex*10 + r.extra*100 + Object.keys(r).length*1000 })()`, 1221},
		{"replace", `(function(){ var r=/-/g; r.p=1; r.q=2; return "a-b-c".replace(r, "+").length*100 + r.p + r.q + r.lastIndex*10 })()`, 503},
		{"ctor", `(function(){ var r=new RegExp("b", "g"); r.u=3; r.v=4; return r.u + r.v + (r.test("ab")?10:0) + r.lastIndex*100 })()`, 217},
	}
	for _, tc := range cases {
		for _, native := range []bool{false, true} {
			for _, stress := range []bool{false, true} {
				g, _ := runExoCase(t, tc.src, native, stress)
				if g.Number() != tc.want {
					t.Errorf("%s (native=%v stress=%v) = %v, want %v", tc.name, native, stress, g.Number(), tc.want)
				}
			}
		}
	}
}

// TestExoCellBoundFunctions pins the cell a bound function is born in, a function object's (its
// length, name and an anonymous one's non-constructor marker fill it), and covers own properties
// past it. Expected values are node v26's.
func TestExoCellBoundFunctions(t *testing.T) {
	const fnCellTotal = (mem.CellHeaderSize + value.FuncObjBodySize + 7) &^ 7
	for _, src := range []string{`(function(){}).bind(null)`, `(function(){ var res; new Promise(function(r){ res = r }); return res })()`} {
		for _, native := range []bool{false, true} {
			g, m := runExoCase(t, src, native, false)
			if got := int(m.Cell(mem.Ref(g.Ref())).Size); got != fnCellTotal {
				t.Errorf("%s native=%v: cell Size = %d, want %d", src, native, got, fnCellTotal)
			}
		}
	}
	cases := []struct {
		name string
		src  string
		want float64
	}{
		{"bind", `(function(){ var f=function(a,b){ return a+b+this.k }.bind({k:1}, 2); f.x=3; f.y=4; return f(5) + f.x + f.y + f.length*100 + (f.name==="bound "?1000:0) })()`, 1115},
		{"names", `(function(){ var f=function g(){}.bind(null); f.x=1; f.y=2; return Object.getOwnPropertyNames(f).join()==="length,name,x,y" && f.name==="bound g" ? 1 : 0 })()`, 1},
		{"resolver", `(function(){ var res; new Promise(function(r){ res = r }); res.a=1; res.b=2; return res.a + res.b + res.length*10 + (res.name===""?100:0) + Object.getOwnPropertyNames(res).length*1000 })()`, 4113},
		{"newBound", `(function(){ function P(a,b){ this.s=a+b } var B=P.bind(null, 1); B.z=5; var o=new B(2); return o.s + B.z + (o instanceof P ? 100 : 0) })()`, 108},
	}
	for _, tc := range cases {
		for _, native := range []bool{false, true} {
			for _, stress := range []bool{false, true} {
				g, _ := runExoCase(t, tc.src, native, stress)
				if g.Number() != tc.want {
					t.Errorf("%s (native=%v stress=%v) = %v, want %v", tc.name, native, stress, g.Number(), tc.want)
				}
			}
		}
	}
}
