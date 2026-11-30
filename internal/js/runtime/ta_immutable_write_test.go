package runtime

import "testing"

// A view over an immutable ArrayBuffer (transferToImmutable) must never change its bytes. The value is
// still converted (a valueOf runs), then [[Set]] is false at a valid index: strict throws, sloppy no-ops,
// Reflect.set reports false. An invalid index is a silent success as for any view. No node oracle: node
// has no transferToImmutable.
func TestImmutableBufferViewIsNotWritable(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"sloppy store", `(function(){ var a=new Uint8Array(new ArrayBuffer(4).transferToImmutable()); a[0]=5; return String(a[0]) })()`, "0"},
		{"strict store throws", `(function(){ 'use strict'; var a=new Uint8Array(new ArrayBuffer(4).transferToImmutable()); try { a[0]=5; return 'no' } catch(e) { return e.name+':'+a[0] } })()`, "TypeError:0"},
		{"Reflect.set", `(function(){ var a=new Int32Array(new ArrayBuffer(8).transferToImmutable()); return Reflect.set(a,1,7)+':'+a[1]+':'+Reflect.set(a,9,1) })()`, "false:0:true"},
		{"valueOf still runs", `(function(){ var n=0; var a=new Uint8Array(new ArrayBuffer(4).transferToImmutable()); a[0]={valueOf(){ n++; return 3 }}; return n+':'+a[0] })()`, "1:0"},
		{"loop store", `(function(){ var a=new Float64Array(new ArrayBuffer(16).transferToImmutable()); for (var i=0;i<2;i++) a[i]=i+0.5; return a[0]+','+a[1] })()`, "0,0"},
		{"strict out of range", `(function(){ 'use strict'; var a=new Uint8Array(new ArrayBuffer(4).transferToImmutable()); a[9]=5; return 'ok' })()`, "ok"},
		{"mutable unaffected", `(function(){ 'use strict'; var a=new Uint8Array(4); a[0]=5; return String(a[0]) })()`, "5"},
	})
}
