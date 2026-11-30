package runtime

// Tier battery for the call-site splice of a declared function (internal/compiler/callsplice.go):
// `g.apply(t, arr)` and `g(a0, ..., ...arr)` compile g's body in place of the call when the argument
// array fills g's parameters exactly and OpFuncIs says the callee still runs g's declaration. Every
// row runs on all three tiers and every `want` is what node v23.11.1 prints.
//
// The loops run 600 iterations so the lowered tier answers; a row that changes something does it at
// iteration 300 and reports the value before and after. Rows cover the ways the splice's claim can
// become false: the method patched, deleted, made an accessor or shadowed; the iteration protocol
// patched; a non-array argument list; holes read through the prototype; the array growing and
// shrinking; g reassigned or throwing; and a g the splice must refuse (reads `this`, `arguments`,
// `new.target`, or a local of an enclosing activation).

import (
	"testing"

	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/mem"
)

func callSpliceRows() []tierStringCase {
	return []tierStringCase{
		// g.apply(t, arr) over a declared g
		{"cs_apply_warm", `(function(){ function g(a,b){return a+b;} var ar=[1,2]; var s=0; for(var i=0;i<600;i++){ s=s+g.apply(null,ar)+i; } return s; })()`, "181500"},
		{"cs_apply_patch_midloop", `(function(){ function g(a,b){return a+b;} var ar=[1,2]; var x=0,y=0; for(var i=0;i<600;i++){ if(i===300) Function.prototype.apply=function(t,a){return 100;}; var v=g.apply(null,ar); if(i===299)x=v; if(i===599)y=v; } return x+"/"+y; })()`, "3/100"},
		{"cs_apply_patch_before", `(function(){ var old=Function.prototype.apply; Function.prototype.apply=function(t,a){return "P"+a.length;}; function g(a,b){return a+b;} var ar=[1,2]; var r=""; for(var i=0;i<600;i++){ r=g.apply(null,ar); } Function.prototype.apply=old; return r; })()`, "P2"},
		{"cs_apply_delete_midloop", `(function(){ function g(a,b){return a+b;} var ar=[1,2]; var x=0,y=""; for(var i=0;i<600;i++){ if(i===300) delete Function.prototype.apply; try{ var v=g.apply(null,ar); if(i===299)x=v; if(i===599)y=v; }catch(e){ y=e.constructor.name; } } return x+"/"+y; })()`, "3/TypeError"},
		{"cs_apply_accessor_midloop", `(function(){ function g(a,b){return a+b;} var ar=[1,2]; var x=0,y=0,n=0; for(var i=0;i<600;i++){ if(i===300) Object.defineProperty(Function.prototype,"apply",{configurable:true,get:function(){n++;return function(){return 7;};}}); var v=g.apply(null,ar); if(i===299)x=v; if(i===599)y=v; } return x+"/"+y+"/"+n; })()`, "3/7/300"},
		{"cs_apply_own_shadow_midloop", `(function(){ function g(a,b){return a+b;} var ar=[1,2]; var x=0,y=0; for(var i=0;i<600;i++){ if(i===300) g.apply=function(){return 42;}; var v=g.apply(null,ar); if(i===299)x=v; if(i===599)y=v; } return x+"/"+y; })()`, "3/42"},
		{"cs_apply_setproto_midloop", `(function(){ function g(a,b){return a+b;} var ar=[1,2]; var x=0,y=0; for(var i=0;i<600;i++){ if(i===300) Object.setPrototypeOf(g,{apply:function(){return 55;}}); var v=g.apply(null,ar); if(i===299)x=v; if(i===599)y=v; } return x+"/"+y; })()`, "3/55"},
		{"cs_apply_arraylike", `(function(){ function g(a,b){return a+b;} var ar={length:2,0:1,1:2}; var s=0; for(var i=0;i<600;i++){ s=s+g.apply(null,ar); } return s; })()`, "1800"},
		{"cs_apply_arguments", `(function(){ function g(a,b){return a+b;} function h(){ var s=0; for(var i=0;i<600;i++){ s=s+g.apply(null,arguments); } return s; } return h(3,4); })()`, "4200"},
		{"cs_apply_holes_proto", `(function(){ function g(a,b,c){return a+"-"+b+"-"+c;} var ar=[1,,3]; Array.prototype[1]="P"; var r=""; for(var i=0;i<600;i++){ r=g.apply(null,ar); } delete Array.prototype[1]; return r; })()`, "1-P-3"},
		{"cs_apply_holes", `(function(){ function g(a,b){return ""+a+b;} var ar=[,2]; var r=""; for(var i=0;i<600;i++){ r=g.apply(null,ar); } return r; })()`, "undefined2"},
		{"cs_apply_short", `(function(){ function g(a,b){return ""+a+"|"+b;} var ar=[1]; var r=""; for(var i=0;i<600;i++){ r=g.apply(null,ar); } return r; })()`, "1|undefined"},
		{"cs_apply_long", `(function(){ function g(a,b){return a+b;} var ar=[1,2,3]; var s=0; for(var i=0;i<600;i++){ s=s+g.apply(null,ar); } return s; })()`, "1800"},
		{"cs_apply_grow_midloop", `(function(){ function g(a,b){return a+b;} var ar=[1,2]; var x=0,y=0; for(var i=0;i<600;i++){ if(i===300) ar.push(10); if(i===400) ar.shift(); var v=g.apply(null,ar); if(i===299)x=v; if(i===599)y=v; } return x+"/"+y; })()`, "3/12"},
		{"cs_apply_this", `(function(){ function g(a){return this.x+a;} var o={x:5}; var ar=[1]; var s=0; for(var i=0;i<600;i++){ s=s+g.apply(o,ar); } return s; })()`, "3600"},
		{"cs_apply_arguments_in_g", `(function(){ function g(a,b){return arguments.length+a+b;} var ar=[1,2]; var s=0; for(var i=0;i<600;i++){ s=s+g.apply(null,ar); } return s; })()`, "3000"},
		{"cs_apply_newtarget", `(function(){ function g(a,b){return new.target===undefined?a+b:-1;} var ar=[1,2]; var s=0; for(var i=0;i<600;i++){ s=s+g.apply(null,ar); } return s; })()`, "1800"},
		{"cs_apply_throws", `(function(){ function g(a,b){ if(a>b) throw new RangeError("big"); return a+b; } var ar=[1,2]; var s=0,c=0; for(var i=0;i<600;i++){ if(i===300){ar[0]=5;} try{ s=s+g.apply(null,ar); }catch(e){ c++; } } return s+"/"+c; })()`, "900/300"},
		{"cs_apply_reassign_midloop", `(function(){ function g(a,b){return a+b;} var ar=[3,4]; var x=0,y=0; for(var i=0;i<600;i++){ if(i===300) g=function(a,b){return a*b;}; var v=g.apply(null,ar); if(i===299)x=v; if(i===599)y=v; } return x+"/"+y; })()`, "7/12"},
		{"cs_apply_this_order", `(function(){ function g(a,b){return a+b;} var ar=[1,2]; var n=0,s=0; for(var i=0;i<600;i++){ s=s+g.apply((n++,null),ar); } return s+"/"+n; })()`, "1800/600"},
		{"cs_apply_free_local", `(function(){ var k=10; function g(a,b){return a+b+k;} var ar=[1,2]; var s=0; for(var i=0;i<600;i++){ if(i===300)k=20; s=s+g.apply(null,ar); } return s; })()`, "10800"},
		{"cs_apply_free_global", `(function(){ function g(a,b){return a+b+Math.PI;} var ar=[1,2]; var s=0; for(var i=0;i<600;i++){ s=s+g.apply(null,ar); } return s.toFixed(3); })()`, "3684.956"},
		{"cs_apply_not_callable", `(function(){ var g={apply:Function.prototype.apply}; var ar=[1,2]; try{ for(var i=0;i<600;i++){ g.apply(null,ar); } }catch(e){ return e.constructor.name; } return "none"; })()`, "TypeError"},
		{"cs_apply_rest", `(function(){ function g(a,...r){return a+r.length;} var ar=[1,2,3]; var s=0; for(var i=0;i<600;i++){ s=s+g.apply(null,ar); } return s; })()`, "1800"},
		{"cs_apply_object_elem", `(function(){ function g(a,b){return a+b;} var o={valueOf:function(){return 7;}}; var ar=[o,1]; var s=0; for(var i=0;i<600;i++){ s=s+g.apply(null,ar); } return s; })()`, "4800"},
		{"cs_apply_proxy_arr", `(function(){ function g(a,b){return a+b;} var n=0; var ar=new Proxy([1,2],{get:function(t,k){n++;return t[k];}}); var s=0; for(var i=0;i<600;i++){ s=s+g.apply(null,ar); } return s+"/"+n; })()`, "1800/1800"},
		{"cs_apply_recursion", `(function(){ function f(n){ return n ? f.apply(null,[n-1])+1 : 0; } return f(50); })()`, "50"},
		// g(a0, ..., ...arr) over a declared g
		{"cs_spread_warm", `(function(){ function g(a,b,c){return a+b+c;} var ar=[1,2]; var s=0; for(var i=0;i<600;i++){ s=s+g(i,...ar); } return s; })()`, "181500"},
		{"cs_spread_lone", `(function(){ function g(a,b){return a*b;} var ar=[3,4]; var s=0; for(var i=0;i<600;i++){ s=s+g(...ar); } return s; })()`, "7200"},
		{"cs_spread_iter_patch_midloop", `(function(){ function g(a,b,c){return a+b+c;} var ar=[1,2]; var x=0,y=0; var old=Array.prototype[Symbol.iterator]; for(var i=0;i<600;i++){ if(i===300) Array.prototype[Symbol.iterator]=function*(){ yield 10; yield 20; }; var v=g(i,...ar); if(i===299)x=v; if(i===599)y=v; } Array.prototype[Symbol.iterator]=old; return x+"/"+y; })()`, "302/629"},
		{"cs_spread_next_patch_midloop", `(function(){ function g(a,b,c){return a+"|"+b+"|"+c;} var ar=[1,2]; var x="",y=""; var AIP=Object.getPrototypeOf([][Symbol.iterator]()); var old=AIP.next; for(var i=0;i<600;i++){ if(i===300){ var n=0; AIP.next=function(){ n++; return n<=2?{value:"N"+n,done:false}:(n=0,{value:undefined,done:true}); }; } var v=g(0,...ar); if(i===299)x=v; if(i===599)y=v; } AIP.next=old; return x+"/"+y; })()`, "0|1|2/0|N1|N2"},
		{"cs_spread_own_iter_midloop", `(function(){ function g(a,b,c){return a+"|"+b+"|"+c;} var ar=[1,2]; var x="",y=""; for(var i=0;i<600;i++){ if(i===300) ar[Symbol.iterator]=function*(){ yield "o"; }; var v=g(0,...ar); if(i===299)x=v; if(i===599)y=v; } return x+"/"+y; })()`, "0|1|2/0|o|undefined"},
		{"cs_spread_string", `(function(){ function g(a,b,c){return a+b+c;} var s=""; for(var i=0;i<600;i++){ s=g("x",..."yz"); } return s; })()`, "xyz"},
		{"cs_spread_set", `(function(){ function g(a,b,c){return a+b+c;} var st=new Set([1,2]); var s=0; for(var i=0;i<600;i++){ s=s+g(i,...st); } return s; })()`, "181500"},
		{"cs_spread_generator", `(function(){ function g(a,b,c){return a+b+c;} function* gen(){ yield 1; yield 2; } var s=0; for(var i=0;i<600;i++){ s=s+g(i,...gen()); } return s; })()`, "181500"},
		{"cs_spread_holes_proto", `(function(){ function g(a,b,c){return a+"-"+b+"-"+c;} var ar=[1,,3]; Array.prototype[1]="P"; var r=""; for(var i=0;i<600;i++){ r=g(...ar); } delete Array.prototype[1]; return r; })()`, "1-P-3"},
		{"cs_spread_holes", `(function(){ function g(a,b,c){return ""+a+b+c;} var ar=[1,,3]; var r=""; for(var i=0;i<600;i++){ r=g(...ar); } return r; })()`, "1undefined3"},
		{"cs_spread_grow_midloop", `(function(){ function g(a,b,c){return a+b+c;} var ar=[1,2]; var x=0,y=0; for(var i=0;i<600;i++){ if(i===300) ar.push(10); if(i===400) ar.pop(); if(i===450) ar.length=1; var v=g(i,...ar); if(i===299)x=v; if(i===599)y=v; } return x+"/"+y; })()`, "302/NaN"},
		{"cs_spread_reassign_midloop", `(function(){ function g(a,b,c){return a+b+c;} var ar=[3,4]; var x=0,y=0; for(var i=0;i<600;i++){ if(i===300) g=function(a,b,c){return a*b*c;}; var v=g(1,...ar); if(i===299)x=v; if(i===599)y=v; } return x+"/"+y; })()`, "8/12"},
		{"cs_spread_throws", `(function(){ function g(a,b,c){ if(a>=300) throw new TypeError("t"); return a+b+c; } var ar=[1,2]; var s=0,c=0; for(var i=0;i<600;i++){ try{ s=s+g(i,...ar); }catch(e){ c++; } } return s+"/"+c; })()`, "45750/300"},
		{"cs_spread_this", `(function(){ "use strict"; function g(a,b){ return (this===undefined?"U":"D")+a+b; } var ar=[1,2]; var r=""; for(var i=0;i<600;i++){ r=g(...ar); } return r; })()`, "U12"},
		{"cs_spread_arguments_in_g", `(function(){ function g(a,b,c){return arguments.length+a+b+c;} var ar=[1,2]; var s=0; for(var i=0;i<600;i++){ s=s+g(i,...ar); } return s; })()`, "183300"},
		{"cs_spread_newtarget", `(function(){ function g(a,b,c){ return new.target===undefined?a+b+c:-1; } var ar=[1,2]; var s=0; for(var i=0;i<600;i++){ s=s+g(i,...ar); } return s; })()`, "181500"},
		{"cs_spread_arguments_obj", `(function(){ function g(a,b,c){return a+b+c;} function h(){ var s=0; for(var i=0;i<600;i++){ s=s+g(i,...arguments); } return s; } return h(3,4); })()`, "183900"},
		{"cs_spread_eval_order", `(function(){ function g(a,b,c){return a+b+c;} var log=""; var ar=[1,2]; function A(){ log+="A"; return 1; } function B(){ log+="B"; return ar; } var s=0; for(var i=0;i<3;i++){ s=s+g(A(),...B()); } return s+log; })()`, "12ABABAB"},
		{"cs_spread_free_local", `(function(){ var k=10; function g(a,b,c){return a+b+c+k;} var ar=[1,2]; var s=0; for(var i=0;i<600;i++){ if(i===300)k=20; s=s+g(i,...ar); } return s; })()`, "190500"},
		{"cs_spread_fewer_params", `(function(){ function g(a){return a;} var ar=[1,2,3]; var s=0; for(var i=0;i<600;i++){ s=s+g(i,...ar); } return s; })()`, "179700"},
		{"cs_spread_more_params", `(function(){ function g(a,b,c,d){return ""+a+b+c+d;} var ar=[1,2]; var r=""; for(var i=0;i<600;i++){ r=g(0,...ar); } return r; })()`, "012undefined"},
		{"cs_spread_object_elems", `(function(){ function g(a,b,c){return a+b+c;} var o={valueOf:function(){return 5;}}; var ar=[o,o]; var s=0; for(var i=0;i<600;i++){ s=s+g(i,...ar); } return s; })()`, "185700"},
		{"cs_spread_nested_call", `(function(){ function g(a,b,c){return a+b+c;} var ar=[1,2]; var s=0; for(var i=0;i<600;i++){ s=s+g(g(i,...ar),...ar); } return s; })()`, "183300"},
		{"cs_spread_recursion", `(function(){ function f(n){ return n ? f(...[n-1])+1 : 0; } return f(50); })()`, "50"},
		{"cs_apply_short_proto", `(function(){ function g(a,b){return ""+a+"|"+b;} var ar=[1]; Array.prototype[1]="P"; var r=""; for(var i=0;i<600;i++){ r=g.apply(null,ar); } delete Array.prototype[1]; return r; })()`, "1|undefined"},
		{"cs_spread_short_proto", `(function(){ function g(a,b,c){return ""+a+"|"+b+"|"+c;} var ar=[1]; Array.prototype[1]="P"; var r=""; for(var i=0;i<600;i++){ r=g(0,...ar); } delete Array.prototype[1]; return r; })()`, "0|1|undefined"},
		{"cs_spread_rest", `(function(){ function g(a,...r){return a+r.length;} var ar=[1,2,3]; var s=0; for(var i=0;i<600;i++){ s=s+g(i,...ar); } return s; })()`, "181500"},
	}
}

