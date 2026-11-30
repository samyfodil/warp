//go:build amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// An integer-indexed read of a TypedArray loads straight from the buffer in lowered code
// (compile.emitTypedArrayRead). Every row is node's value on every tier, including edge values,
// indices that must not reach the prototype, detached/resized/length-tracking/shared views, and
// the kinds the arm leaves to the service.
func TestTypedArrayIndexedReadMatchesTheSpec(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"A1 int32 sum", `(function(){ var a=new Int32Array(8); for(var j=0;j<8;j=j+1){ a[j]=j+1; } var s=0; for(var k=0;k<125;k=k+1){ for(var i=0;i<a.length;i=i+1){ s=s+a[i]; } } return s })()`, "4500"},
		{"A2 int32 negatives", `(function(){ var a=new Int32Array([-1,-2147483648,2147483647,0]); var r=[]; for(var i=0;i<a.length;i++) r.push(a[i]); return r.join(',') })()`, "-1,-2147483648,2147483647,0"},
		{"A3 float64 specials", `(function(){ var a=new Float64Array([NaN,-0,Infinity,-Infinity,1.5,5e-324]); var r=[]; for(var i=0;i<a.length;i++) r.push(Object.is(a[i],-0)?'-0':String(a[i])); return r.join(',') })()`, "NaN,-0,Infinity,-Infinity,1.5,5e-324"},
		{"A4 uint8 and clamped", `(function(){ var a=new Uint8Array([0,1,255,256,-1]); var b=new Uint8ClampedArray([0,300,-5,128]); var r=[]; for(var i=0;i<a.length;i++) r.push(a[i]); for(var i=0;i<b.length;i++) r.push(b[i]); return r.join(',') })()`, "0,1,255,0,255,0,255,0,128"},
		{"A5 uint32 high", `(function(){ var a=new Uint32Array([4294967295,2147483648,1]); var s=0; for(var i=0;i<a.length;i++) s+=a[i]; return s })()`, "6442450944"},
		{"A6 out of bounds no proto", `(function(){ Object.prototype[5]='P'; Int32Array.prototype[6]='Q'; try { var a=new Int32Array(3); return [a[3],a[5],a[6],a[100]].join('/') } finally { delete Object.prototype[5]; delete Int32Array.prototype[6] } })()`, "///"},
		{"A7 odd indices", `(function(){ var a=new Int32Array([7,8]); return [a[-1],a[1.5],a['1'],a[-0],a[NaN]].join('/') })()`, "//8/7/"},
		{"A8 byteOffset view", `(function(){ var buf=new ArrayBuffer(24); var w=new Int32Array(buf); for(var i=0;i<6;i++) w[i]=i*10; var v=new Int32Array(buf,8,2); var r=[]; for(var i=0;i<3;i++) r.push(v[i]); return r.join('/') })()`, "20/30/"},
		{"A9 detached by transfer", `(function(){ var a=new Int32Array([1,2,3]); var s=0; for(var i=0;i<3;i++) s+=a[i]; a.buffer.transfer(); var r=[]; for(var i=0;i<3;i++) r.push(a[i]); return s+':'+r.join('/')+':'+a.length })()`, "6://:0"},
		{"A10 resizable shrink fixed view", `(function(){ var buf=new ArrayBuffer(16,{maxByteLength:32}); var a=new Int32Array(buf,0,4); a[3]=9; var r=[]; for(var i=0;i<4;i++) r.push(a[i]); buf.resize(8); for(var i=0;i<4;i++) r.push(a[i]); return r.join('/') })()`, "0/0/0/9////"},
		{"A11 length tracking", `(function(){ var buf=new ArrayBuffer(8,{maxByteLength:32}); var a=new Int32Array(buf); a[1]=5; buf.resize(16); a[3]=7; var r=[]; for(var i=0;i<a.length;i++) r.push(a[i]); return r.join('/') })()`, "0/5/0/7"},
		{"A12 other kinds", `(function(){ var r=[]; var x=[new Int8Array([-1,127]), new Int16Array([-300,300]), new Uint16Array([65535]), new Float32Array([1.5,0.1])]; for (var t of x) for (var i=0;i<t.length;i++) r.push(t[i]); return r.join(',') })()`, "-1,127,-300,300,65535,1.5,0.10000000149011612"},
		{"A13 bigint kinds", `(function(){ var a=new BigInt64Array([1n,-2n]); var b=new BigUint64Array([3n]); return [a[0],a[1],b[0]].join(',') })()`, "1,-2,3"},
		{"A14 shared buffer", `(function(){ var sab=new SharedArrayBuffer(8); var a=new Int32Array(sab); a[0]=3; a[1]=4; var s=0; for(var i=0;i<2;i++) s+=a[i]; return s })()`, "7"},
		{"A15 polymorphic site", `(function(){ function g(x,i){ return x[i] } var s=0; var arrs=[[1,2],new Int32Array([3,4]),new Float64Array([5.5]),new Uint8Array([6])]; for(var k=0;k<50;k++) for(var t of arrs) for(var i=0;i<t.length;i++) s+=g(t,i); return s })()`, "1075"},
		{"A16 typed subclass", `(function(){ class T extends Int32Array {} var a=new T(2); a[0]=4; a[1]=5; return a[0]+a[1] })()`, "9"},
		{"A17 float64 NaN read into array", `(function(){ var a=new Float64Array(1); a[0]=NaN; var b=[a[0]]; return String(b[0])+typeof a[0] })()`, "NaNnumber"},
		{"A18 shrink below view in hot loop", `(function(){ var buf=new ArrayBuffer(16,{maxByteLength:32}); var a=new Int32Array(buf,0,4); a[0]=1; a[1]=2; function sum(){ var s=0; for(var i=0;i<2;i++){ var v=a[i]; s+= (v===undefined?100:v) } return s } var r=[]; for(var k=0;k<200;k++) r.push(sum()); buf.resize(8); for(var k=0;k<3;k++) r.push(sum()); return r.slice(-4).join('/') })()`, "3/200/200/200"},
	})
}

