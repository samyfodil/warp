package runtime

import "testing"

// handPropSet reads a receiver's object flags only once it knows the receiver is an object or a
// function: a Number's payload is its f64 bits, and one with low bits set (a time in seconds, as
// Google's search page writes a symbol onto) once read flags far out of the arena. A write to a
// primitive is ignored, or throws in strict code. Each row is node's value on both tiers.
func TestPrimitiveReceiverPropertyWrites(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"P1 symbol key on a number", `(function(){ var s=Symbol('s'); var r=0; for(var i=0;i<40;i++){ var n=1860000000.123+i; n[s]=i; r+=(n[s]===undefined) } return String(r) })()`, "40"},
		{"P2 name on a number", `(function(){ var r=0; for(var i=0;i<40;i++){ var n=1860000000.123+i; n.x=i; r+=(n.x===undefined) } return String(r) })()`, "40"},
		{"P3 computed name on a number", `(function(){ var k='x'; var r=0; for(var i=0;i<40;i++){ var n=0.1+i; n[k]=i; r+=(n[k]===undefined) } return String(r) })()`, "40"},
		{"P4 other primitives", `(function(){ var s=Symbol(); var vs=['str',true,10n,Symbol('v'),-0.3]; var r=0; for(var i=0;i<40;i++){ var v=vs[i%5]; v.x=i; v[s]=i; v['y']=i; r+=(v.x===undefined&&v[s]===undefined) } return String(r) })()`, "40"},
		{"P5 strict throws", `(function(){ 'use strict'; var s=Symbol(); var r=0; for(var i=0;i<40;i++){ var n=1860000000.123+i; try { n[s]=i } catch (e) { r+=(e instanceof TypeError) } try { n.x=i } catch (e) { r+=(e instanceof TypeError) } } return String(r) })()`, "80"},
	})
}
