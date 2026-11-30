package runtime

// Tier battery for the closure splice (internal/compiler/closuresplice.go): a direct call `f()` of a
// local holding a closure of a known FuncProto compiles that function's body behind OpFuncIs, with
// its free variables read and written through the callee's own upvalue boxes. Every `want` is node's
// answer; loops run 600 iterations so the lowered tier answers, and a change lands at iteration 300.
//
// Rows cover the ways the splice's claim can become false: the closure reassigned; two closures of
// one FuncProto with separate boxes; a box shared with another closure and with the caller's own
// boxed local, written from outside mid-loop; a let, a let in its dead zone, a const upvalue; a body
// the splice must refuse (this, arguments, a strict body under a sloppy caller); a free name the
// caller shadows; missing and extra arguments with side effects; a throw; recursion through the
// spliced name; an escaping declared function; an allocating loop that sweeps. (The legacy
// .caller/.arguments refusal is pinned by TestSuspendedGeneratorKeepsItsFunctionObject's
// sloppy_caller row, on the bytecode tier.)

import (
	"testing"

	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/mem"
)

func closureSpliceRows() []tierStringCase {
	return []tierStringCase{
		{"cl_counter_warm", `(function(){ function mk(){ var c=0; return function(){ c=c+1; return c; }; } var f=mk(); var s=0; for(var i=0;i<600;i++){ s=s+f(); } return s; })()`, "180300"},
		{"cl_reassign_other_proto", `(function(){ function mk(){ var c=0; return function(){ c=c+1; return c; }; } function mk2(){ var d=100; return function(){ d=d-1; return d; }; } var f=mk(); var x=0,y=0; for(var i=0;i<600;i++){ if(i===300) f=mk2(); var v=f(); if(i===299)x=v; if(i===599)y=v; } return x+"/"+y; })()`, "300/-200"},
		{"cl_reassign_same_proto", `(function(){ function mk(){ var c=0; return function(){ c=c+1; return c; }; } var f=mk(); var old=f; var x=0,y=0; for(var i=0;i<600;i++){ if(i===300) f=mk(); var v=f(); if(i===299)x=v; if(i===599)y=v; } return x+"/"+y+"/"+old(); })()`, "300/300/301"},
		{"cl_two_instances", `(function(){ function mk(){ var c=0; return function(){ c=c+1; return c; }; } var f=mk(); var g=mk(); var s=0; for(var i=0;i<600;i++){ s=s+f()*1000+(i%2?g():0); } return s+"/"+f()+"/"+g(); })()`, "180345150/601/301"},
		{"cl_shared_box_pair", `(function(){ var inc, get; function mk(){ var c=0; inc=function(){ c=c+1; return c; }; get=function(){ return c; }; } mk(); var f=inc; var s=0; for(var i=0;i<600;i++){ f(); if(i%100===0) s=s+get(); } return s+"/"+get(); })()`, "1506/600"},
		{"cl_caller_box_alias", `(function(){ var c=0; var f=function(){ c=c+1; return c; }; var keep=f; var s=0; for(var i=0;i<600;i++){ s=s+f()+c; } return s+"/"+c; })()`, "360600/600"},
		{"cl_caller_box_alias_write", `(function(){ var c=0; var f=function(){ c=c+1; return c; }; var keep=f; var s=0; for(var i=0;i<600;i++){ if(i===300) c=1000; s=s+f(); } return s+"/"+c; })()`, "390300/1300"},
		{"cl_let_upval", `(function(){ function mk(){ let c=0; return function(){ c=c+1; return c; }; } var f=mk(); var s=0; for(var i=0;i<600;i++){ s=s+f(); } return s; })()`, "180300"},
		{"cl_let_tdz", `(function(){ function mk(){ var f=function(){ return c; }; var r; try { r=f(); } catch(e) { r=e.constructor.name; } let c=5; return r+"/"+f(); } return mk(); })()`, "ReferenceError/5"},
		{"cl_const_upval_write", `(function(){ function mk(){ const c=0; return function(){ c=c+1; return c; }; } var f=mk(); var r=""; for(var i=0;i<600;i++){ try { f(); } catch(e) { r=e.constructor.name; } } return r; })()`, "TypeError"},
		{"cl_this_in_body", `(function(){ function mk(){ var c=0; return function(){ c=c+1; return this===undefined?c:c; }; } var f=mk(); var s=0; for(var i=0;i<600;i++){ s=s+f(); } return s; })()`, "180300"},
		{"cl_arguments_in_body", `(function(){ function mk(){ var c=0; return function(){ c=c+arguments.length; return c; }; } var f=mk(); var s=0; for(var i=0;i<600;i++){ s=s+f(1,2); } return s; })()`, "360600"},
		{"cl_throws", `(function(){ function mk(){ var c=0; return function(){ c=c+1; if(c%100===0) throw new RangeError("r"); return c; }; } var f=mk(); var s=0,t=0; for(var i=0;i<600;i++){ try { s=s+f(); } catch(e) { t++; } } return s+"/"+t; })()`, "178200/6"},
		{"cl_params_missing_extra", `(function(){ function mk(){ var t=0; return function(a,b){ t=t+a+(b===undefined?100:b); return t; }; } var f=mk(); var n=0; var s=0; for(var i=0;i<600;i++){ s=s+(i%2?f(1):f(1,2,n++)); } return s+"/"+n; })()`, "9360900/300"},
		{"cl_strict_mismatch", `(function(){ function mk(){ "use strict"; return function(){ undeclaredZZ = 1; return 1; }; } var f=mk(); var r="none"; for(var i=0;i<600;i++){ try { f(); } catch(e) { r=e.constructor.name; } } return r; })()`, "ReferenceError"},
		{"cl_global_shadow", `(function(){ function mk(){ var c=0; return function(){ c=c+1; return Math.floor(c/2); }; } var f=mk(); var Math={floor:function(){ return -1; }}; var s=0; for(var i=0;i<600;i++){ s=s+f(); } return s; })()`, "-600"},
		{"cl_recursive", `(function(){ var f; function mk(){ var c=0; return function(n){ c=c+1; return n>0?f(n-1)+1:c; }; } f=mk(); var s=0; for(var i=0;i<600;i++){ s=s+f(3); } return s; })()`, "723000"},
		{"cl_declared_escaping", `(function(){ var k=1; function g(a){ return a+k; } var keep=g; var s=0; for(var i=0;i<600;i++){ if(i===300) k=2; s=s+g(i); } return s; })()`, "180600"},
		{"cl_declared_reassigned", `(function(){ var k=1; function g(a){ return a+k; } var keep=g; var s=0; for(var i=0;i<600;i++){ if(i===300) g=function(a){ return -a; }; s=s+g(i); } return s; })()`, "-89700"},
		{"cl_to_nonfunction", `(function(){ function mk(){ var c=0; return function(){ c=c+1; return c; }; } var f=mk(); var s=0; try { for(var i=0;i<600;i++){ if(i===300) f=42; s=s+f(); } } catch(e) { return s+"/"+e.constructor.name; } return "no"; })()`, "45150/TypeError"},
		{"cl_body_loop", `(function(){ function mk(){ var c=0; return function(n){ for(var j=0;j<n;j++){ c=c+j; } return c; }; } var f=mk(); var s=0; for(var i=0;i<600;i++){ s=s+f(i%5); } return s; })()`, "358800"},
		{"cl_upval_object", `(function(){ function mk(){ var o={n:0}; return function(){ o.n=o.n+1; return o.n; }; } var f=mk(); var s=0; for(var i=0;i<600;i++){ s=s+f(); } return s; })()`, "180300"},
		{"cl_upval_reassigned_outside", `(function(){ var c=0; function mk(){ return function(){ c=c+1; return c; }; } var f=mk(); var s=0; for(var i=0;i<600;i++){ if(i===300) c=-1000; s=s+f(); } return s+"/"+c; })()`, "-209700/-700"},
		{"cl_closure_per_iter_let", `(function(){ var keep; var s=0; for(let i=0;i<600;i=i+1){ var f=function(){ return i; }; keep=f; s=s+f(); } return s+"/"+keep(); })()`, "179700/599"},
		{"cl_var_literal_escaping", `(function(){ var t=0; var f=function(a){ t=t+a; return t; }; var keep=[f]; var s=0; for(var i=0;i<600;i++){ s=s+f(i); } return s+"/"+t; })()`, "35999900/179700"},
		{"cl_gc_pressure", `(function(){ function mk(){ var c=0; return function(){ c=c+1; return c; }; } var f=mk(); var keep=[]; var s=0; for(var i=0;i<30000;i++){ var a=[i,i,i,i,i,i,i,i]; if(i%1000===0) keep.push(a); s=s+f(); } return s+"/"+keep.length; })()`, "450015000/30"},
		{"cl_upval_function_value", `(function(){ function mk(){ var h=function(x){ return x*2; }; return function(a){ return h(a); }; } var f=mk(); var s=0; for(var i=0;i<600;i++){ s=s+f(i); } return s; })()`, "359400"},
		{"cl_nested_splice_call", `(function(){ function mk(){ var c=0; return function(){ c=c+1; return c; }; } var f=mk(); var g=mk(); var s=0; for(var i=0;i<600;i++){ s=s+f()+g()+f(); } return s; })()`, "900900"},
		{"cl_block_shadow_global", `(function(){ function mk(){ var c=0; return function(){ c=c+1; return Math.floor(c/2); }; } var f=mk(); var s=0; for(var i=0;i<600;i++){ let Math={floor:function(){ return -1; }}; s=s+f(); } return s; })()`, "90000"},
		{"cl_with_scope_literal", `(function(){ var o={c:5}; var f; with(o){ f=function(){ c=c+1; return c; }; } var s=0; for(var i=0;i<600;i++){ s=s+f(); } return s+"/"+o.c; })()`, "183300/605"},
		{"cl_eval_scope_shadow", `(function(){ function mk(){ eval("var Math={floor:function(){return 7;}}"); var c=0; return function(){ c=c+1; return Math.floor(c); }; } var f=mk(); var s=0; for(var i=0;i<600;i++){ s=s+f(); } return s; })()`, "4200"},
		{"cl_literal_body", `(function(){ function mk(){ var c=0; return function(){ c=c+1; var o={v:c}; return o.v; }; } var f=mk(); var s=0; for(var i=0;i<600;i++){ s=s+f(); } return s; })()`, "180300"},
		{"cl_strict_counter", `(function(){ "use strict"; function mk(){ var c=0; return function(){ c=c+1; return c; }; } var f=mk(); var s=0; for(var i=0;i<600;i++){ s=s+f(); } return s; })()`, "180300"},
		{"cl_strict_calls_in_body", `(function(){ "use strict"; function mk(){ var c=0; return function(){ c=c+1; return Math.max(c,0); }; } var f=mk(); var s=0; for(var i=0;i<600;i++){ s=s+f(); } return s; })()`, "180300"},
		{"cl_yieldless_generator", `(function(){ var got=0; function* f(){ got++; } var keep=f; for(var i=0;i<600;i++){ f(); } return got; })()`, "0"},
		{"cl_yieldless_async", `(function(){ var got=0; async function f(){ got++; } var keep=f; var r; for(var i=0;i<600;i++){ r=f(); } return got+"/"+(r instanceof Promise); })()`, "600/true"},
	}
}