// `ta.length` in lowered code reads a fixed-length view's stored length behind the
// value.ObjTALengthShadowed protector. Each row changes what `length` means or returns, and must win,
// against node on every tier. L13 patches the instance after the fast path has run 100 times.
func TestTypedArrayLengthMatchesTheGetter(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"L1 sum loop", `(function(){ var a=new Int32Array(8); for(var j=0;j<8;j=j+1){ a[j]=j+1; } var s=0; for(var k=0;k<125;k=k+1){ for(var i=0;i<a.length;i=i+1){ s=s+a[i]; } } return s })()`, "4500"},
		{"L2 own length on instance", `(function(){ var a=new Int32Array(8); Object.defineProperty(a,'length',{value:2}); var n=0; for(var i=0;i<a.length;i++) n++; return n })()`, "2"},
		{"L3 getter on kind proto", `(function(){ var a=new Int32Array(8); Object.defineProperty(Int32Array.prototype,'length',{get(){ return 3 },configurable:true}); try { var n=0; for(var i=0;i<a.length;i++) n++; return n } finally { delete Int32Array.prototype.length } })()`, "3"},
		{"L4 getter on TA proto", `(function(){ var TAP=Object.getPrototypeOf(Int32Array.prototype); var d=Object.getOwnPropertyDescriptor(TAP,'length'); var a=new Int32Array(8); Object.defineProperty(TAP,'length',{get(){ return 4 },configurable:true}); try { var n=0; for(var i=0;i<a.length;i++) n++; return n } finally { Object.defineProperty(TAP,'length',d) } })()`, "4"},
		{"L5 delete TA proto length", `(function(){ var TAP=Object.getPrototypeOf(Int32Array.prototype); var d=Object.getOwnPropertyDescriptor(TAP,'length'); var a=new Int32Array(8); delete TAP.length; try { return String(a.length) } finally { Object.defineProperty(TAP,'length',d) } })()`, "undefined"},
		{"L6 reparent kind proto", `(function(){ var TAP=Object.getPrototypeOf(Int32Array.prototype); var a=new Int32Array(8); Object.setPrototypeOf(Int32Array.prototype,{length:7}); try { return a.length } finally { Object.setPrototypeOf(Int32Array.prototype,TAP) } })()`, "7"},
		{"L7 reparent instance", `(function(){ var a=new Int32Array(8); Object.setPrototypeOf(a,{length:3}); return a.length })()`, "3"},
		{"L8 subclass getter", `(function(){ class T extends Int32Array { get length(){ return 1 } } var a=new T(8); var n=0; for(var i=0;i<a.length;i++) n++; return n })()`, "1"},
		{"L9 detached", `(function(){ var a=new Int32Array(8); a.buffer.transfer(); return a.length })()`, "0"},
		{"L10 shrink below view", `(function(){ var buf=new ArrayBuffer(16,{maxByteLength:32}); var a=new Int32Array(buf,0,4); var r=[a.length]; buf.resize(8); r.push(a.length); return r.join('/') })()`, "4/0"},
		{"L11 length tracking", `(function(){ var buf=new ArrayBuffer(8,{maxByteLength:32}); var a=new Int32Array(buf); var r=[a.length]; buf.resize(16); r.push(a.length); return r.join('/') })()`, "2/4"},
		{"L12 null proto instance", `(function(){ var a=new Int32Array(8); Object.setPrototypeOf(a,null); return String(a.length) })()`, "undefined"},
		{"L13 patch mid loop", `(function(){ var a=new Int32Array(8); var tot=0; for(var k=0;k<200;k++){ if(k==100) Object.defineProperty(a,'length',{value:1}); for(var i=0;i<a.length;i++) tot++; } return tot })()`, "900"},
		{"L14 proto is TA proto", `(function(){ var a=new Int32Array(8); Object.setPrototypeOf(a,Object.getPrototypeOf(Int32Array.prototype)); return a.length })()`, "8"},
		{"L15 kinds", `(function(){ var r=[]; for (var t of [new Float64Array(3), new Uint8Array(5), new Int16Array(2), new BigInt64Array(4)]) r.push(t.length); return r.join(',') })()`, "3,5,2,4"},
		{"L16 subarray view", `(function(){ var a=new Int32Array(10); var b=a.subarray(2,7); var n=0; for(var i=0;i<b.length;i++) n++; return n })()`, "5"},
		{"L17 array still works", `(function(){ var a=[1,2,3]; var s=0; for(var i=0;i<a.length;i++) s+=a[i]; var t=new Int32Array(2); return s+t.length })()`, "8"},
		{"L18 length of typed array ctor fn", `(function(){ return Int32Array.length+','+(new Int32Array(3)).length })()`, "3,3"},
	})
}

