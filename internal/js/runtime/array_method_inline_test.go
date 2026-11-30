package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// recv.forEach(cb[, t]) and recv.reduce(cb[, init]) compile to an indexed loop behind OpArrayMethodGuard
// (compiler/arraymethod.go), and to the ordinary call when the guard fails. The loop must be the spec algorithm:
// HasProperty checks for holes, length read once, deleted elements skipped, the method chosen before the callback
// reassigns it, thisArg and argument counts, strict/sloppy this, TypeErrors. Anything but a pristine genuine Array
// takes the ordinary call. The lowered guard reads the prototype's entry inline: an accessor conversion, a moving
// delete, an own property and a patch between laps of a warm site must all miss it. Each row is in a fresh realm.
func TestArrayMethodInline(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"F1", `var s=0; [1,2,3].forEach(function(x){ s+=x }); s`, "6"},
		{"F2", `var r=[]; [1,,3].forEach(function(x,i){ r.push(i+':'+x) }); r.join()`, "0:1,2:3"},
		{"F3", `var o={m:10}; var s=0; [1,2].forEach(function(x){ s+=x*this.m }, o); s`, "30"},
		{"F4", `var n=[]; [1,2,3].forEach(function(){ n.push(arguments.length) }); n.join()`, "3,3,3"},
		{"F5", `var a=[1,2,3]; var r=[]; a.forEach(function(x){ r.push(x); if (x===1) a.push(9) }); r.join()+'|'+a.length`, "1,2,3|4"},
		{"F6", `var a=[1,2,3,4]; var r=[]; a.forEach(function(x){ r.push(x); if (x===1) a.pop() }); r.join()`, "1,2,3"},
		{"F7", `var a=[1,2,3]; var r=[]; a.forEach(function(x){ r.push(x); delete a[1] }); r.join()`, "1,3"},
		{"F8", `var a=[1,2,3,4]; var r=[]; a.forEach(function(x){ r.push(x); a.length=2 }); r.join()`, "1,2"},
		{"F9", `try { [1].forEach(5) } catch(e) { e.constructor.name }`, "TypeError"},
		{"F10", `var saved=Array.prototype.forEach; Array.prototype.forEach=function(){ return 'patched' }; var r=[1].forEach(function(){}); Array.prototype.forEach=saved; r`, "patched"},
		{"F11", `var a=[1,2]; a.forEach=function(){ return 'own' }; a.forEach(function(){})`, "own"},
		{"F12", `class A extends Array { forEach(){ return 'sub' } } new A(1,2).forEach(function(){})`, "sub"},
		{"F13", `var o={0:'a',1:'b',length:2,forEach:function(f){ return 'arraylike' }}; o.forEach(function(){})`, "arraylike"},
		{"F14", `var r=[]; Array.prototype.forEach.call({0:'x',length:1}, function(v){ r.push(v) }); r.join()`, "x"},
		{"F15", `try { 'abc'.forEach(function(){}) } catch(e) { e.constructor.name }`, "TypeError"},
		{"F16", `var o=null; o?.a.forEach(function(){}) === undefined`, "true"},
		{"F17", `var r='none'; try { [1,2,3].forEach(function(x){ if (x===2) throw 'T' }) } catch(e) { r=e } r`, "T"},
		{"F18", `var t=[]; [1].forEach(function(){ t.push(typeof this) }); t.join()`, "object"},
		{"F19", `var r=[1].forEach(function(){ return 5 }); r`, "undefined"},
		{"F20", `var a=[1,2,3]; var r=[]; a.forEach(function(x){ r.push(x); Array.prototype.forEach = function(){} }); r.join()`, "1,2,3"},
		{"F22", `Object.defineProperty(Array.prototype,"forEach",{get(){ return function(){ return "acc" } }, configurable:true}); [1].forEach(function(){})`, "acc"},
		{"F23", `var f=Array.prototype.forEach; delete Array.prototype.forEach; Array.prototype.forEach=f; var s=0; [1,2].forEach(function(x){ s+=x }); s`, "3"},
		{"F24", `var a=[1,2]; a.extra=1; var s=0; a.forEach(function(x){ s+=x }); s`, "3"},
		{"F25", `var r=[]; for (var i=0;i<3;i++){ if(i===2) Array.prototype.forEach=function(){ r.push("P") }; [1].forEach(function(){ r.push(i) }) } r.join()`, "0,1,P"},
		{"F21", `Array.prototype[1]='P'; var r=[]; [0,,2].forEach(function(x){ r.push(x) }); delete Array.prototype[1]; r.join()`, "0,P,2"},
		{"R1", `[1,2,3,4].reduce(function(a,b){ return a+b }, 0)`, "10"},
		{"R2", `[1,2,3,4].reduce(function(a,b){ return a+b })`, "10"},
		{"R3", `try { [].reduce(function(a,b){ return a+b }) } catch(e) { e.constructor.name }`, "TypeError"},
		{"R4", `[5].reduce(function(a,b){ return 'x' })`, "5"},
		{"R5", `[,,3,,5].reduce(function(a,b){ return a*10+b })`, "35"},
		{"R6", `var r=[]; [1,2,3].reduce(function(a,b,i,arr){ r.push(i+'/'+arr.length); return a+b }, 0); r.join()`, "0/3,1/3,2/3"},
		{"R7", `try { [,,].reduce(function(a,b){ return a }) } catch(e) { e.constructor.name }`, "TypeError"},
		{"R8", `var t=[]; [1,2].reduce(function(){ 'use strict'; t.push(typeof this) }, 0); t.join()`, "undefined,undefined"},
		{"R9", `try { [1].reduce('x', 0) } catch(e) { e.constructor.name }`, "TypeError"},
		{"R10", `function add(a,b){ return a+b } var s=0; for (var k=0;k<125;k++) s+=[1,2,3,4,5,6,7,8].reduce(add,0); s`, "4500"},
		{"R11", `var a=[1,2,3]; a.reduce(function(acc,x){ if (x===1) a.push(100); return acc+x }, 0)`, "6"}})
}

