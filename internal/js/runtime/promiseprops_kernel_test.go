package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// handPropSet writes and appends a promise's named properties as an ordinary object's (React tracks a
// thenable's status and value on the promise itself). Each row is node's value on both tiers.
func TestPromiseNamedPropertiesMatchTheSpec(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"R1 status and value", `(function(){ var ps=[]; for(var i=0;i<4;i++){ var p=Promise.resolve(i); p.status='pending'; p.value=undefined; p.status='fulfilled'; p.value=i; ps.push(p) } var p=ps[3]; return Object.keys(p).join()+':'+p.status+':'+p.value+':'+typeof p.then+':'+(p instanceof Promise) })()`, "status,value:fulfilled:3:function:true"},
		{"R2 own then shadows", `(function(){ var p=new Promise(function(){}); var r=[]; for(var k=0;k<3;k++){ p.then=k; r.push(typeof p.then) } delete p.then; r.push(typeof p.then); return r.join() })()`, "number,number,number,function"},
		{"R3 frozen and sealed", `(function(){ 'use strict'; var r=[]; var p=Object.freeze(Promise.resolve(1)); try { p.status='x'; r.push('no') } catch (e) { r.push(e instanceof TypeError) } var q=Object.seal(Promise.resolve(2)); try { q.status='y'; r.push('no') } catch (e) { r.push(e instanceof TypeError) } return r.join() })()`, "true,true"},
		{"R4 subclass and setter on the prototype", `(function(){ class P extends Promise {} var log=[]; Object.defineProperty(P.prototype,'status',{set(v){ log.push(v) },configurable:true}); var p=new P(function(){}); var q=Promise.resolve(0); for(var k=0;k<2;k++){ p.status='s'+k; q.status='q'+k } return log.join()+':'+Object.keys(p).length+':'+q.status })()`, "s0,s1:0:q1"},
		{"R5 many properties", `(function(){ var p=Promise.resolve(); var names=[]; for(var i=0;i<40;i++){ p['k'+i]=i; } var n=0; for(var i=0;i<40;i++) n+=p['k'+i]; return n+':'+Object.keys(p).length })()`, "780:40"},
	})
}

// The writes in machine code hand nothing to the bytecode tier.
func TestPromiseNamedPropertiesStayNative(t *testing.T) {
	src := `var out = ""; function f(p, i) { p.status = "pending"; p.value = i; p.status = "fulfilled"; return p.value; }
		for (let i = 0; i < 3; i++) { var n = 0; for (var k = 0; k < 30; k++) n += f(Promise.resolve(k), k); out = String(n); }`
	if got := runToOut(t, src, false); got != "435" {
		t.Fatalf("bytecode %q", got)
	}
	n := 0
	ZZBaselineStepHook = func(op bytecode.Op) {
		if op == bytecode.OpSetProp {
			n++
		}
	}
	got := runToOut(t, src, true)
	ZZBaselineStepHook = nil
	if got != "435" {
		t.Fatalf("native %q", got)
	}
	if n > 6 {
		t.Fatalf("%d property writes handed off", n)
	}
}
