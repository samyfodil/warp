package runtime

import "testing"

// A spread call to a native JS callee is dispatched in the native driver's own loop, with the compiler's
// argument array unpacked like an ordinary call, not through PerformCallSpread's Go re-entry. These pin that
// the arguments it binds are exactly the spread's, against node on every tier: arity over and under, holes,
// strings and generators as sources, `this`, a throwing callee, the non-native callees that keep the old
// path (a builtin, a bound function), rest and default parameters, and recursion through spread calls.
func TestSpreadCallBindsTheSpreadArguments(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"C1 basic", `(function(){ function f(a,b,c){ return a+b+c } var g=[1,2,3]; return f(...g) })()`, "6"},
		{"C2 mixed", `(function(){ function g(a,b,c){ return [a,b,c].join('/') } var ar=[1,2]; return g(0,...ar) })()`, "0/1/2"},
		{"C3 fewer args", `(function(){ function f(a,b,c){ return [a,b,c].join('/') } return f(...[1]) })()`, "1//"},
		{"C4 more args + arguments", `(function(){ function f(a){ return arguments.length+':'+a } return f(...[1,2,3]) })()`, "3:1"},
		{"C5 holes", `(function(){ function f(a,b,c){ return [a,b,c].join('/') } return f(...[1,,3]) })()`, "1//3"},
		{"C6 string spread", `(function(){ function f(a,b){ return a+b } return f(...'xy') })()`, "xy"},
		{"C7 generator spread", `(function(){ function* gen(){ yield 4; yield 5 } function f(a,b){ return a*b } return f(...gen()) })()`, "20"},
		{"C8 this binding", `(function(){ var o={k:3, m(a,b){ return this.k+a+b }}; return o.m(...[1,2]) })()`, "6"},
		{"C9 callee throws", `(function(){ function f(){ throw 'x' } try { f(...[1]) } catch(e) { return 'caught:'+e } })()`, "caught:x"},
		{"C10 native builtin", `(function(){ return Math.max(...[3,9,2]) })()`, "9"},
		{"C11 bound fn", `(function(){ function f(a,b){ return this.v+a+b } var b=f.bind({v:1}, 10); return b(...[100]) })()`, "111"},
		{"C12 rest param", `(function(){ function f(...r){ return r.length } return f(...[1,2,3,4]) })()`, "4"},
		{"C13 loop", `(function(){ function f(a,b,c){ return a+b+c } var g=[0,2,3]; var s=0; for(var i=0;i<500;i=i+1){ g[0]=i&7; s=s+f(...g); } return s })()`, "4242"},
		{"C14 recursion", `(function(){ function f(n,...r){ return n ? f(n-1, ...r, n) : r.length } return f(...[20]) })()`, "20"},
		{"C15 spread in native callee", `(function(){ function h(a,b){ return a-b } function f(x){ return h(...x) } var s=0; for (var i=0;i<100;i++) s+=f([i,1]); return s })()`, "4850"},
		{"C16 default params", `(function(){ function f(a,b=5){ return a+b } return f(...[1]) })()`, "6"},
		{"C17 arrow lexical this", `(function(){ var o={v:7, m(){ var ar=(x)=>this.v+x; return ar(...[1]) }}; return o.m() })()`, "8"},
	})
}

// A lone `f(...g)` over a genuine Array with a pristine iteration protocol passes g itself as the call's
// argument array (no fresh array, no OpAppendSpread), and every call-spread consumer unpacks it with the
// iterator's own per-step semantics (vm.spreadArgs): length re-read each step, each index through a full
// [[Get]]. These pin that against node on every tier (holes reading the prototype, a getter growing the
// array mid-spread, accessor elements, a sparse array, a throwing getter) and that every guard failure (own
// or patched @@iterator, a string, `arguments`, a subclass) still spreads the slow way.
func TestLoneSpreadPassesTheArrayThrough(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"P1 basic", `(function(){ function f(a,b,c){ return a+b+c } var g=[1,2,3]; var s=0; for(var i=0;i<100;i++){ g[0]=i; s+=f(...g) } return s })()`, "5450"},
		{"P2 holes read proto", `(function(){ function f(a,b,c){ return [a,b,c].join('/') } Array.prototype[1]='P'; try { return f(...[1,,3]) } finally { delete Array.prototype[1] } })()`, "1/P/3"},
		{"P3 getter grows", `(function(){ function f(){ return Array.prototype.join.call(arguments,'/') } var g=[1,,3]; Object.defineProperty(Array.prototype,1,{get(){ g.push(4); return 2 },configurable:true}); try { return f(...g) } finally { delete Array.prototype[1] } })()`, "1/2/3/4"},
		{"P4 own iterator", `(function(){ function f(a,b){ return a+','+b } var g=[1,2]; g[Symbol.iterator]=function*(){ yield 8; yield 9 }; return f(...g) })()`, "8,9"},
		{"P5 patched proto iterator", `(function(){ function f(a,b){ return a+','+b } var s=Array.prototype[Symbol.iterator]; Array.prototype[Symbol.iterator]=function*(){ yield 5 }; try { return f(...[1,2]) } finally { Array.prototype[Symbol.iterator]=s } })()`, "5,undefined"},
		{"P6 string source", `(function(){ function f(a,b){ return a+b } return f(...'xy') })()`, "xy"},
		{"P7 accessor element", `(function(){ function f(a,b){ return a+','+b } var g=[1,2]; Object.defineProperty(g,1,{get(){ return 9 }}); return f(...g) })()`, "1,9"},
		{"P8 sparse array", `(function(){ function f(){ return arguments.length } var g=[]; g[100]=1; return f(...g) })()`, "101"},
		{"P9 arguments source", `(function(){ function f(a,b){ return a+b } function h(){ return f(...arguments) } return h(3,4) })()`, "7"},
		{"P10 method receiver", `(function(){ var o={k:1, m(a,b){ return this.k+a+b }}; var g=[2,3]; return o.m(...g) })()`, "6"},
		{"P11 optional call", `(function(){ var f; var g=[1]; var r=[String(f?.(...g))]; f=function(a){ return a*2 }; r.push(f?.(...g)); return r.join(',') })()`, "undefined,2"},
		{"P12 empty", `(function(){ function f(){ return arguments.length } return f(...[]) })()`, "0"},
		{"P13 builtin", `(function(){ return Math.max(...[3,9,2]) })()`, "9"},
		{"P14 subclass", `(function(){ class A extends Array {} var g=new A(); g.push(1,2); function f(a,b){ return a+b } return f(...g) })()`, "3"},
		{"P15 getter throws", `(function(){ function f(){ return 'called' } var g=[1,,3]; Object.defineProperty(Array.prototype,1,{get(){ throw 'g' },configurable:true}); try { return f(...g) } catch(e) { return 'caught:'+e } finally { delete Array.prototype[1] } })()`, "caught:g"},
		{"P16 callee mutates source", `(function(){ var g=[1,2,3]; function f(a,b,c){ g[1]=99; return a+b+c } return f(...g)+':'+g[1] })()`, "6:99"},
		{"P17 no args call still fine", `(function(){ function f(){ return arguments.length } return f() })()`, "0"},
		{"P18 nested spread in native loop", `(function(){ function f(a,b){ return a-b } var s=0; for(var i=0;i<200;i++) s+=f(...[i,1]); return s })()`, "19700"},
	})
}
