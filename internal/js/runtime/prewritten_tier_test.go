package runtime

// Tier battery for the prologue's undefined loads the compiler drops for a var its body's leading
// statements write before any read (prewrittenVars): every row reads a var the scan must keep
// undefined, or one it drops, on the paths that could see the difference.

import "testing"

func TestPrewrittenVarTiers(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"forward_read", `(function(){ function f(){ var a = b; var b = 1; return String(a)+b } return f()+f() })()`, "undefined1undefined1"},
		{"self_init", `(function(){ function f(){ var a = a; return String(a) } return f() })()`, "undefined"},
		{"leading_writes", `(function(){ function f(o){ var a = o.x, b = a + 1; var c; c = b * 2, a = c; return a+':'+b+':'+String(c) } return f({x:1})+','+f({x:2}) })()`, "4:2:4,6:3:6"},
		{"bare_then_read", `(function(){ function f(n){ var a, b = n; if (n > 1) a = 7; return String(a)+b } return f(1)+','+f(2)+','+f(1) })()`, "undefined1,72,undefined1"},
		{"branch_write", `(function(){ function f(n){ if (n) { var a = 1 } var b = 2; return String(a)+b } return f(0)+','+f(1)+','+f(0) })()`, "undefined2,12,undefined2"},
		{"loop_write", `(function(){ function f(n){ var s=''; for (var i=0;i<n;i++) { s += String(x); var x = i } return s } return f(3)+','+f(2) })()`, "undefined01,undefined0"},
		{"closure_reads", `(function(){ function f(){ var g = function(){ return String(a) }; var r = g(); var a = 1; return r+g() } return f() })()`, "undefined1"},
		{"decl_reads", `(function(){ function f(){ var r = h(); var a = 2; function h(){ return String(a) } return r+h() } return f()+f() })()`, "undefined2undefined2"},
		{"arrow_reads", `(function(){ function f(){ var r = (() => String(a))(); var a = 3; return r } return f() })()`, "undefined"},
		{"compound", `(function(){ function f(){ var a; a += 1; var b = 0; b += 2; return String(a)+b } return f() })()`, "NaN2"},
		{"throw_early", `(function(){ function f(o){ var a = o.k.j; var b = 1; return a+b } var r=''; try { f({}) } catch(e) { r = e.constructor.name } return r+f({k:{j:1}}) })()`, "TypeError2"},
		{"many_vars", `(function(){ function f(n){ var a=n, b=a+1, c=b+1, d=c+1, e=d+1, g=e+1, h=g+1, i=h+1, j=i+1; var k; return a+b+c+d+e+g+h+i+j+String(k) } return f(1)+','+f(2) })()`, "45undefined,54undefined"},
		{"sloppy_this", `(function(){ function f(){ var t = this; var u = t === undefined; return typeof t+u } return f() })()`, "objectfalse"},
		{"strict_this", `(function(){ 'use strict'; function f(){ var t = this; var u = t === undefined; return typeof t+u } return f() })()`, "undefinedtrue"},
		{"arguments", `(function(){ function f(a){ var b = arguments.length; var c = arguments[1]; return b+':'+String(c) } return f(1)+','+f(1,2) })()`, "1:undefined,2:2"},
		{"recursive", `(function(){ function f(n){ var m = n - 1; var r = m > 0 ? f(m) : 0; return r + n } return f(5) })()`, "15"},
		{"eval_reads", `(function(){ function f(){ var r = eval('typeof a'); var a = 1; return r } return f() })()`, "undefined"},
		{"generator", `(function(){ function* g(){ var a = b; var b = 1; yield String(a); yield b } return [...g()].join() })()`, "undefined,1"},
		{"for_head", `(function(){ function f(n){ for (var i = 0, j = n; i < j; i++) {} var k = i + j; return k } return f(3)+','+f(1) })()`, "6,2"},
		{"for_head_forward", `(function(){ function f(){ for (var i = String(j); false;) {} var j = 1; return i + j } return f() })()`, "undefined1"},
		{"for_body_forward", `(function(){ function f(){ var r = ''; for (var i = 0; i < 2; i++) { r += String(z) } var z = 1; return r + z } return f() })()`, "undefinedundefined1"},
		{"retired_only", `(function(){ function f(o){ var a, b = o; if (b) a = b.x; var c = a; var d = c; return String(d)+b } return f(0)+','+f({x:5})+','+f(0) })()`, "undefined0,5[object Object],undefined0"},
		{"block_fn", `(function(){ function f(o){ var r = typeof a; { function a(){} } var c = typeof a; return r+c } return f() })()`, "undefinedfunction"},
		{"class_heritage", `(function(){ function f(){ var r; try { class C extends b {} } catch (e) { r = e.constructor.name } var b = Object; var c = b; return r + (c === Object) } return f() })()`, "TypeErrortrue"},
		{"async_ok", `(function(){ var out; async function f(){ var a = b; var b = 1; return String(a)+b } f().then(v => out = v); return 'ok' })()`, "ok"},
	})
}