// TestArrayMethodGuardFires pins the guard itself: the correctness rows pass whether or not the inline path runs, so
// this checks the predicate says yes on a pristine Array and no after each thing that must revoke it.
func TestArrayMethodGuardFires(t *testing.T) {
	for _, tc := range []struct {
		name, src string
		want      bool
	}{
		{"pristine", `[1, 2, 3]`, true},
		{"patched proto", `Array.prototype.forEach = function(){}; [1]`, false},
		{"own method", `var a = [1]; a.forEach = function(){}; a`, false},
		{"subclass", `class A extends Array {} new A(1)`, false},
		{"array-like", `({0: 1, length: 1})`, false},
		{"accessor proto", `Object.defineProperty(Array.prototype, "forEach", {get(){ return function(){} }}); [1]`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			v := New(mem.New(1<<24, 1<<18))
			if err := v.LoadProgram(p); err != nil {
				t.Fatal(err)
			}
			if err := v.InstallBuiltins(); err != nil {
				t.Fatal(err)
			}
			recv, err := v.Run()
			if err != nil {
				t.Fatal(err)
			}
			if got := v.arrayMethodPristine(recv, bytecode.ArrayMethodForEach); got != tc.want {
				t.Fatalf("arrayMethodPristine = %v, want %v", got, tc.want)
			}
		})
	}
}

