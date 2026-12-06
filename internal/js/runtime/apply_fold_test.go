package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestApplyFixedArity: `f.apply(t, arr)` is a fixed-arity call of f when the method is the intrinsic apply and arr a
// plain Array of length <= 4 (compiler/arraymethod.go compileApplyCall), and the real call otherwise. Rows A1-A23
// cover this binding, array shape, patched/own apply, receiver and argument kinds, evaluation order, subclasses,
// throwing callees and recursion (40 deep: a native frame through apply fits ~67 of this harness's 256KB stack,
// see TestRegCompactRecursionCeiling).
func TestApplyFixedArity(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"A1", `(function(){ function g(a,b){ return a+b } var ar=[1,2], s=0; for (var i=0;i<1000;i++){ s=s+g.apply(null,ar)+i } return s })()`, "502500"},
		{"A2", `(function(){ function h(){ return this.v } var o={v:5}; return h.apply(o, []) })()`, "5"},
		{"A3", `(function(){ function h(){ return this === globalThis } return h.apply(null, []) })()`, "true"},
		{"A4", `(function(){ function h(){ "use strict"; return this } return String(h.apply(null, [])) })()`, "null"},
		{"A5", `(function(){ function h(){ return arguments.length } return h.apply(null, [1,2,3,4,5,6]) })()`, "6"},
		{"A6", `(function(){ function h(){ return arguments.length+":"+(1 in arguments)+":"+arguments[1] } return h.apply(null, [1,,3]) })()`, "3:true:undefined"},
		{"A7", `(function(){ function h(){ return Array.prototype.join.call(arguments) } return h.apply(null, {length:2, 0:"a", 1:"b"}) })()`, "a,b"},
		{"A8", `(function(){ function h(){ return arguments.length } return h.apply(null, null)+","+h.apply(null, undefined) })()`, "0,0"},
		{"A9", `(function(){ Function.prototype.apply = function(){ return "patched" }; function h(){ return 1 } return h.apply(null, [1]) })()`, "patched"},
		{"A10", `(function(){ var f=function(){ return 1 }; f.apply=function(){ return "own" }; return f.apply(null, []) })()`, "own"},
		{"A11", `(function(){ var o=Object.create(Function.prototype); try { o.apply(null, []) } catch(e) { return e.constructor.name } })()`, "TypeError"},
		{"A12", `(function(){ function h(){ return 1 } try { h.apply(null, 5) } catch(e) { return e.constructor.name } })()`, "TypeError"},
		{"A13", `(function(){ function h(){ return Array.prototype.join.call(arguments) } var a=[1,2]; Object.defineProperty(a, 1, {get(){ return 9 }}); return h.apply(null, a) })()`, "1,9"},
		{"A14", `(function(){ var log=[]; function f(){ log.push("call") } (log.push("f"), f).apply((log.push("t"), null), (log.push("a"), [])); return log.join() })()`, "f,t,a,call"},
		{"A15", `(function(){ function h(){ var s=0; for (var i=0;i<arguments.length;i++) s+=arguments[i]; return arguments.length+"/"+s } var r=[], a=[]; for (var k=0;k<=5;k++){ r.push(h.apply(null, a)); a.push(k+1) } return r.join() })()`, "0/0,1/1,2/3,3/6,4/10,5/15"},
		{"A16", `(function(){ var b=function(x,y){ return this.v+x+y }.bind({v:1}); return b.apply({v:100}, [2,3]) })()`, "6"},
		{"A17", `(function(){ function h(){ return arguments.length } class A extends Array {} var a=new A(); a.push(1,2); return h.apply(null, a) })()`, "2"},
		{"A18", `(function(){ function h(){ return Array.prototype.join.call(arguments) } Array.prototype[Symbol.iterator]=function*(){ yield 99 }; return h.apply(null, [1,2]) })()`, "1,2"},
		{"A19", `(function(){ return Math.max.apply(null, [1,5,3]) })()`, "5"},
		{"A20", `(function(){ function h(){ throw new RangeError("x") } try { h.apply(null, [1]) } catch(e) { return e.constructor.name } })()`, "RangeError"},
		{"A21", `(function(){ function r(n){ return n===0 ? 0 : 1+r.apply(null, [n-1]) } return r(40) })()`, "40"},
		{"A22", `(function(){ class C {} try { C.apply(null, []) } catch(e) { return e.constructor.name } })()`, "TypeError"},
		{"A23", `(function(){ function h(a,b,c,d){ return [a,b,c,d].join("|") } var a=[1,2,3,4]; var r=h.apply(null, a); a.length=1; return r+";"+h.apply(null, a) })()`, "1|2|3|4;1|||"},
		{"A24", `(function(){ var o={ m: function(a){ return this===o && a } }; return o.m.apply(o, [7]) })()`, "7"},
	})
}

