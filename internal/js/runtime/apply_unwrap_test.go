package runtime

import "testing"

// The native driver unwraps a call of the intrinsic Function.prototype.call / .apply on a native JS target into a
// flat call (vm.unwrapApplyCall). Rows cover this-binding, apply's list forms, extra arguments, a throwing target,
// and the cases that must keep the builtin (bound or host target, class constructor, patched apply).
func TestCallApplyUnwrapMatchesTheBuiltins(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"A1 breadth apply", `(function(){ function g(a,b){return a+b;} var ar=[1,2]; var s=0; for(var i=0;i<1000;i=i+1){ s=s+g.apply(null,ar)+i; } return s })()`, "502500"},
		{"A2 apply undefined list", `(function(){ function g(){ return arguments.length } return g.apply(null) + g.apply(null, undefined) + g.apply(null, null) })()`, "0"},
		{"A3 apply holey reads proto", `(function(){ function g(a,b,c){ return [a,b,c].join('/') } Array.prototype[1]='P'; try { return g.apply(null,[1,,3]) } finally { delete Array.prototype[1] } })()`, "1/P/3"},
		{"A4 apply array-like", `(function(){ function g(a,b){ return a+b } return g.apply(null,{length:2, 0:3, 1:4}) })()`, "7"},
		{"A5 call basic", `(function(){ function g(a,b){ return this.k+a+b } return g.call({k:1},2,3) })()`, "6"},
		{"A6 call primitive this sloppy", `(function(){ function g(){ return typeof this } return g.call(5) })()`, "object"},
		{"A7 call strict this", `(function(){ function g(){ 'use strict'; return typeof this } return g.call(5)+','+g.call() })()`, "number,undefined"},
		{"A8 apply bound", `(function(){ function g(a,b){ return this.v+a+b } var b=g.bind({v:1}); return b.apply(null,[2,3]) })()`, "6"},
		{"A9 apply builtin", `(function(){ return Math.max.apply(null,[3,9,2])+','+String.prototype.toUpperCase.call('ab') })()`, "9,AB"},
		{"A10 apply patched", `(function(){ var orig=Function.prototype.apply; Function.prototype.apply=function(){ return 'patched' }; try { function g(){ return 1 } return g.apply(null,[]) } finally { Function.prototype.apply=orig } })()`, "patched"},
		{"A11 call class ctor", `(function(){ class C {} try { C.call({}); return 'no' } catch(e) { return e.name } })()`, "TypeError"},
		{"A12 apply extra args", `(function(){ function g(a){ return a+':'+arguments.length } return g.apply(null,[1,2,3,4]) })()`, "1:4"},
		{"A13 apply arguments object", `(function(){ function g(a,b){ return a*b } function h(){ return g.apply(null, arguments) } return h(6,7) })()`, "42"},
		{"A14 call no args", `(function(){ function g(){ return arguments.length+':'+(this===undefined||this===globalThis) } return g.call() })()`, "0:true"},
		{"A15 apply throwing", `(function(){ function g(){ throw 'x' } try { g.apply(null,[1]) } catch(e) { return 'caught:'+e } })()`, "caught:x"},
		{"A16 apply non-object list", `(function(){ function g(){} try { g.apply(null, 5); return 'no' } catch(e) { return e.name } })()`, "TypeError"},
		{"A17 call in hot loop", `(function(){ var o={k:2}; function g(x){ return this.k*x } var s=0; for(var i=0;i<500;i++) s+=g.call(o,i); return s })()`, "249500"},
		{"A18 apply accessor element", `(function(){ function g(a,b){ return a+b } var arr=[1,2]; Object.defineProperty(arr,1,{get(){ return 40 }}); return g.apply(null,arr) })()`, "41"},
	})
}