// TestClosureSpliceTiers pins the splice against node on all three tiers.
func TestClosureSpliceTiers(t *testing.T) { runTierStringCases(t, closureSpliceRows()) }

// TestClosureSpliceKnobOffAblation re-runs the battery with the splice not emitted.
func TestClosureSpliceKnobOffAblation(t *testing.T) {
	defer compiler.SetClosureSpliceForTest(false)()
	runTierStringCases(t, closureSpliceRows())
}

// TestClosureSpliceCensus is the census probe on closure_counter: the counter closure (the one
// FuncProto with exactly one upvalue) is never entered -- every call is its spliced body -- and with
// the splice ablated it is. It counts on the bytecode tier, where FuncEntryHook sees every activation.
func TestClosureSpliceCensus(t *testing.T) {
	src := `(function(){ function mk(){ var c=0; return function(){ c=c+1; return c; }; } var f=mk(); var s=0; for(var i=0;i<1000;i=i+1){ s=s+f(); } return s; })()`
	entries := func() (int, string) {
		p := compileProgram(t, src)
		inner := -1
		for i, fn := range p.Funcs {
			if fn.Name == "" && len(fn.Upvalues) == 1 {
				inner = i
			}
		}
		if inner < 0 {
			t.Fatal("no counter closure in the artifact")
		}
		n := 0
		FuncEntryHook = func(_, idx uint32, _ bool) {
			if int(idx) == inner {
				n++
			}
		}
		defer func() { FuncEntryHook = nil }()
		v := New(mem.New(1<<24, 1<<18))
		if err := v.LoadProgram(p); err != nil {
			t.Fatal(err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		r, err := v.Run()
		if err != nil {
			t.Fatal(err)
		}
		return n, v.ToString(r)
	}
	if n, got := entries(); got != "500500" || n != 0 {
		t.Fatalf("on: got %s with %d entries of the closure, want 500500 with 0", got, n)
	}
	defer compiler.SetClosureSpliceForTest(false)()
	defer compiler.SetInlineForTest(false)() // the general inliner (inline.go) would take the call instead
	if n, got := entries(); got != "500500" || n == 0 {
		t.Fatalf("ablated: got %s with %d entries, want 500500 with at least one", got, n)
	}
}