// TestApplyFoldFires: the fold is emitted for the headline shape (OpIntrinsicIs in the bytecode).
func TestApplyFoldFires(t *testing.T) {
	p := compileProgram(t, `(function(){ function g(a,b){ return a+b } return g.apply(null, [1,2]) })()`)
	for i := range p.Funcs {
		fn := p.Funcs[i]
		for off := int(fn.Entry); off < int(fn.Entry)+int(fn.Length); off += bytecode.InstrSize {
			if op, _, _, _ := bytecode.DecodeAt(p.Code, off); op == bytecode.OpIntrinsicIs {
				return
			}
		}
	}
	t.Fatal("no OpIntrinsicIs emitted: g.apply(null, [1,2]) was not folded")
}

// TestIntrinsicIsInMachineCode: OpIntrinsicIs, the guard of the apply fold and of a scalar-replaced
// new Array(n), runs in machine code: the intrinsic, an own apply, a patched apply and a replaced Array
// answer as the bytecode tier does, and none hands off.
func TestIntrinsicIsInMachineCode(t *testing.T) {
	for _, c := range []struct{ name, src string }{
		{"apply", `function g(a, b) { return a + b } function f(x) { return g.apply(null, x) } var s = 0; for (var i = 0; i < 200; i++) s += f([i, 1]); s`},
		{"own apply", `function g() { return 1 } g.apply = function () { return 2 }; function f() { return g.apply(null, [1]) } var s = 0; for (var i = 0; i < 200; i++) s += f(); s`},
		{"patched apply", `function g() { return 1 } function f() { return g.apply(null, [1]) } var s = 0; for (var i = 0; i < 200; i++) { if (i === 100) Function.prototype.apply = function () { return 5 }; s += f() } s`},
		{"array", `function f(n) { var a = new Array(4); a[0] = n; a[1] = 2; return a.length + a[0] * a[1] } var s = 0; for (var i = 1; i < 200; i++) s += f(i & 7); s`},
		{"replaced array", `function f(n) { var a = new Array(4); a[0] = n; a[1] = 2; return a.length + a[0] * a[1] } var s = 0; for (var i = 1; i < 200; i++) { if (i === 100) Array = function (n) { this.length = n + 1 }; s += f(3) } s`},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, c.src)
			emitted := false
			for off := 0; off+bytecode.InstrSize <= len(p.Code); off += bytecode.InstrSize {
				if op, _, _, _ := bytecode.DecodeAt(p.Code, off); op == bytecode.OpIntrinsicIs {
					emitted = true
				}
			}
			if !emitted {
				t.Fatal("no OpIntrinsicIs emitted")
			}
			want := runGetPropProgram(t, p, false)
			n := 0
			ZZBaselineStepHook = func(op bytecode.Op) {
				if op == bytecode.OpIntrinsicIs {
					n++
				}
			}
			got := runGetPropProgram(t, p, true)
			ZZBaselineStepHook = nil
			if got != want {
				t.Fatalf("native %q, bytecode %q", got, want)
			}
			if n != 0 {
				t.Fatalf("%d OpIntrinsicIs handoffs", n)
			}
		})
	}
}
