//go:build amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// The for-of->indexed fast path ELIDES the array iterator and skips IteratorClose, because its entry
// guard proved no `return` is reachable from an Array iterator. The spec looks `return` up at CLOSE
// time, though, and the body can define one afterwards -- on %ArrayIteratorPrototype%,
// %IteratorPrototype% or Object.prototype. Before OpForOfFastClose a break, return or labeled jump out
// of the body then never called it, on bytecode, native and emulator alike -- so the conformance corpus,
// which compares tiers against each other, could not see it:
//
//	for (var x of [1,2,3]) { AIP.return = R; break }    // node calls R; warp did not
//
// Every expected value is node's. The "N" rows are the other side of the line and matter as much:
// normal exhaustion, a continue, a break that only leaves an inner switch, and a break taken BEFORE
// the definition must all leave return() uncalled. Row 1 pins the materialized iterator's index: a
// return() that calls this.next() must see the NEXT element.
//
// runTierStringCases builds a fresh VM per tier, which this needs: the latch is sticky, so every case
// after the first in one VM would take the slow path and pass vacuously.
//
// The T/J rows are the exit the compiler cannot see, a THROW out of the body, closed by the unwinder
// (closeFastForOfOnThrow). Natively a frame's counter is not canonical, so each in-region exit publishes
// {index, source} first; J7 pins that the published index is the live one. J20-J23 reach the `return`
// without defining it: through a getter, or by REPARENTING an intrinsic iterator prototype.
func TestForOfFastPathClosesElidedIterator(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"1 break, return sees next()", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ for(var x of [1,2,3]){ AIP.return=function(){log.push('C:'+this.next().value);return {}}; break } return 'end' }); })()`, "C:2;r:end"},
		{"2 return value", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ for(var x of [1,2,3]){ AIP.return=R('C'); return 7 } }); })()`, "C;r:7"},
		{"3 return evaluates first", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ for(var x of [1,2,3]){ AIP.return=R('C'); return (function(){log.push('rv');return 'v'})() } }); })()`, "rv;C;r:v"},
		{"4 return inside switch", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ for(var x of [1,2,3]){ AIP.return=R('C'); switch(x){case 1: return 'sw'} } }); })()`, "C;r:sw"},
		{"5 labeled break outer", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ outer: for(var y of [9]){ for(var x of [1,2,3]){ AIP.return=R('C'); break outer } } return 'end' }); })()`, "C;C;r:end"},
		{"6 labeled continue outer", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ outer: for(var y=0;y<2;y++){ for(var x of [1,2,3]){ if(y==0){ AIP.return=R('C'); continue outer } } } return 'end' }); })()`, "C;r:end"},
		{"7 break to labeled block", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ blk: { for(var x of [1,2,3]){ AIP.return=R('C'); break blk } } return 'end' }); })()`, "C;r:end"},
		{"8 defined on IteratorPrototype", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ for(var x of [1,2,3]){ IP.return=R('C'); break } return 'end' }); })()`, "C;r:end"},
		{"9 defined on Object.prototype", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ for(var x of [1,2,3]){ Object.prototype.return=R('C'); break } delete Object.prototype.return; return 'end' }); })()`, "C;r:end"},
		{"10 return() that throws", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ for(var x of [1,2,3]){ AIP.return=function(){ throw 'rt' }; break } return 'end' }); })()`, "caught:rt"},
		{"11 return() gives non-object", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ for(var x of [1,2,3]){ AIP.return=function(){ return 5 }; break } return 'end' }); })()`, "caught:TypeError"},
		{"N1 exhaustion does NOT close", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ for(var x of [1,2,3]){ AIP.return=R('C') } return 'end' }); })()`, "r:end"},
		{"N2 continue does NOT close", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ for(var x of [1,2,3]){ AIP.return=R('C'); continue } return 'end' }); })()`, "r:end"},
		{"N3 break of inner switch does NOT close", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ for(var x of [1,2,3]){ AIP.return=R('C'); switch(x){ case 1: break } } return 'end' }); })()`, "r:end"},
		{"N4 break BEFORE defining", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ for(var x of [1,2,3]){ break } AIP.return=R('C'); return 'end' }); })()`, "r:end"},
		{"T1 plain throw", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ for(var x of [1,2,3]){ AIP.return=R('C'); throw 't' } }); })()`, "C;caught:t"},
		{"T2 throw from callee", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ function g(){ throw 'g' } for(var x of [1,2,3]){ AIP.return=R('C'); g() } }); })()`, "C;caught:g"},
		{"T3 local catch outside loop", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ try{ for(var x of [1,2,3]){ AIP.return=R('C'); throw 'l' } }catch(e){ log.push('lc:'+e) } return 'end' }); })()`, "C;lc:l;r:end"},
		{"T4 catch INSIDE body (no close)", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ for(var x of [1,2,3]){ AIP.return=R('C'); try{ throw 'in' }catch(e){ log.push('ic') } } return 'end' }); })()`, "ic;ic;ic;r:end"},
		{"T5 nested loops", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ for(var y of [9]){ for(var x of [1,2,3]){ AIP.return=R('C'); throw 'n' } } }); })()`, "C;C;caught:n"},
		{"T6 throw before define (no close)", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ try{ for(var x of [1,2,3]){ throw 'b' } }catch(e){} AIP.return=R('C'); return 'end' }); })()`, "r:end"},
		{"T7 TypeError from body", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ for(var x of [1,2,3]){ AIP.return=R('C'); null.f } }); })()`, "C;caught:TypeError"},
		{"T8 return() throws, original wins", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ for(var x of [1,2,3]){ AIP.return=function(){ throw 'rt' }; throw 'orig' } }); })()`, "caught:orig"},
		{"T9 finally inside body", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ for(var x of [1,2,3]){ AIP.return=R('C'); try{ throw 'f' }finally{ log.push('fin') } } }); })()`, "fin;C;caught:f"},
		{"T10 throw in deeper callee frames", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ function h(){ throw 'h' } function g(){ h() } for(var x of [1,2,3]){ AIP.return=R('C'); g() } }); })()`, "C;caught:h"},
		{"J7 index seen by return()", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ function f(){return 'v'} for(var x of [1,2,3]){ AIP.return=function(){log.push('C:'+this.next().value);return {}}; if(x===2) throw f() } }); })()`, "C:3;caught:v"},
		{"J8 valueOf throws", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ var o={valueOf(){ AIP.return=R('C'); throw 'v' }}, s=0; for(var x of [1,2,3]){ s+=o } }); })()`, "C;caught:v"},
		{"J9 binding setter throws", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ var o={set p(v){ AIP.return=R('C'); throw 'h' }}; for(o.p of [1,2]){} }); })()`, "C;caught:h"},
		{"J10 two frames up", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ function inner(){ for(var x of [1,2,3]){ AIP.return=R('C'); throw 'u' } } function mid(){ inner() } mid() }); })()`, "C;caught:u"},
		{"J11 forEach callback", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ [0].forEach(function(){ for(var x of [1,2,3]){ AIP.return=R('C'); throw 't' } }) }); })()`, "C;caught:t"},
		{"J19 return() throws on throw", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ for(var x of [1,2,3]){ AIP.return=function(){log.push('C'); throw 9}; throw 't' } }); })()`, "C;caught:t"},
		{"J25 outer user iterator", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ var it={i:0,next(){return {value:this.i++,done:this.i>2}},return(){log.push('Couter');return {}},[Symbol.iterator](){return this}}; for(var y of it){ for(var x of [1,2,3]){ AIP.return=R('Cinner'); throw 't' } } }); })()`, "Cinner;Couter;caught:t"},
		{"J28 no double close", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ var it={i:0,next(){return {value:this.i++,done:this.i>2}},return(){log.push('Couter'); throw 'co'},[Symbol.iterator](){return this}}; outer: for(var k=0;k<1;k++){ for(var y of it){ for(var x of [1,2,3]){ AIP.return=R('Cinner'); continue outer } } } return 'end' }); })()`, "Cinner;Couter;caught:co"},
		{"J35 element getter throws (no close)", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ var a=[1,,3]; Object.defineProperty(Array.prototype,1,{get(){ AIP.return=R('C'); throw 'g' },configurable:true}); try{ for(var x of a){} } finally { delete Array.prototype[1] } }); })()`, "caught:g"},
		{"J37 throw after loop (no close)", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ for(var x of [1,2]){ AIP.return=R('C') } throw 'after' }); })()`, "caught:after"},
		{"J-nest3 hot loop then throw", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ var s=0; for(var k=0;k<2000;k++){ for(var x of [1,2,3]){ s+=x } } for(var x of [1,2,3]){ AIP.return=R('C'+s); throw 'z' } }); })()`, "C12000;caught:z"},
		{"J22 reparent AIP mid-body", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ for(var x of [1,2,3]){ Object.setPrototypeOf(AIP,{return:R('C'),__proto__:IP}); break } return 'end' }); })()`, "C;r:end"},
		{"J23 reparent IP mid-body", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ for(var x of [1,2,3]){ Object.setPrototypeOf(IP,{return:R('C')}); break } return 'end' }); })()`, "C;r:end"},
		{"J23t reparent then throw", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ for(var x of [1,2,3]){ Object.setPrototypeOf(IP,{return:R('C')}); throw 'x' } }); })()`, "C;caught:x"},
		{"J20 getter return", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ for(var x of [1,2,3]){ Object.defineProperty(AIP,'return',{get(){log.push('G'); return R('C')},configurable:true}); break } return 'end' }); })()`, "G;C;r:end"},
		{"J22p __proto__ setter", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ for(var x of [1,2,3]){ AIP.__proto__={return:R('C'),__proto__:IP}; break } return 'end' }); })()`, "C;r:end"},
		{"J22r Reflect.setPrototypeOf", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ for(var x of [1,2,3]){ Reflect.setPrototypeOf(IP,{return:R('C')}); break } return 'end' }); })()`, "C;r:end"},
		{"J22l literal __proto__ unaffected", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ for(var x of [1,2,3]){ var o={__proto__:IP}; break } return 'end' }); })()`, "r:end"},
	})
}

// The native legs above are only worth something if the function holding the fast for-of really runs
// native: a function that fails to lower silently runs bytecode under WithNative and passes anyway.
// OpForOfFastClose is new and sits on these exit edges, so an unlowerable close would do exactly that.
func TestForOfFastCloseStaysNative(t *testing.T) {
	for _, src := range []string{
		`(function(){ var s=0; for (var x of [1,2,3]) { if (x==2) break; s+=x; } return s; })()`,
		`(function(){ function f(){ for (var x of [1,2,3]) { if (x==2) return x; } return 0; } return f(); })()`,
		`(function(){ outer: for (var y of [9]) { for (var x of [1,2,3]) { break outer; } } return 1; })()`,
		`(function(){ try { for (var x of [1,2,3]) { if (x==2) throw x; } } catch (e) { return e; } return 0; })()`,
		`(function(){ function g(){ throw 1 } try { for (var x of [1,2,3]) { g(); } } catch (e) { return e; } return 0; })()`,
		`(function(){ var o={valueOf(){ throw 2 }}, s=0; try { for (var x of [1,2,3]) { s+=o; } } catch (e) { return e; } return 0; })()`,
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

// A throw out of the body while the callee it came from collected. Nothing after `throw f()` reads the
// source array, so liveness can call it dead at f's exit, and only the exit map's entry for the published
// slot (compile/exitmaps.go, site.pub) then keeps it alive for the close that reads it.
//
// A SMOKE TEST, NOT A PROOF: deleting that exit-map entry did not make this fail (nor a variant with the
// catch in a caller and 40k allocations in f), so something else keeps the array alive here. It still
// runs the close across a collection on both tiers, which is worth keeping.
func TestForOfFastCloseOnThrowSurvivesGC(t *testing.T) {
	const src = `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), log=[];
		function f(){ var g=[]; for (var i=0;i<2000;i++) g.push({i:i}); return 'v' }
		try { for (var x of [10,20,30]) { AIP.return=function(){ log.push('C:'+this.next().value); return {} }; if (x===20) throw f() } }
		catch (e) { log.push('caught:'+e) }
		return log.join(';') })()`
	p := compileProgram(t, src)
	for _, opts := range [][]Option{nil, {WithNative()}} {
		m := mem.New(1<<24, 1<<18)
		m.SetGCStress(true)
		v := New(m, opts...)
		if err := v.LoadProgram(p); err != nil {
			t.Fatal(err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		got, err := v.Run()
		if err != nil {
			t.Fatal(err)
		}
		if s := v.ToString(got); s != "C:30;caught:v" {
			t.Fatalf("native=%v: got %q, want %q", len(opts) > 0, s, "C:30;caught:v")
		}
	}
}
