package runtime

import "testing"

// SetMutableBinding (9.1.1.1.5 step 2) throws a ReferenceError when the binding is still in its dead
// zone, sloppy or strict, and before a const's own TypeError. Every ASSIGNMENT to a let/const/class
// binding owes that check, not only a read. Z11/Z14/Z15: an initialized binding and a plain var must still
// just write. Z12's `let` is inside the try block, out of the closure's reach, so its `tz` is the global
// and nothing throws. Every expected value is node's.
func TestAssignmentChecksTheDeadZone(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"Z1 plain assign", `(function(){ try{ tz = 1; let tz; return 'no' }catch(e){ return e.name } })()`, "ReferenceError"},
		{"Z2 array assign pattern", `(function(){ try{ [tz] = [1]; let tz; return 'no' }catch(e){ return e.name } })()`, "ReferenceError"},
		{"Z3 object assign pattern", `(function(){ try{ ({a: tz} = {a:1}); let tz; return 'no' }catch(e){ return e.name } })()`, "ReferenceError"},
		{"Z4 array pattern rest", `(function(){ try{ [...tz] = [1]; let tz; return 'no' }catch(e){ return e.name } })()`, "ReferenceError"},
		{"Z5 nested array", `(function(){ try{ [[tz]] = [[1]]; let tz; return 'no' }catch(e){ return e.name } })()`, "ReferenceError"},
		{"Z6 captured let", `(function(){ try{ [tz] = [1]; let tz; function g(){ return tz } return 'no' }catch(e){ return e.name } })()`, "ReferenceError"},
		{"Z7 compound", `(function(){ try{ tz += 1; let tz; return 'no' }catch(e){ return e.name } })()`, "ReferenceError"},
		{"Z8 for-of head assign", `(function(){ try{ for (tz of [1]) {} let tz; return 'no' }catch(e){ return e.name } })()`, "ReferenceError"},
		{"Z9 const in TDZ", `(function(){ try{ [tc] = [1]; const tc = 2; return 'no' }catch(e){ return e.name } })()`, "ReferenceError"},
		{"Z10 obj shorthand", `(function(){ try{ ({tz} = {tz:1}); let tz; return 'no' }catch(e){ return e.name } })()`, "ReferenceError"},
		{"Z11 write after init ok", `(function(){ let tz = 1; tz = 2; var f = function(){ tz = 3 }; f(); return tz })()`, "3"},
		{"Z12 closure write before init", `(function(){ var f = function(){ tz = 3 }; try{ f(); let tz; return 'no' }catch(e){ return e.name } })()`, "no"},
		{"Z13 switch skipped decl", `(function(v){ switch(v){ case 0: let sx = 1; case 1: try{ sx = 2; return 'no' }catch(e){ return e.name } } })(1)`, "ReferenceError"},
		{"Z14 sloppy var unaffected", `(function(){ vv = 1; var vv; return vv })()`, "1"},
		{"Z15 loop let write", `(function(){ var s=0; for(let i=0;i<5;i=i+1){ let t; t = i; s = s + t } return s })()`, "10"},
	})
}

// An array pattern whose PLAIN identifier leaf throws on store must still IteratorClose the open
// iterator (IteratorBindingInitialization's abrupt completion): a global setter, a strict-mode
// unresolvable name, a const or a dead-zone lexical (P1-P5). P7 is the control: a local var swap closes
// normally and gains no abrupt-close handler.
func TestArrayPatternClosesWhenAPlainLeafThrows(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"P1 global setter throws", `var log=[]; var it={i:0,next(){return {value:this.i++,done:false}},return(){log.push('C');return {}},[Symbol.iterator](){return this}}; Object.defineProperty(globalThis,'gp',{set(v){throw 'S'},configurable:true}); try{ [gp, gq] = it }catch(e){ log.push('caught:'+e) } delete globalThis.gp; log.join(';')`, "C;caught:S"},
		{"P2 strict undeclared", `var log=[]; var it={i:0,next(){return {value:this.i++,done:false}},return(){log.push('C');return {}},[Symbol.iterator](){return this}}; (function(){'use strict'; try{ [undeclaredZ] = it }catch(e){ log.push('caught:'+e.name) } })(); log.join(';')`, "C;caught:ReferenceError"},
		{"P3 TDZ let", `var log=[]; var it={i:0,next(){return {value:this.i++,done:false}},return(){log.push('C');return {}},[Symbol.iterator](){return this}}; (function(){ try{ [tz] = it; let tz; }catch(e){ log.push('caught:'+e.name) } })(); log.join(';')`, "C;caught:ReferenceError"},
		{"P4 const reassign", `var log=[]; var it={i:0,next(){return {value:this.i++,done:false}},return(){log.push('C');return {}},[Symbol.iterator](){return this}}; (function(){ const cc=1; try{ [cc] = it }catch(e){ log.push('caught:'+e.name) } })(); log.join(';')`, "C;caught:TypeError"},
		{"P5 with-free array src", `var log=[]; var AIP=Object.getPrototypeOf([][Symbol.iterator]()); AIP.return=function(){log.push('C');return {}}; (function(){'use strict'; try{ [undeclaredY] = [1,2] }catch(e){ log.push('caught:'+e.name) } })(); delete AIP.return; log.join(';')`, "C;caught:ReferenceError"},
		{"P7 local swap no close", `var log=[]; (function(){ var a=1,b=2; var it={i:0,next(){return {value:this.i++,done:false}},return(){log.push('C');return {}},[Symbol.iterator](){return this}}; [a,b] = it; log.push(a+','+b) })(); log.join(';')`, "C;0,1"},
		{"P8 for-of global head setter", `var log=[]; var it={i:0,next(){return {value:this.i++,done:false}},return(){log.push('C');return {}},[Symbol.iterator](){return this}}; Object.defineProperty(globalThis,'gh',{set(v){throw 'S'},configurable:true}); try{ for (gh of it) {} }catch(e){ log.push('caught:'+e) } delete globalThis.gh; log.join(';')`, "C;caught:S"},
	})
}

