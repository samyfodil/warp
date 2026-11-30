//go:build amd64 || arm64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// plainCellTotal is the cell size of a plain object of direct capacity cap.
func plainCellTotal(cap int) int { return mem.CellHeaderSize + int(value.PlainBodySize(cap)) }

// TestPlainCellBirths pins the cell an object literal is born in, on both tiers: the size class
// that holds its properties (value.PlainCap), exactly its count past DirectProps, a full plain cell
// when the count is unknown (a spread) or large, and value.EmptyLitProps entries for {}.
func TestPlainCellBirths(t *testing.T) {
	cases := []struct {
		name, src string
		cap       int
	}{
		{"one", `(function(){ var r; for (var i = 0; i < 300; i++) r = {a: i}; return r })()`, 2},
		{"two", `(function(){ var r; for (var i = 0; i < 300; i++) r = {value: i, done: false}; return r })()`, 2},
		{"three", `(function(){ var r; for (var i = 0; i < 300; i++) r = {a: i, b: 2, c: 3}; return r })()`, 4},
		{"five", `(function(){ var r; for (var i = 0; i < 300; i++) r = {a: i, b: 2, c: 3, d: 4, e: 5}; return r })()`, 8},
		{"ten", `(function(){ var r; for (var i = 0; i < 300; i++) r = {a: i, b: 2, c: 3, d: 4, e: 5, f: 6, g: 7, h: 8, j: 9, k: 10}; return r })()`, 10},
		{"accessor", `(function(){ var r; for (var i = 0; i < 300; i++) r = {get a() { return 1 }, b: i}; return r })()`, 2},
		{"method", `(function(){ var r; for (var i = 0; i < 300; i++) r = {m() { return 1 }}; return r })()`, 2},
		{"spread", `(function(){ var s = {x: 1}, r; for (var i = 0; i < 300; i++) r = {...s, a: i}; return r })()`, value.DirectProps},
		{"empty", `(function(){ var r; for (var i = 0; i < 300; i++) r = {}; return r })()`, value.EmptyLitProps},
		{"iterResult", `(function*(){ yield 1 })().next()`, 2},
		{"arrayIter", `[1, 2][Symbol.iterator]()`, 4},
		{"ctor", `(function(){ function P(x) { this.x = x; this.y = 1 } var r; for (var i = 0; i < 300; i++) r = new P(i); return r })()`, 2},
		{"class", `(function(){ class Q { constructor(a) { this.a = a; this.b = a; this.c = a } } var r; for (var i = 0; i < 300; i++) r = new Q(i); return r })()`, 4},
		{"ctorInit", `(function(){ function C(x) { this.a = x; this.init() } C.prototype.init = function () { this.b = 2 }; var r; for (var i = 0; i < 300; i++) r = new C(i); return r })()`, value.DirectProps},
		{"ctorNone", `(function(){ function E() {} var r; for (var i = 0; i < 300; i++) r = new E(); return r })()`, value.DirectProps},
		{"ctorFields", `(function(){ class F { f = 1; constructor() { this.g = 2 } } var r; for (var i = 0; i < 300; i++) r = new F(); return r })()`, value.DirectProps},
		{"derived", `(function(){ class B { constructor() { this.b = 1 } } class D extends B { constructor() { super(); this.d = 2 } } var r; for (var i = 0; i < 300; i++) r = new D(); return r })()`, value.DirectProps},
	}
	for _, tc := range cases {
		for _, native := range []bool{false, true} {
			g, m := runExoCase(t, tc.src, native, false)
			if !g.IsObjectLike() {
				t.Fatalf("%s native=%v: not an object", tc.name, native)
			}
			if got, want := int(m.Cell(mem.Ref(g.Ref())).Size), plainCellTotal(tc.cap); got != want {
				t.Errorf("%s native=%v: cell Size = %d, want %d", tc.name, native, got, want)
			}
		}
	}
}

