package runtime

// Tier battery for the compiler's register-copy elision: operands read from a local's own register,
// results written straight into the local, a member call's function read off the receiver. Each row
// compares the native tier against the bytecode oracle and node; the rows aim at the orders and joins
// that elision must not change.

import "testing"

func TestMovElisionTiers(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"decl_cond_join", `(function(){ var r=''; for(var i=0;i<4;i++){ let x = i&1 ? 'a' : 'b'; r+=x } return r })()`, "baba"},
		{"decl_logical_join", `(function(){ var r=''; var xs=[0,'',null,'v']; for(var i=0;i<4;i++){ let y = xs[i] || 'd'; let z = xs[i] && 'e'; r+=y+z+',' } return r })()`, "d0,d,dnull,ve,"},
		{"assign_cond_join", `(function(){ var x=0, s=0; for(var i=0;i<6;i++){ x = i%3 ? i : -i; s+=x } return s })()`, "9"},
		{"assign_throws_keeps", `(function(){ var x=1; var o={}; try { x = o.missing.k } catch(e) {} return x })()`, "1"},
		{"getter_throws_keeps", `(function(){ var v=0; var o={get k(){ throw 1 }}; try { v = o.k } catch(e) {} return v })()`, "0"},
		{"self_add", `(function(){ var x=1; for(var i=0;i<5;i++){ x = x + i } return x })()`, "11"},
		{"chain_assign", `(function(){ var a, b; var c=7; a = b = c; let d = a = 3; return a+':'+b+':'+d })()`, "3:7:3"},
		{"member_self_store", `(function(){ var o={}; o.k = o; return o.k === o })()`, "true"},
		{"index_locals", `(function(){ var a=[]; for(var i=0;i<4;i++){ a[i] = i } return a.join() })()`, "0,1,2,3"},
		{"index_value_moves_key", `(function(){ var a=[]; var i=0; a[i] = i++; a[i] = i++; return a.join()+':'+i })()`, "0,1:2"},
		{"store_obj_before_value", `(function(){ var o={}, p={}; o.k = (o = p, 5); return Object.keys(p).length+':'+(o===p) })()`, "0:true"},
		{"read_obj_before_key", `(function(){ var o={a:1}, p={a:2}; return o[(o = p, 'a')] })()`, "1"},
		{"read_key_local", `(function(){ var o={a:1,b:2}; var k='a'; var s=0; for(var i=0;i<4;i++){ s+=o[k]; k = k==='a' ? 'b' : 'a' } return s })()`, "6"},
		{"assign_value_result", `(function(){ var o={}; var x=4; var r = (o.k = x); var q = (o[1] = r + 1); return r+':'+q+':'+o.k+':'+o[1] })()`, "4:5:4:5"},
		{"switch_disc_case_writes", `(function(){ var x=1, r=''; switch (x) { case (x = 2, 2): r='two'; break; case 1: r='one'; break } return r+x })()`, "one2"},
		{"switch_disc_local", `(function(){ var r=''; for(var x=0;x<4;x++){ switch (x) { case 0: r+='z'; break; case 2: r+='t'; default: r+='d' } } return r })()`, "zdtdd"},
		{"return_through_finally", `(function(){ function f(){ let x = 1; try { return x } finally { x = 2 } } return f() })()`, "1"},
		{"return_local_lexical", `(function(){ function f(n){ const y = n * 2; return y } return f(21) })()`, "42"},
		{"unary_locals", `(function(){ var x=5, s='7', z=0; return (-x)+','+(+s)+','+(~x)+','+(!z)+','+(!x) })()`, "-5,7,-6,true,false"},
		{"if_not", `(function(){ var r=''; var xs=[0,1,'',null,'a',undefined,{},NaN]; for(var i=0;i<xs.length;i++){ var v=xs[i]; if(!v) r+='f'; else r+='t' } return r })()`, "ftfftftf"},
		{"if_not_expr", `(function(){ var n=0; for(var i=0;i<5;i++){ if(!(i&1)) n++ } return n })()`, "3"},
		{"while_local", `(function(){ var k=3, s=0; while (k) { s+=k; k-- } return s })()`, "6"},
		{"method_this", `(function(){ var o={v:3, m(){ return this.v }}; var k='m'; return o.m()+o[k]()+(o?.m)() })()`, "9"},
		{"method_getter_receiver", `(function(){ var seen; var o={get m(){ seen=this; return function(){ return this===o } }}; return o.m()+':'+(seen===o) })()`, "true:true"},
		{"tagged_member", `(function(){ var o={t(s, v){ return this===o ? s[0]+v : 'bad' }}; return o.t` + "`a${1}`" + ` })()`, "a1"},
		{"private_method", `(function(){ class C { #m(){ return this.v } constructor(){ this.v=8 } run(){ return this.#m() } } return new C().run() })()`, "8"},
		{"string_split_regexp", `(function(){ var s='a,b;c'; return s.split(/[,;]/).length })()`, "3"},
		{"for_let_closures", `(function(){ var fs=[]; for(let i=0;i<3;i++){ let j = i*10; fs.push(function(){ return j }) } return fs[0]()+fs[1]()+fs[2]() })()`, "30"},
		{"seq_assign", `(function(){ var o={}, a, b; (a = 1, o.x = a, b = o.x + 1); return a+':'+o.x+':'+b })()`, "1:1:2"},
		{"seq_value", `(function(){ var a=1; var r = (a = 2, a + 3); return r+':'+a })()`, "5:2"},
		{"seq_stmt", `(function(){ var s=0, o={}; for(var i=0;i<3;i++) s += i, o['k'+i] = s; return JSON.stringify(o) })()`, "{\"k0\":0,\"k1\":1,\"k2\":3}"},
		{"ternary_not", `(function(){ var r=''; for (var v of [0, 1, '', 'x']) r += !v ? 'n' : 'y'; return r })()`, "nyny"},
		{"ternary_cmp", `(function(){ var r=''; for (var i=0;i<4;i++) r += i < 2 ? 'a' : 'b'; return r })()`, "aabb"},
		{"typeof_local", `(function(){ var x = 'a', y = 1, z; return (typeof x === 'string')+','+(typeof y === 'string')+','+(typeof z === 'undefined')+','+(typeof q === 'undefined') })()`, "true,false,true,true"},
		{"typeof_tdz", `(function(){ try { typeof t === 'number'; let t = 1; return 'no' } catch (e) { return e.constructor.name } })()`, "ReferenceError"},
		{"nullish_local", `(function(){ var r=''; for (var v of [null, undefined, 0, '']) r += (v == null) + ','; return r })()`, "true,true,false,false,"},
		{"obj_lit_locals", `(function(){ var a=1, b='x'; var o = {a, b, c: a}; a = 2; return JSON.stringify(o)+a })()`, "{\"a\":1,\"b\":\"x\",\"c\":1}2"},
		{"destructure_leaves", `(function(){ var o={a:1, b:2, n:{x:3}}; var s=0; for(var i=0;i<3;i++){ const {a, b: c, d = 5, n: {x}} = o; s += a+c+d+x } let p, q; ({p, q = p} = {p: 7}); return s+':'+p+':'+q })()`, "33:7:7"},
		{"destructure_getter_throws", `(function(){ var a=1; var o={get a(){ throw 2 }}; try { ({a} = o) } catch(e) {} return a })()`, "1"},
		{"tdz_read", `(function(){ try { let a = b; let b = 1; return 'no' } catch(e) { return e.constructor.name } })()`, "ReferenceError"},
	})
}