// A rest element's drain that throws leaves the iterator DONE ([[Done]] is set when IteratorStepValue
// throws), so the pattern's close handler must skip IteratorClose (test262
// array-rest-iter-thrw-close-skip). R3 drains after a step; R4's rest completes and the global store
// then throws, with the iterator already done. Every expected value is node's.
func TestArrayRestDrainThrowSkipsClose(t *testing.T) {
	const it = `var nc=0, rc=0, x; var it={next(){nc++; throw 7}, return(){rc++; return {}}, [Symbol.iterator](){return this}}; `
	runTierStringCases(t, []tierStringCase{
		{"R1 drain throws, IIFE", it + `try{ (function(){ 0, [...x] = it })() }catch(e){} nc+','+rc`, "1,0"},
		{"R2 drain throws, declared fn", it + `function f(){ 0, [...x] = it } try{ f() }catch(e){} nc+','+rc`, "1,0"},
		{"R3 drain throws after a step", `var nc=0, rc=0, x; var it={next(){nc++; if(nc===2) throw 7; return {done:nc>10}}, return(){rc++; return {}}, [Symbol.iterator](){return this}}; try{ (function(){ 0, [x, ...x] = it })() }catch(e){} nc+','+rc`, "2,0"},
		{"R4 rest store throws when done", `var rc=0; var it={i:0,next(){return {value:this.i++,done:this.i>3}}, return(){rc++; return {}}, [Symbol.iterator](){return this}}; Object.defineProperty(globalThis,'gr',{set(v){throw 'S'},configurable:true}); var r; try{ [...gr] = it }catch(e){ r = 'caught:'+e } delete globalThis.gr; r+','+rc`, "caught:S,0"},
	})
}

// A `return` from inside a try compiles to a static crossing (emitReturnCrossing): it pops the frame's
// handlers itself, runs a crossed for-of's close, and enters a crossed finally with the runtime's own
// return completion (kind 2). Every row is node's:
// the finally's override (T2) and throw (T3), nesting (T4, T8), a catch between (T5, T13), a for-of's
// close after the finally (T7) and its throwing return() (T14), a generator (T9), the value read before
// the finally writes it (T10), break and return crossing the same finally (T11), `this` (T15).
func TestReturnCrossesHandlersStatically(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"T1", `var log=[]; function f(){ try { return 1 } finally { log.push('F') } } f()+':'+log.join()`, "1:F"},
		{"T2", `function f(){ try { return 1 } finally { return 2 } } f()`, "2"},
		{"T3", `function f(){ try { return 1 } finally { throw 'x' } } var r; try { f() } catch (e) { r = 'caught:'+e } r`, "caught:x"},
		{"T4", `var log=[]; function f(){ try { try { return 1 } finally { log.push('a') } } finally { log.push('b') } } f()+':'+log.join()`, "1:a,b"},
		{"T5", `var log=[]; function f(){ try { throw 0 } catch (e) { return 5 } finally { log.push('f') } } f()+':'+log.join()`, "5:f"},
		{"T6", `function g(){ return 7 } function f(){ try { return g() } catch (e) { return -1 } } f()`, "7"},
		{"T7", `var log=[]; var it={i:0,next(){ return {value:this.i++, done:false} }, return(){ log.push('R'); return {} }, [Symbol.iterator](){ return this }}; function f(){ for (var x of it) { try { return x } finally { log.push('f') } } } f()+':'+log.join()`, "0:f,R"},
		{"T8", `var log=[]; function f(){ try { try { } finally { return 3 } } finally { log.push('o') } } f()+':'+log.join()`, "3:o"},
		{"T9", `var log=[]; function* g(){ try { yield 1; return 2 } finally { log.push('f') } } var it=g(); it.next(); var r=it.next(); r.value+','+r.done+':'+log.join()`, "2,true:f"},
		{"T10", `var x=1; function f(){ try { return x } finally { x = 2 } } f()+','+x`, "1,2"},
		{"T11", `var log=[]; function f(n){ for (var i=0;i<5;i++){ try { if (i===n) return i*10; if (i===1) break } finally { log.push(i) } } return -1 } f(0)+'|'+f(3)+'|'+log.join()`, "0|-1|0,0,1"},
		{"T12", `function f(){ try { return 1 } finally { } } var s=0; for (var i=0;i<1000;i++) s+=f(); s`, "1000"},
		{"T13", `var log=[]; function f(){ try { return (log.push('v'), 4) } catch (e) { log.push('c') } finally { log.push('f') } } f()+':'+log.join()`, "4:v,f"},
		{"T14", `var log=[]; var it={i:0,next(){ return {value:this.i++, done:false} }, return(){ throw 'RT' }, [Symbol.iterator](){ return this }}; function f(){ for (var x of it) { return x } } var r; try { r = f() } catch (e) { r = 'caught:'+e } r`, "caught:RT"},
		{"T15", `var o = { m(){ try { return this.v } finally { this.v = 9 } }, v: 3 }; o.m()+','+o.v`, "3,9"},
		{"T16", `async function f(){ try { return 1 } finally { } } typeof f()`, "object"},
	})
}