// TestPlainCellOwnProps covers small plain cells' own properties across their direct blocks and
// the extension cells past them: reads and writes at sites that also see larger objects (a cached
// index past a small cell's capacity), order, deletes, accessors, reflection, copies and
// prototypes. Expected values are node v26's.
func TestPlainCellOwnProps(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		{"emptyGrow", `(function(){ var s=0; for (var i=0;i<300;i++) { var o={}; o.a=1;o.b=2;o.c=3;o.d=4;o.e=5;o.f=6; s+=o.f+o.e+o.a } var p={}; p.x=1;p.y=2;p.z=3;p.w=4;p.v=5; return s + Object.keys(p).join("").length*10000 })()`, 53600},
		{"grow", `(function(){ var o={a:1}; o.b=2;o.c=3;o.d=4;o.e=5; return o.a+o.b+o.c+o.d+o.e + Object.keys(o).length*100 })()`, 515},
		{"poly", `(function(){ function k(o){ return o.k } var big={p0:0,p1:1,p2:2,p3:3,p4:4,k:5}, s=0; for (var i=0;i<300;i++) { var sm={a:i,b:1}; sm.k=7; s+=k(big)+k(sm) } return s })()`, 3600},
		{"polyWrite", `(function(){ function w(o,v){ o.k=v } var big={p0:0,p1:1,p2:2,p3:3,p4:4,k:5}, s=0; for (var i=0;i<300;i++) { var sm={a:i,b:1}; sm.k=0; w(big,i); w(sm,2); s+=sm.k+big.k-i } return s })()`, 600},
		{"polyMiss", `(function(){ function k(o){ return o.k } var big={p0:0,p1:1,p2:2,p3:3,p4:4,k:5}, s=0; for (var i=0;i<300;i++) { var sm={a:i,b:1}; var x=k(sm); s+=k(big)+(x===undefined?1:0) } return s })()`, 1800},
		{"ext", `(function(){ var s=0; for (var i=0;i<300;i++) { var o={a:i}; o.b=1;o.c=2;o.d=3;o.e=4; s+=o.e+o.d+o.c+o.b+o.a } return s })()`, 47850},
		{"order", `(function(){ var o={z:1,y:2}; o.x=3;o.w=4; return Object.keys(o).join()==="z,y,x,w" ? 1 : 0 })()`, 1},
		{"delete", `(function(){ var o={a:1,b:2}; o.c=3;o.d=4; delete o.a; delete o.c; o.e=5; return o.b+o.d+o.e + (("a" in o)?100:0) + Object.keys(o).join().length*1000 })()`, 5011},
		{"accessor", `(function(){ var o={h:5}; Object.defineProperty(o,"g",{get:function(){return this.h*2},configurable:true}); o.i=1; o.j=2; return o.g+o.h+o.i+o.j })()`, 18},
		{"hasOwn", `(function(){ var s=0; for (var i=0;i<300;i++) { var o={x:1}; o.y=2;o.z=3; s+=(o.hasOwnProperty("z")?1:0)+(Object.hasOwn(o,"x")?10:0)+(o.hasOwnProperty("q")?100:0) } return s })()`, 3300},
		{"forin", `(function(){ var o={a:1}; o.b=2;o.c=3; var s=""; for (var k in o) s+=k; return s==="abc" ? 1 : 0 })()`, 1},
		{"assign", `(function(){ var o={a:1,b:2}; o.c=3; var p=Object.assign({},o); return p.a+p.b+p.c + Object.keys(p).length*100 })()`, 306},
		{"spread", `(function(){ var s=0; for (var i=0;i<300;i++) { var o={a:1}; o.b=2;o.c=3; var p={...o}; s+=p.a+p.b+p.c } return s })()`, 1800},
		{"spreadInto", `(function(){ var o={a:1,b:2,c:3,d:4,e:5}; var p={x:0,...o}; return p.x+p.a+p.e + Object.keys(p).length*100 })()`, 606},
		{"json", `(function(){ var o={a:1}; o.b=[2]; o.c="x"; return JSON.stringify(o)==='{"a":1,"b":[2],"c":"x"}' ? 1 : 0 })()`, 1},
		{"freeze", `(function(){ "use strict"; var o={a:1}; o.b=2; o.c=3; Object.freeze(o); try { o.c=5 } catch(e) { return o.c + (Object.isFrozen(o)?10:0) } return -1 })()`, 13},
		{"proto", `(function(){ var p={m:function(){ return this.v }}; p.n=2; p.q=3; var s=0; for (var i=0;i<300;i++) { var o=Object.create(p); o.v=i; s+=o.m()+o.q } return s })()`, 45750},
		{"protoSmall", `(function(){ var base={a:1}; base.b=2; base.c=3; var s=0; for (var i=0;i<300;i++) { var o={__proto__:base, x:i}; s+=o.c+o.a+o.x } return s })()`, 46050},
		{"getIndex", `(function(){ var o={a:1}; o.b=2;o.c=3; var s=0, ks=["a","b","c","d"]; for (var i=0;i<300;i++) { var v=o[ks[i&3]]; s+=v===undefined?100:v } return s })()`, 7950},
		{"descriptor", `(function(){ var o={x:1}; Object.defineProperty(o,"y",{value:2,enumerable:false}); o.z=3; var d=Object.getOwnPropertyDescriptor(o,"y"); return o.y+o.z + (d.enumerable?100:0) + Object.getOwnPropertyNames(o).length*10 })()`, 35},
		{"exactPast", `(function(){ var s=0; for (var i=0;i<300;i++) { var o={a:i,b:1,c:2,d:3,e:4,f:5,g:6,h:7,j:8,k:9}; o.l=10; s+=o.k+o.j+o.l+o.a } return s })()`, 52950},
		{"newArrayEnum", `(function(){ var o={a:1,b:2}; o.c=3; return Object.keys(o).length + Object.values(o).join("").length*10 + Object.entries(o).length*100 })()`, 333},
		{"iterResult", `(function(){ function* g(){ yield 1; yield 2 } var it=g(), s=0, r; while (!(r=it.next()).done) { r.x=10; r.y=100; s+=r.value+r.x+r.y } return s + (r.value===undefined?1000:0) })()`, 1223},
		{"arrayIter", `(function(){ var it=[5,6][Symbol.iterator](); it.tag=1; it.more=2; var a=it.next(), b=it.next(), c=it.next(); return a.value+b.value+it.tag+it.more + (c.done?100:0) + Object.keys(it).length*1000 })()`, 2114},
		{"forOf", `(function(){ var s=0; for (var i=0;i<100;i++) for (var v of [i,1,2]) s+=v; var m=new Map([[1,2],[3,4]]); for (var [k,w] of m) s+=k*w; return s })()`, 5264},
		{"ctorInit", `(function(){ function C(){ this.a=1; this.init() } C.prototype.init=function(){ this.b=2; this.c=3; this.d=4 }; var s=0; for (var i=0;i<300;i++) { var c=new C(); s+=c.a+c.b+c.c+c.d + Object.keys(c).length } return s })()`, 4200},
		{"ctorReturn", `(function(){ function R(){ this.a=1; return {z:5} } function S(){ this.a=1; return 3 } var s=0; for (var i=0;i<300;i++) { s+=new R().z + new S().a } return s })()`, 1800},
		{"ctorBase", `(function(){ function B(){ this.a=1 } function D(){ B.call(this); this.b=2; this.c=3 } D.prototype=Object.create(B.prototype); var s=0; for (var i=0;i<300;i++) { var d=new D(); s+=d.a+d.b+d.c + (d instanceof B?10:0) } return s })()`, 4800},
		{"inst", `(function(){ class P { constructor(x){ this.x=x; this.y=1 } get s(){ return this.x+this.y } } var t=0; for (var i=0;i<300;i++) { var p=new P(i); p.z=1; t+=p.s+p.z } return t })()`, 45450},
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

// TestKeyedProbeSmallCell reads, tests and writes computed keys on small plain cells at sites whose
// keyed inline cache entry holds an index from a larger object: the index lies past the small
// cell's direct block, where the next cell's words (here values that are the key itself) must
// never pass for an entry. Expected values are node v26's.
func TestKeyedProbeSmallCell(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		{"read", `(function(){ var key=["k"][0]; function g(o,k){ return o[k] } var big={p0:0,p1:1,p2:2,p3:3,p4:4,p5:5,k:6}, bad=0; for (var i=0;i<300;i++) { g(big,key); var sm={a:i}; var n={a:key,b:key,c:key,d:key,e:key,f:key,g:key,h:key}; if (g(sm,key)!==undefined) bad++; if (g(n,key)!==undefined) bad++ } return bad + g(big,key)*1000 })()`, 6000},
		{"readExt", `(function(){ var key=["k"][0]; function g(o,k){ return o[k] } var big={p0:0,p1:1,p2:2,p3:3,p4:4,p5:5,p6:6,p7:7}; big.q=8; big.k=9; var bad=0; for (var i=0;i<300;i++) { g(big,key); var sm={a:i,b:key}; var n={a:key,b:key,c:key,d:key}; if (g(sm,key)!==undefined) bad++; if (g(n,key)!==undefined) bad++ } return bad + g(big,key)*1000 })()`, 9000},
		{"smallOwn", `(function(){ var key=["k"][0]; function g(o,k){ return o[k] } var big={p0:0,p1:1,p2:2,p3:3,p4:4,p5:5,k:6}, s=0; for (var i=0;i<300;i++) { g(big,key); var sm={a:i}; sm.b=1; sm.c=2; sm.k=i; var n={a:key,b:key,c:key,d:key}; s+=g(sm,key)-i } return s })()`, 0},
		{"in", `(function(){ var key=["k"][0]; var big={p0:0,p1:1,p2:2,p3:3,p4:4,p5:5,k:6}, bad=0; for (var i=0;i<300;i++) { if (!(key in big)) bad+=1000; var sm={a:i}; var n={a:key,b:key,c:key,d:key,e:key,f:key,g:key,h:key}; if (key in sm) bad++ } return bad })()`, 0},
		{"write", `(function(){ var key=["k"][0]; function w(o,k,v){ o[k]=v } var big={p0:0,p1:1,p2:2,p3:3,p4:4,p5:5,k:6}, bad=0; for (var i=0;i<300;i++) { w(big,key,i); var sm={a:i}; var n={a:key,b:key,c:key,d:key,e:key,f:key,g:key,h:key}; w(sm,key,7); if (sm.k!==7 || sm.a!==i || n.a!==key || n.h!==key) bad++ } return bad + big.k })()`, 299},
		{"definition", `(function(){ var s=0; for (var i=0;i<300;i++) { var exp={}; var def={a:function(){ return 1 }, b:function(){ return 2 }}; var junk={x:"a",y:"b",z:"a",w:"b"}; for (var k in def) Object.defineProperty(exp,k,{enumerable:true,get:def[k]}); s+=exp.a+exp.b } return s })()`, 900},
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