// A function or arrow literal callback the splice pass admits is spliced into the loop body instead of called
// (compiler/arraymethod.go emitLoopSplice): parameters take element, index, array (undefined past those, a rest
// parameter the lot), `return` ends that element, the element is still read when no parameter takes it, a nested IIFE
// splices with it, and a callback capturing its parameter or using `this` is called rather than spliced. A
// `var g = function(){...}` prologue splices with the body (S19, S20).
func TestArrayMethodSplicedCallback(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"S1", `var s=0; [1,2,3].forEach(x => { s += x }); s`, "6"},
		{"S2", `var r=[]; [5,6].forEach((x, i, arr) => { r.push(x+':'+i+':'+arr.length) }); r.join()`, "5:0:2,6:1:2"},
		{"S3", `var r=[]; [5,6].forEach((a, b, c, d) => { r.push(typeof d) }); r.join()`, "undefined,undefined"},
		{"S4", `var r=[]; [5,6].forEach((...xs) => { r.push(xs.length+'/'+xs[0]) }); r.join()`, "3/5,3/6"},
		{"S5", `var r=[]; [1,2,3,4].forEach(function(x){ var t = x*2; if (x===2) return; r.push(t) }); r.join()`, "2,6,8"},
		{"S6", `var n=0; var a=[1,2]; Object.defineProperty(a, 0, {get(){ n++; return 7 }}); a.forEach(function(){ }); n`, "1"},
		{"S7", `var s=0; [1,2,3].forEach(function(x){ s += (function(y){ return y*10 })(x) }); s`, "60"},
		{"S8", `var fns=[]; [1,2,3].forEach(function(x){ fns.push(function(){ return x }) }); fns.map(function(f){ return f() }).join()`, "1,2,3"},
		{"S9", `var o={v:4}; var r=[]; [1].forEach(function(x){ r.push(this.v) }, o); r.join()`, "4"},
		{"S10", `[1,2,3,4].reduce((a, b) => a + b, 10)`, "20"},
		{"S11", `[1,2,3].reduce((a, b, i) => a + b * i)`, "9"},
		{"S12", `[1,2,3].reduce(function(a, b){ if (b===2) return a; return a + b }, 0)`, "4"},
		{"S13", `var a=[1,2,3]; var r=[]; a.forEach(x => { r.push(x); if (x===1) { a.length = 1 } }); r.join()`, "1"},
		{"S14", `var r='none'; try { [1,2].forEach(x => { if (x===2) throw 'E'+x }) } catch(e) { r=e } r`, "E2"},
		{"S15", `var t=0; for (var k=0;k<50;k++) { [1,2,3,4,5,6,7,8].forEach(function(x){ t = t + x }) } t`, "1800"},
		{"S16", `var r=[]; [[1,2],[3]].forEach(function(p){ p.forEach(function(q){ r.push(q) }) }); r.join()`, "1,2,3"},
		{"S17", `var s=0; var a=[1,2,3]; a.forEach(function(x){ var y = x; for (var j=0;j<y;j++) s++ }); s`, "6"},
		{"S18", `[1,2,3].reduce(function(acc, x){ var t = acc; t = t * 2; return t + x }, 0)`, "11"},
		{"S19", `(function(){ var s=0; [1,2].forEach(function(x){ var g = function(){ return x*3 }; s+=g() }); return s })()`, "9"},
		{"S20", `(function(){ return [1,2].reduce(function(a,x){ var g = function(){ return a+x }; return g() }, 10) })()`, "13"},
	})
}

// TestArrayMethodSpliceFires pins that the splice happens: <main>'s only OpCall is the ordinary call on the guard-failed
// path; a callback that cannot be spliced keeps the loop's per-element call.
func TestArrayMethodSpliceFires(t *testing.T) {
	calls := func(src string) int {
		p := compileProgram(t, src)
		main := p.Funcs[0]
		n := 0
		for off := int(main.Entry); off < int(main.Entry)+int(main.Length); off += bytecode.InstrSize {
			if op, _, _, _ := bytecode.DecodeAt(p.Code, off); op == bytecode.OpCall {
				n++
			}
		}
		return n
	}
	if got := calls(`var s = 0; [1, 2].forEach(function(x){ s += x })`); got != 1 {
		t.Fatalf("spliceable callback: %d OpCall in <main>, want 1 (the guard-failed call only)", got)
	}
	if got := calls(`var f = []; [1, 2].forEach(function(x){ f.push(function(){ return x }) })`); got < 2 {
		t.Fatalf("non-spliceable callback: %d OpCall in <main>, want the loop's call and the ordinary one", got)
	}
}

// TestArrayMethodTableMatchesOps: the for-of table's value.ArrayMethodTableCount blocks must match the bytecode ops' methods.
func TestArrayMethodTableMatchesOps(t *testing.T) {
	if value.ArrayMethodTableCount != int(bytecode.NumArrayMethods) {
		t.Fatalf("value.ArrayMethodTableCount = %d, bytecode.NumArrayMethods = %d", value.ArrayMethodTableCount, bytecode.NumArrayMethods)
	}
}

// TestArrayMethodGuardMissesNatively repeats the guard-miss rows inside a function, which the native tier compiles: each
// must miss the lowered guard and reach the method the receiver really has.
func TestArrayMethodGuardMissesNatively(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"patched", `(function(){ var saved=Array.prototype.forEach; Array.prototype.forEach=function(){ return 'patched' }; var r=[1].forEach(function(){}); Array.prototype.forEach=saved; return r })()`, "patched"},
		{"own", `(function(){ var a=[1,2]; a.forEach=function(){ return 'own' }; return a.forEach(function(){}) })()`, "own"},
		{"subclass", `(function(){ class A extends Array { forEach(){ return 'sub' } } return new A(1,2).forEach(function(){}) })()`, "sub"},
		{"accessor", `(function(){ Object.defineProperty(Array.prototype,"forEach",{get(){ return function(){ return "acc" } }, configurable:true}); return [1].forEach(function(){}) })()`, "acc"},
		{"moved", `(function(){ var f=Array.prototype.forEach; delete Array.prototype.forEach; Array.prototype.forEach=f; var s=0; [1,2].forEach(function(x){ s+=x }); return s })()`, "3"},
		{"own prop", `(function(){ var a=[1,2]; a.extra=1; var s=0; a.forEach(function(x){ s+=x }); return s })()`, "3"},
		{"warm patch", `(function(){ var r=[]; for (var i=0;i<3;i++){ if(i===2) Array.prototype.forEach=function(){ r.push("P") }; [1].forEach(function(){ r.push(i) }) } return r.join() })()`, "0,1,P"},
		{"reduce patched", `(function(){ Array.prototype.reduce=function(){ return 'R' }; return [1,2].reduce(function(a,b){ return a+b }, 0) })()`, "R"},
	})
}

