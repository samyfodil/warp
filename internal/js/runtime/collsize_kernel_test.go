package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// Map.prototype.size and Set.prototype.size are native getters (jitcore.HandMapSize, HandSetSize):
// a property read's getter call answers a Map's or a Set's count in place and a direct call of the
// getter runs its kernel. Each row is node's value on both tiers, with the receivers they must refuse.
func TestCollectionSizeKernelMatchesTheSpec(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"S1 map grows and shrinks", `(function(){ var m=new Map(); var r=[]; for(var i=0;i<5;i++){ m.set(i,i); r.push(m.size) } m.delete(2); r.push(m.size); m.clear(); r.push(m.size); return r.join(',') })()`, "1,2,3,4,5,4,0"},
		{"S2 set grows and shrinks", `(function(){ var s=new Set(); var r=[]; for(var i=0;i<4;i++){ s.add(i%3); r.push(s.size) } s.delete(0); r.push(s.size); return r.join(',') })()`, "1,2,3,3,2"},
		{"S3 subclasses", `(function(){ class M extends Map {} class S extends Set { get size(){ return 'own' } } var n=0; for(var k=0;k<3;k++) n+=new M([[1,2],[3,4]]).size; return n+','+new S([1]).size })()`, "6,own"},
		{"S4 wrong receivers throw", `(function(){ var r=[]; var s=new Set([1]); Object.setPrototypeOf(s, Map.prototype); var xs=[s, Object.create(Map.prototype), Object.create(Set.prototype)]; for (var x of xs) { try { x.size; r.push('no') } catch (e) { r.push(e instanceof TypeError) } } return r.join(',') })()`, "true,true,true"},
		{"S5 direct getter calls", `(function(){ var g=Object.getOwnPropertyDescriptor(Map.prototype,'size').get; var h=Object.getOwnPropertyDescriptor(Set.prototype,'size').get; var m=new Map([[1,1]]); var r=[]; for(var k=0;k<3;k++) r.push(g.call(m)); r.push(h.call(new Set([1,2,3]))); for (var x of [new Set(), 1, undefined]) { try { g.call(x); r.push('no') } catch (e) { r.push(e instanceof TypeError) } } return r.join(',') })()`, "1,1,1,3,true,true,true"},
		{"S6 getter on a global and on a plain object", `(function(){ var g=Object.getOwnPropertyDescriptor(Set.prototype,'size').get; Object.defineProperty(globalThis,'zzSize',{get:g,configurable:true}); var r=[]; try { r.push(zzSize) } catch (e) { r.push(e instanceof TypeError) } finally { delete globalThis.zzSize } var o={}; Object.defineProperty(o,'n',{get:g}); try { r.push(o.n) } catch (e) { r.push(e instanceof TypeError) } var p=Object.create(new Set([4,5])); try { r.push(p.size) } catch (e) { r.push(e instanceof TypeError) } return r.join(',') })()`, "true,true,true"},
		{"S7 size redefined late", `(function(){ var m=new Map([[1,1]]); var r=[m.size]; var d=Object.getOwnPropertyDescriptor(Map.prototype,'size'); Object.defineProperty(Map.prototype,'size',{get(){ return 'x' },configurable:true}); r.push(m.size); Object.defineProperty(Map.prototype,'size',d); r.push(m.size); return r.join(',') })()`, "1,x,1"},
	})
}

// A size read in machine code hands nothing to the bytecode tier.
func TestCollectionSizeReadsStayNative(t *testing.T) {
	src := `var out = ""; function f(m, s) { var n = 0; for (var i = 0; i < 50; i++) n += m.size + s.size; return n; }
		for (let i = 0; i < 3; i++) out = String(f(new Map([[1, 2], [3, 4]]), new Set([1, 2, 3])));`
	if got := runToOut(t, src, false); got != "250" {
		t.Fatalf("bytecode %q", got)
	}
	n := 0
	ZZBaselineStepHook = func(op bytecode.Op) {
		if op == bytecode.OpGetProp {
			n++
		}
	}
	got := runToOut(t, src, true)
	ZZBaselineStepHook = nil
	if got != "250" {
		t.Fatalf("native %q", got)
	}
	if n != 0 {
		t.Fatalf("%d property reads handed off", n)
	}
}