// TestCallSpliceTiers pins the splice against node on all three tiers.
func TestCallSpliceTiers(t *testing.T) { runTierStringCases(t, callSpliceRows()) }

// TestCallSpliceKnobOffAblation re-runs the battery with the splice not emitted: every answer must be
// the same, since the splice replaces a call whose result the battery already pins.
func TestCallSpliceKnobOffAblation(t *testing.T) {
	defer compiler.SetCallSpliceForTest(false)()
	runTierStringCases(t, callSpliceRows())
}

// callSpliceEntries runs src on the bytecode tier, where FuncEntryHook sees every activation, and
// counts the entries into a function named fn: a callee spliced at every site is never entered.
func callSpliceEntries(t *testing.T, src, fn string) (int, string) {
	t.Helper()
	p := compileProgram(t, src)
	n := 0
	FuncEntryHook = func(_, idx uint32, _ bool) {
		if int(idx) < len(p.Funcs) && p.Funcs[idx].Name == fn {
			n++
		}
	}
	defer func() { FuncEntryHook = nil }()
	v := New(mem.New(1<<24, 1<<18))
	if err := v.LoadProgram(p); err != nil {
		t.Fatalf("LoadProgram: %v", err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatalf("InstallBuiltins: %v", err)
	}
	got, err := v.Run()
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	return n, v.ToString(got)
}

// TestCallSpliceCensus: on the gap-map shapes g is never entered (every call is its spliced body),
// and with the splice ablated it is.
func TestCallSpliceCensus(t *testing.T) {
	for _, sh := range []struct{ name, src, want string }{
		{"apply_hostbuiltin", `(function(){ function g(a,b){return a+b;} var ar=[1,2]; var s=0; for(var i=0;i<1000;i=i+1){ s=s+g.apply(null,ar)+i; } return s; })()`, "502500"},
		{"spread_args", `(function(){ function g(a,b,c){return a+b+c;} var ar=[1,2]; var s=0; for(var i=0;i<1000;i=i+1){ s=s+g(i,...ar); } return s; })()`, "502500"},
	} {
		n, got := callSpliceEntries(t, sh.src, "g")
		if got != sh.want || n != 0 {
			t.Errorf("%s: got %s with %d entries of g, want %s with 0", sh.name, got, n, sh.want)
		}
		func() {
			defer compiler.SetCallSpliceForTest(false)()
			n, got := callSpliceEntries(t, sh.src, "g")
			if got != sh.want || n == 0 {
				t.Errorf("%s ablated: got %s with %d entries of g, want %s with at least one", sh.name, got, n, sh.want)
			}
		}()
	}
}