// TestArrayHasPastCapacity: a holey array's capacity can be below its length, and the slots past capacity are not in the
// cell. The inline presence check must bound the index by capacity too, or it reads garbage and reports a hole present
// (test262 Array/prototype/forEach 15.4.4.18-7-b-1 and reduce 15.4.4.21-9-c-1 on arm64).
func TestArrayHasPastCapacity(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"forEach new Array", `(function(){ var c=0; var arr=new Array(10); arr[0]=arr[1]=undefined; arr.forEach(function(){ c++ }); return c })()`, "2"},
		{"reduce new Array", `(function(){ var c=0; function cb(p,v){ c++; return v } var arr=new Array(10); arr[0]=arr[1]=undefined; var r=arr.reduce(cb); return c+":"+r })()`, "1:undefined"},
		{"sparse", `(function(){ var a=[]; a[100]=1; var c=0; a.forEach(function(){ c++ }); return c })()`, "1"},
		{"last slot", `(function(){ var a=new Array(5); a[4]=7; var s=0; a.forEach(function(x, i){ s += x * 10 + i }); return s })()`, "74"},
	})
}

// TestArrayMethodNamedCallback: a callback that is the name of a top-level function declaration with a spliceable body
// and global free names is spliced behind a runtime code-identity check (OpFuncIs). A reassignment (mid-loop) or a
// non-callable takes the calling loop; a shadowing block binding, or a body reading a local or `arguments`, is never spliced.
func TestArrayMethodNamedCallback(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"N1", `(function(){ function add(a,b){ return a+b } var s=0; for (var k=0;k<5;k++) s += [1,2,3].reduce(add, 0); return s })()`, "30"},
		{"N2", `(function(){ function add(a,b){ return a+b } add = function(a,b){ return a*b }; return [1,2,3].reduce(add, 1) })()`, "6"},
		{"N3", `(function(){ function add(a,b){ return a+b } add = 5; try { [1].forEach(add) } catch(e) { return e.constructor.name } })()`, "TypeError"},
		{"N4", `(function(){ function add(a,b){ return a+b } { let add = function(a,b){ return a-b }; return [5,1].reduce(add) } })()`, "4"},
		{"N5", `(function(){ var m=10, s=0; function f(x){ s += x*m } [1,2].forEach(f); return s })()`, "30"},
		{"N6", `var gsum=0; (function(){ function f(x){ gsum += x } [1,2,3].forEach(f); return gsum })()`, "6"},
		{"N7", `(function(){ function f(n){ if(!n) return 0; var r=0; function g(){ r = f(n-1)+1 } [1].forEach(g); return r } return f(50) })()`, "50"},
		{"N8", `(function(){ function add(a,b){ return a+b } var r=[]; for (var i=0;i<3;i++){ if (i===2) add = function(a,b){ return a*b }; r.push([2,4].reduce(add, 1)) } return r.join() })()`, "7,7,8"},
		{"N9", `(function(){ function cnt(){ return arguments.length } return [1,2].reduce(cnt, 0) })()`, "4"},
	})
}

// TestArrayMethodNamedSpliceFires: the declared `add` is spliced; the function's only per-element OpCall is the
// reassigned-name fallback and the ordinary call.
func TestArrayMethodNamedSpliceFires(t *testing.T) {
	p := compileProgram(t, `(function(){ function add(a,b){ return a+b } return [1,2,3].reduce(add, 0) })()`)
	found := false
	for i := range p.Funcs {
		fn := p.Funcs[i]
		for off := int(fn.Entry); off < int(fn.Entry)+int(fn.Length); off += bytecode.InstrSize {
			if op, _, _, _ := bytecode.DecodeAt(p.Code, off); op == bytecode.OpFuncIs {
				found = true
			}
		}
	}
	if !found {
		t.Fatal("no OpFuncIs emitted: the declared callback was not spliced")
	}
}
