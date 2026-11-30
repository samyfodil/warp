package runtime

import "testing"

// A `.length` read's site calls jitcore.HandGetLength, which answers an array's, a typed array's and
// a flat ASCII string's length at once and leaves everything else to HandGetProp. Each row is node's
// value on both tiers, the sites seeing the receivers the fast path answers and those it must not.
func TestGetLengthKernelMatchesTheSpec(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"G1 array grows and shrinks", `(function(){ var a=[]; var r=[]; for(var i=0;i<5;i++){ a.push(i); r.push(a.length) } a.pop(); a.length=1; r.push(a.length); return r.join(',') })()`, "1,2,3,4,5,1"},
		{"G2 sparse array", `(function(){ var a=[1]; a[100000]=2; var n=0; for(var k=0;k<3;k++) n+=a.length; return n })()`, "300003"},
		{"G3 holey and frozen", `(function(){ var a=[,,3]; var b=Object.freeze([1,2]); return a.length+','+b.length })()`, "3,2"},
		{"G4 strings", `(function(){ var r=[]; for (var s of ['', 'abc', 'héllo', '😀', 'a'+'b'.repeat(40)+'c']) r.push(s.length); return r.join(',') })()`, "0,3,5,2,42"},
		{"G5 cons and slices", `(function(){ var s=''; var r=[]; for(var i=0;i<6;i++){ s=s+'xy'; r.push(s.length) } r.push(s.slice(3).length); return r.join(',') })()`, "2,4,6,8,10,12,9"},
		{"G6 plain object own length", `(function(){ var o={length:7}; var p={a:1,length:'x'}; var s=0; for(var i=0;i<3;i++) s+=o.length; return s+':'+p.length })()`, "21:x"},
		{"G7 getter and proto length", `(function(){ var o={get length(){ return 4 }}; var q=Object.create({length:9}); return o.length+','+q.length+','+String({}.length) })()`, "4,9,undefined"},
		{"G8 function and arguments", `(function(){ function f(a,b,c){ return arguments.length } return f.length+','+f(1,2)+','+(function(){}).bind(null).length })()`, "3,2,0"},
		{"G9 boxed string", `(function(){ var s=new String('abcd'); return s.length+','+Object('hé').length })()`, "4,2"},
		{"G10 mixed site", `(function(){ function len(x){ return x.length } var xs=[[1,2],new Uint8Array(3),'abcd',{length:5},new Float64Array(6),'éé',[]]; var r=[]; for(var k=0;k<20;k++) for(var x of xs) r.push(len(x)); return r.slice(-7).join(',') })()`, "2,3,4,5,6,2,0"},
		{"G11 typed array own length", `(function(){ var a=new Uint8Array(8); var n=0; for(var k=0;k<3;k++) n+=a.length; Object.defineProperty(a,'length',{value:2}); return n+','+a.length })()`, "24,2"},
		{"G12 typed array kind proto getter", `(function(){ var a=new Uint8Array(8); var r=[a.length]; Object.defineProperty(Uint8Array.prototype,'length',{get(){ return 3 },configurable:true}); try { r.push(a.length) } finally { delete Uint8Array.prototype.length } r.push(a.length); return r.join(',') })()`, "8,3,8"},
		{"G13 typed array reparented", `(function(){ var a=new Uint8Array(8); var b=new Uint8Array(4); Object.setPrototypeOf(b,{length:'p'}); var c=new Uint8Array(2); Object.setPrototypeOf(c,null); return a.length+','+b.length+','+String(c.length) })()`, "8,p,undefined"},
		{"G14 typed array detached and resizable", `(function(){ var a=new Int32Array(8); var r=[a.length]; a.buffer.transfer(); r.push(a.length); var buf=new ArrayBuffer(8,{maxByteLength:32}); var t=new Int32Array(buf); r.push(t.length); buf.resize(16); r.push(t.length); var f=new Int32Array(buf,0,2); buf.resize(4); r.push(f.length); return r.join(',') })()`, "8,0,2,4,0"},
		{"G15 typed array subclass and shared", `(function(){ class T extends Uint8Array { get length(){ return 1 } } class U extends Uint8Array {} var s=new Int32Array(new SharedArrayBuffer(16)); return new T(5).length+','+new U(5).length+','+s.length })()`, "1,5,4"},
		{"G16 null and undefined throw", `(function(){ var r=[]; for (var x of [null, undefined]) { try { x.length; r.push('no') } catch (e) { r.push(e instanceof TypeError) } } return r.join(',') })()`, "true,true"},
		{"G18 reparented subclass prototype", `(function(){ function FB(n){ return Reflect.construct(Uint8Array, [n], FB) } FB.prototype = {}; Object.setPrototypeOf(FB.prototype, Uint8Array.prototype); var b = FB(5); var s = 0; for (var i = 0; i < 3; i++) s += b.length + b.byteLength + b.byteOffset; return s+','+(b.buffer instanceof ArrayBuffer) })()`, "30,true"},
		{"G19 subclass prototype shadowed late", `(function(){ function FB(n){ return Reflect.construct(Uint8Array, [n], FB) } FB.prototype = {}; Object.setPrototypeOf(FB.prototype, Uint8Array.prototype); var b = FB(5); var r = []; for (var k = 0; k < 3; k++) r.push(b.length); Object.defineProperty(FB.prototype, 'length', {value: 9, configurable: true}); r.push(b.length); Object.defineProperty(FB.prototype, 'byteLength', {get(){ return 7 }}); r.push(b.byteLength); delete FB.prototype.length; r.push(b.length); return r.join(',') })()`, "5,5,5,9,7,5"},
		{"G20 subclass prototype reparented late", `(function(){ function FB(n){ return Reflect.construct(Uint8Array, [n], FB) } FB.prototype = {}; Object.setPrototypeOf(FB.prototype, Uint8Array.prototype); var b = FB(5); var r = [b.length, b.byteLength]; Object.setPrototypeOf(FB.prototype, {length: 'x', byteLength: 'y'}); r.push(b.length, b.byteLength); Object.setPrototypeOf(FB.prototype, Uint8Array.prototype); r.push(b.length); return r.join(',') })()`, "5,5,x,y,5"},
		{"G21 own key before reparenting", `(function(){ function FB(n){ return Reflect.construct(Uint8Array, [n], FB) } FB.prototype = {length: 4}; Object.setPrototypeOf(FB.prototype, Uint8Array.prototype); var b = FB(6); var P = {byteLength: 2}; Object.setPrototypeOf(P, Uint8Array.prototype); var c = new Uint8Array(3); Object.setPrototypeOf(c, P); return b.length+','+b.byteLength+','+c.length+','+c.byteLength })()`, "4,6,3,2"},
		{"G22 two subclass levels", `(function(){ var P1 = {}; Object.setPrototypeOf(P1, Uint8Array.prototype); var P2 = {}; Object.setPrototypeOf(P2, P1); var a = new Uint8Array(4); Object.setPrototypeOf(a, P2); var r = [a.length, a.byteLength]; Object.defineProperty(P1, 'length', {value: 'p1', configurable: true}); r.push(a.length, a.byteLength); return r.join(',') })()`, "4,4,p1,4"},
		{"G23 straight onto TypedArray.prototype", `(function(){ var P = {}; Object.setPrototypeOf(P, Object.getPrototypeOf(Uint8Array.prototype)); var a = new Float64Array(3); Object.setPrototypeOf(a, P); var r = [a.length, a.byteLength]; Object.defineProperty(Object.getPrototypeOf(Uint8Array.prototype), 'q', {value: 1, configurable: true}); r.push(a.length); return r.join(',') })()`, "3,24,3"},
		{"G17 primitives", `(function(){ Number.prototype.length=6; try { return (5).length+','+String(true.length)+','+String(Symbol().length) } finally { delete Number.prototype.length } })()`, "6,undefined,undefined"},
	})
}