// `ta[i] = v` in lowered code stores into the buffer (compile.emitTypedArrayWrite) when the element
// conversion is the identity. Rows cover values taking the inline store, values that must not, every
// refusal, stores past the end, and mixed array/typed-array sites -- node's value on every tier.
func TestTypedArrayIndexedWriteMatchesTheSpec(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"W1 float64 loop", `(function(){ var a=new Float64Array(8); for(var k=0;k<125;k=k+1){ for(var i=0;i<8;i=i+1){ a[i]=a[i]+0.5; } } var s=0; for(var j=0;j<8;j=j+1){ s=s+a[j]; } return s })()`, "500"},
		{"W2 int32 exact and not", `(function(){ var a=new Int32Array(6); var v=[5,-7,2147483647,2147483648,1.5,-0]; for(var i=0;i<6;i++) a[i]=v[i]; return Array.from(a).join(',')+':'+Object.is(a[5],-0) })()`, "5,-7,2147483647,-2147483648,1,0:false"},
		{"W3 uint8 range", `(function(){ var a=new Uint8Array(6); var v=[0,255,256,-1,3.7,NaN]; for(var i=0;i<6;i++) a[i]=v[i]; return Array.from(a).join(',') })()`, "0,255,0,255,3,0"},
		{"W4 clamped", `(function(){ var a=new Uint8ClampedArray(6); var v=[0,255,300,-5,2.5,3.5]; for(var i=0;i<6;i++) a[i]=v[i]; return Array.from(a).join(',') })()`, "0,255,255,0,2,4"},
		{"W5 uint32", `(function(){ var a=new Uint32Array(4); var v=[4294967295,4294967296,-1,7]; for(var i=0;i<4;i++) a[i]=v[i]; return Array.from(a).join(',') })()`, "4294967295,0,4294967295,7"},
		{"W6 float64 specials", `(function(){ var a=new Float64Array(4); var v=[NaN,-0,Infinity,1e-310]; for(var i=0;i<4;i++) a[i]=v[i]; return [String(a[0]),Object.is(a[1],-0),a[2],a[3]].join(',') })()`, "NaN,true,Infinity,1e-310"},
		{"W7 out of bounds no-op", `(function(){ var a=new Int32Array(2); for(var i=0;i<4;i++) a[i]=i+1; return Array.from(a).join(',')+':'+a[3] })()`, "1,2:undefined"},
		{"W8 non-number values", `(function(){ var a=new Int32Array(3); var v=['7',true,{valueOf(){return 9}}]; for(var i=0;i<3;i++) a[i]=v[i]; return Array.from(a).join(',') })()`, "7,1,9"},
		{"W9 other kinds", `(function(){ var a=new Int16Array(2), b=new Float32Array(2), c=new Int8Array(2); for(var i=0;i<2;i++){ a[i]=40000+i; b[i]=0.1+i; c[i]=200+i } return [Array.from(a),Array.from(b),Array.from(c)].join('|') })()`, "-25536,-25535|0.10000000149011612,1.100000023841858|-56,-55"},
		{"W10 detached write", `(function(){ var a=new Int32Array(3); a.buffer.transfer(); for(var i=0;i<3;i++) a[i]=5; return a.length+':'+String(a[0]) })()`, "0:undefined"},
		{"W11 shrink below view", `(function(){ var buf=new ArrayBuffer(16,{maxByteLength:32}); var a=new Int32Array(buf,0,4); buf.resize(8); for(var i=0;i<4;i++) a[i]=9; var w=new Int32Array(buf); return Array.from(w).join(',') })()`, "0,0"},
		{"W12 length tracking", `(function(){ var buf=new ArrayBuffer(8,{maxByteLength:32}); var a=new Int32Array(buf); buf.resize(16); for(var i=0;i<4;i++) a[i]=i*3; return Array.from(a).join(',') })()`, "0,3,6,9"},
		{"W13 shared", `(function(){ var a=new Int32Array(new SharedArrayBuffer(8)); for(var i=0;i<2;i++) a[i]=i+10; return a[0]+a[1] })()`, "21"},
		{"W14 byteOffset view", `(function(){ var buf=new ArrayBuffer(16); var v=new Int32Array(buf,4,2); for(var i=0;i<2;i++) v[i]=i+7; return Array.from(new Int32Array(buf)).join(',') })()`, "0,7,8,0"},
		{"W15 polymorphic store site", `(function(){ function put(x,i,v){ x[i]=v } var arrs=[[0,0],new Int32Array(2),new Float64Array(2),new Uint8Array(2)]; for(var k=0;k<50;k++) for(var t of arrs) for(var i=0;i<2;i++) put(t,i,k+i); return arrs.map(function(t){return Array.from(t).join('/')}).join('|') })()`, "49/50|49/50|49/50|49/50"},
	})
}

// The native legs above only count if the reading function really runs native: a backend refusal
// quietly runs it on bytecode, where every row passes.
func TestTypedArrayIndexedReadStaysNative(t *testing.T) {
	for _, src := range []string{
		`(function(){ var a=new Int32Array(8); var s=0; for(var i=0;i<8;i++) s+=a[i]; return s })()`,
		`(function(){ var a=new Float64Array(4); var s=0; for(var i=0;i<4;i++) s+=a[i]; return s })()`,
		`(function(){ var a=[1,2,3]; var s=0; for(var i=0;i<a.length;i++) s+=a[i]; return s })()`,
		`(function(){ var a=new Int32Array(8); var s=0; for(var i=0;i<a.length;i++) s+=a[i]; return s })()`,
		`(function(){ var a=new Float64Array(8); for(var i=0;i<8;i++) a[i]=a[i]+0.5; return a[0] })()`,
	} {
		p := compileProgram(t, src)
		v := New(mem.New(1<<24, 1<<18), WithNative())
		if err := v.LoadProgram(p); err != nil {
			t.Fatal(err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		runAllBaseline(t, v, p)
	}
}
