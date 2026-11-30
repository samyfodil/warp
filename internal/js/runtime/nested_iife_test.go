package runtime

import "testing"

// A nested IIFE that is itself spliceable splices where it stands (compiler.spliceNestedIIFEs), to
// maxSpliceNestDepth; otherwise `(function(x){ return (function(y){ return y+1 })(x) })(i)` makes a real
// call per iteration. Every row is node's value on every tier: shadowing both ways, early returns, IIFEs in
// loop bodies and as arguments, depth past the cap, and the shapes that must stay real functions (an
// escaping closure, `this`, `arguments`).
func TestNestedIIFEsSpliceWhereTheyStand(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"N1 breadth", `(function(){ var s=0; for(var i=0;i<1000;i=i+1){ s=s+(function(x){ return (function(y){ return y+1; })(x); })(i); } return s })()`, "500500"},
		{"N2 shadow param", `(function(){ var x=10; return (function(x){ return (function(y){ return x+y })(1) })(5) })()`, "6"},
		{"N3 inner shadows outer var", `(function(){ return (function(){ var a=1; var r=(function(a){ return a*2 })(7); return a+r })() })()`, "15"},
		{"N4 early returns", `(function(){ return (function(v){ if (v>1) return (function(){ return 'big' })(); return (function(){ return 'small' })() })(3) })()`, "big"},
		{"N5 iife in loop body", `(function(){ return (function(){ var s=0; for (var i=0;i<5;i++) s += (function(k){ return k*k })(i); return s })() })()`, "30"},
		{"N6 iife as argument", `(function(){ return (function(a,b){ return a+b })((function(){ return 2 })(), (function(){ return 3 })()) })()`, "5"},
		{"N7 depth 3", `(function(){ return (function(){ return (function(){ return (function(){ return 42 })() })() })() })()`, "42"},
		{"N8 depth 5", `(function(){ return (function(){ return (function(){ return (function(){ return (function(){ return (function(){ return 5 })() })() })() })() })() })()`, "5"},
		{"N9 closure escapes", `(function(){ var fs=[]; (function(){ for (var i=0;i<2;i++) fs.push((function(k){ return function(){ return k } })(i)) })(); return fs[0]()+fs[1]() })()`, "1"},
		{"N10 this in inner", `(function(){ var o={v:1,m(){ return (function(){ return (function(){ return typeof this })() })() }}; return o.m() })()`, "object"},
		{"N11 arguments in inner", `(function(){ return (function(){ return (function(){ return arguments.length })(1,2) })() })()`, "2"},
		{"N12 var hoist in inner", `(function(){ return (function(){ return (function(){ z = 3; var z; return z })() })() })()`, "3"},
		{"N13 inner reads outer var", `(function(){ return (function(){ var q=4; return (function(){ return q+1 })() })() })()`, "5"},
		{"N14 inner writes outer var", `(function(){ return (function(){ var q=4; (function(){ q=9 })(); return q })() })()`, "9"},
		{"N15 recursion guard", `(function(){ var n=0; function f(){ return (function(x){ return x ? (function(){ n++; return f.length })() : 0 })(1) } f(); return n })()`, "1"},
	})
}

// The breadth shape compiles to <main> alone once every level splices.
func TestNestedIIFEChainLeavesNoFunctions(t *testing.T) {
	src := `(function(){ var s=0; for(var i=0;i<10;i=i+1){ s=s+(function(x){ return (function(y){ return y+1; })(x); })(i); } return s; })()`
	if n := len(compileProgram(t, src).Funcs); n != 1 {
		t.Fatalf("%d functions compiled, want 1", n)
	}
}
