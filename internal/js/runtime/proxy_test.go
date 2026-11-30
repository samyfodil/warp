package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// TestProxy covers the basic traps (get/set/has/deleteProperty), trap-absent target forwarding,
// Proxy.revocable, and the core invariants. Each case evaluates to 1 on success.
func TestProxy(t *testing.T) {
	cases := []struct {
		name string
		src  string
	}{
		// get trap
		{"get trap", `var p=new Proxy({}, {get:function(t,k){ return "X:"+k; }}); p.foo === "X:foo" ? 1 : 0`},
		{"get computed", `var p=new Proxy({}, {get:function(t,k){ return k==="a"?42:0; }}); p["a"] === 42 ? 1 : 0`},
		{"get forwards no trap", `var p=new Proxy({z:9}, {}); p.z === 9 ? 1 : 0`},
		{"get forwards array", `var p=new Proxy([10,20,30], {}); p[1] === 20 && p.length === 3 ? 1 : 0`},
		{"get receiver is proxy", `var p; var ok=0; p=new Proxy({}, {get:function(t,k,r){ ok=(r===p); return 1; }}); p.x; ok ? 1 : 0`},
		{"get target+key args", `var p=new Proxy({m:5}, {get:function(t,k){ return t.m + k.length; }}); p.abc === 8 ? 1 : 0`},
		// set trap
		{"set trap", `var log=0; var p=new Proxy({}, {set:function(t,k,v){ log=v; return true; }}); p.x=7; log===7 ? 1 : 0`},
		{"set forwards no trap", `var o={}; var p=new Proxy(o, {}); p.x=3; o.x===3 ? 1 : 0`},
		{"set false sloppy noop", `var p=new Proxy({}, {set:function(){ return false; }}); p.x=1; 1`},
		// has trap
		{"has trap", `var p=new Proxy({}, {has:function(t,k){ return k==="yes"; }}); ("yes" in p) && !("no" in p) ? 1 : 0`},
		{"has forwards no trap", `var p=new Proxy({a:1}, {}); ("a" in p) && !("b" in p) ? 1 : 0`},
		// delete trap
		{"delete trap", `var hit=""; var p=new Proxy({}, {deleteProperty:function(t,k){ hit=k; return true; }}); delete p.gone; hit==="gone" ? 1 : 0`},
		{"delete forwards no trap", `var o={a:1}; var p=new Proxy(o, {}); delete p.a; ("a" in o) ? 0 : 1`},
		// revocable
		{"revocable proxy works", `var r=Proxy.revocable({v:1}, {}); r.proxy.v === 1 ? 1 : 0`},
		{"revoked throws", `var r=Proxy.revocable({}, {}); r.revoke(); var t=0; try{ r.proxy.x; }catch(e){ t = e instanceof TypeError?1:0; } t`},
		{"revoke returns undefined", `var r=Proxy.revocable({}, {}); r.revoke() === undefined ? 1 : 0`},
		// invariants
		{"get invariant non-config non-writable", `var o={}; Object.defineProperty(o,"x",{value:1,writable:false,configurable:false}); var p=new Proxy(o,{get:function(){ return 2; }}); var t=0; try{ p.x; }catch(e){ t=e instanceof TypeError?1:0; } t`},
		{"get invariant satisfied", `var o={}; Object.defineProperty(o,"x",{value:1,writable:false,configurable:false}); var p=new Proxy(o,{get:function(){ return 1; }}); p.x === 1 ? 1 : 0`},
		{"has invariant non-configurable", `var o={}; Object.defineProperty(o,"x",{value:1,configurable:false}); var p=new Proxy(o,{has:function(){ return false; }}); var t=0; try{ "x" in p; }catch(e){ t=e instanceof TypeError?1:0; } t`},
		{"delete invariant non-configurable", `var o={}; Object.defineProperty(o,"x",{value:1,configurable:false}); var p=new Proxy(o,{deleteProperty:function(){ return true; }}); var t=0; try{ delete p.x; }catch(e){ t=e instanceof TypeError?1:0; } t`},
		// constructor validation
		{"non-object target throws", `var t=0; try{ new Proxy(1, {}); }catch(e){ t=e instanceof TypeError?1:0; } t`},
		{"trap not a function throws", `var p=new Proxy({}, {get:5}); var t=0; try{ p.x; }catch(e){ t=e instanceof TypeError?1:0; } t`},
		// metadata
		{"Proxy.length", `Proxy.length === 2 ? 1 : 0`},
		{"Proxy no prototype", `Proxy.prototype === undefined ? 1 : 0`},
		{"typeof non-callable proxy", `typeof new Proxy({}, {}) === "object" ? 1 : 0`},

		// ── ownKeys / getOwnPropertyDescriptor / defineProperty ──
		{"ownKeys trap", `var p=new Proxy({}, {ownKeys:function(){ return ["a","b"]; }, getOwnPropertyDescriptor:function(){ return {enumerable:true,configurable:true}; }}); Object.keys(p).join(",") === "a,b" ? 1 : 0`},
		{"getOwnPropertyNames trap", `var p=new Proxy({}, {ownKeys:function(){ return ["x","y"]; }, getOwnPropertyDescriptor:function(){ return {configurable:true}; }}); Object.getOwnPropertyNames(p).join(",")==="x,y" ? 1 : 0`},
		{"ownKeys forwards", `var p=new Proxy({a:1,b:2}, {}); Object.keys(p).join(",")==="a,b" ? 1 : 0`},
		{"ownKeys dup throws", `var p=new Proxy({}, {ownKeys:function(){ return ["a","a"]; }}); var t=0; try{ Object.keys(p); }catch(e){ t=e instanceof TypeError?1:0; } t`},
		{"ownKeys non-string throws", `var p=new Proxy({}, {ownKeys:function(){ return [1]; }}); var t=0; try{ Object.keys(p); }catch(e){ t=e instanceof TypeError?1:0; } t`},
		{"getOwnPropertyDescriptor trap", `var p=new Proxy({}, {getOwnPropertyDescriptor:function(t,k){ return {value:k+"!",configurable:true,enumerable:true,writable:true}; }}); Object.getOwnPropertyDescriptor(p,"z").value === "z!" ? 1 : 0`},
		{"getOwnPropertyDescriptor forwards", `var p=new Proxy({m:5}, {}); Object.getOwnPropertyDescriptor(p,"m").value === 5 ? 1 : 0`},
		{"gopd undefined for nonconfig throws", `var o={}; Object.defineProperty(o,"x",{value:1,configurable:false}); var p=new Proxy(o,{getOwnPropertyDescriptor:function(){ return undefined; }}); var t=0; try{ Object.getOwnPropertyDescriptor(p,"x"); }catch(e){ t=e instanceof TypeError?1:0; } t`},
		{"defineProperty trap", `var hit=0; var p=new Proxy({}, {defineProperty:function(t,k,d){ hit=d.value; return true; }}); Object.defineProperty(p,"x",{value:42}); hit===42 ? 1 : 0`},
		{"defineProperty forwards", `var o={}; var p=new Proxy(o, {}); Object.defineProperty(p,"x",{value:7,enumerable:true,configurable:true,writable:true}); o.x===7 ? 1 : 0`},
		{"defineProperty false throws", `var p=new Proxy({}, {defineProperty:function(){ return false; }}); var t=0; try{ Object.defineProperty(p,"x",{value:1}); }catch(e){ t=e instanceof TypeError?1:0; } t`},
		{"Reflect.ownKeys trap", `var p=new Proxy({}, {ownKeys:function(){ return ["k"]; }, getOwnPropertyDescriptor:function(){ return {configurable:true}; }}); Reflect.ownKeys(p).join(",")==="k" ? 1 : 0`},
		{"propertyIsEnumerable trap", `var p=new Proxy({}, {getOwnPropertyDescriptor:function(){ return {enumerable:true,configurable:true}; }}); p.propertyIsEnumerable("z")===true ? 1 : 0`},
		{"for-in over proxy", `var p=new Proxy({}, {ownKeys:function(){ return ["a","b"]; }, getOwnPropertyDescriptor:function(t,k){ return {enumerable:k!=="b",configurable:true}; }}); var s=""; for(var k in p) s+=k; s==="a" ? 1 : 0`},
		{"JSON.stringify proxy", `var p=new Proxy({}, {ownKeys:function(){ return ["a"]; }, getOwnPropertyDescriptor:function(){ return {enumerable:true,configurable:true}; }, get:function(){ return 9; }}); JSON.stringify(p)==='{"a":9}' ? 1 : 0`},

		// ── getPrototypeOf / setPrototypeOf / isExtensible / preventExtensions ──
		{"getPrototypeOf trap", `var proto={}; var p=new Proxy({}, {getPrototypeOf:function(){ return proto; }}); Object.getPrototypeOf(p) === proto ? 1 : 0`},
		{"getPrototypeOf forwards", `var proto={}; var o=Object.create(proto); var p=new Proxy(o, {}); Object.getPrototypeOf(p) === proto ? 1 : 0`},
		{"getPrototypeOf null", `var p=new Proxy(Object.create(null), {getPrototypeOf:function(){ return null; }}); Object.getPrototypeOf(p) === null ? 1 : 0`},
		{"getPrototypeOf bad return throws", `var p=new Proxy({}, {getPrototypeOf:function(){ return 5; }}); var t=0; try{ Object.getPrototypeOf(p); }catch(e){ t=e instanceof TypeError?1:0; } t`},
		{"setPrototypeOf trap", `var seen=0; var p=new Proxy({}, {setPrototypeOf:function(t,proto){ seen=1; return true; }}); Object.setPrototypeOf(p, {}); seen ? 1 : 0`},
		{"setPrototypeOf forwards", `var proto={}; var o={}; var p=new Proxy(o, {}); Object.setPrototypeOf(p, proto); Object.getPrototypeOf(o) === proto ? 1 : 0`},
		{"Reflect.setPrototypeOf false", `var p=new Proxy({}, {setPrototypeOf:function(){ return false; }}); Reflect.setPrototypeOf(p, {}) === false ? 1 : 0`},
		{"isExtensible trap", `var o={}; Object.preventExtensions(o); var p=new Proxy(o, {isExtensible:function(){ return false; }}); Object.isExtensible(p) === false ? 1 : 0`},
		{"isExtensible forwards", `var p=new Proxy({}, {}); Object.isExtensible(p) === true ? 1 : 0`},
		{"isExtensible lie throws", `var p=new Proxy({}, {isExtensible:function(){ return false; }}); var t=0; try{ Object.isExtensible(p); }catch(e){ t=e instanceof TypeError?1:0; } t`},
		{"preventExtensions trap", `var o={}; var hit=0; var p=new Proxy(o, {preventExtensions:function(t){ hit=1; Object.preventExtensions(t); return true; }}); Object.preventExtensions(p); hit && !Object.isExtensible(o) ? 1 : 0`},
		{"preventExtensions lie throws", `var p=new Proxy({}, {preventExtensions:function(){ return true; }}); var t=0; try{ Object.preventExtensions(p); }catch(e){ t=e instanceof TypeError?1:0; } t`},
		{"Reflect.isExtensible trap", `var p=new Proxy({}, {isExtensible:function(){ return true; }}); Reflect.isExtensible(p) === true ? 1 : 0`},

		// ── apply / construct (callable proxies) ──
		{"typeof callable proxy", `typeof new Proxy(function(){}, {}) === "function" ? 1 : 0`},
		{"typeof non-callable proxy stays object", `typeof new Proxy({}, {}) === "object" ? 1 : 0`},
		{"apply trap", `var p=new Proxy(function(){}, {apply:function(t,thisArg,args){ return args[0]+args[1]; }}); p(3,4) === 7 ? 1 : 0`},
		{"apply forwards", `var p=new Proxy(function(a,b){ return a*b; }, {}); p(5,6) === 30 ? 1 : 0`},
		{"apply this + args", `var p=new Proxy(function(){}, {apply:function(t,thisArg,args){ return thisArg.k + args.length; }}); p.call({k:10}, 1, 2, 3) === 13 ? 1 : 0`},
		{"apply via Reflect", `var p=new Proxy(function(){}, {apply:function(t,th,a){ return a[0]*10; }}); Reflect.apply(p, null, [4]) === 40 ? 1 : 0`},
		{"construct trap", `var p=new Proxy(function(){}, {construct:function(t,args){ return {v:args[0]}; }}); (new p(99)).v === 99 ? 1 : 0`},
		{"construct forwards", `function F(x){ this.x=x; } var p=new Proxy(F, {}); (new p(8)).x === 8 ? 1 : 0`},
		{"construct non-object throws", `var p=new Proxy(function(){}, {construct:function(){ return 5; }}); var t=0; try{ new p(); }catch(e){ t=e instanceof TypeError?1:0; } t`},
		{"construct newTarget", `var p; p=new Proxy(function(){}, {construct:function(t,args,nt){ return {same:nt===p}; }}); (new p()).same ? 1 : 0`},
		{"callable proxy is function-ish", `var p=new Proxy(function(){}, {}); (p instanceof Function) ? 1 : 0`},
		{"revoked callable throws", `var r=Proxy.revocable(function(){}, {}); r.revoke(); var t=0; try{ r.proxy(); }catch(e){ t=e instanceof TypeError?1:0; } t`},

		// ── ToPropertyDescriptor: descriptor-is-a-proxy + trap-gets-normalized-descriptor ──
		{"descriptor is a proxy", `var o={}; var d=new Proxy({}, {get:function(t,k){ return k==="value"?42:(k==="enumerable"||k==="configurable"||k==="writable"); }, has:function(t,k){ return ["value","enumerable","configurable","writable"].indexOf(k)>=0; }}); Object.defineProperty(o,"x",d); o.x===42 && Object.getOwnPropertyDescriptor(o,"x").enumerable ? 1 : 0`},
		{"descriptor getter fires on proxy target", `var got=0; var p=new Proxy({}, {defineProperty:function(t,k,d){ got=d.value; return true; }}); Object.defineProperty(p,"x",{ get value(){ return 77; }, configurable:true }); got===77 ? 1 : 0`},
		{"define trap gets normalized desc (extra keys stripped)", `var n=-1; var p=new Proxy({}, {defineProperty:function(t,k,d){ n=Object.keys(d).length; return true; }}); Object.defineProperty(p,"x",{value:1,enumerable:true,bogus:9}); n===2 ? 1 : 0`},
		{"define trap desc is plain object", `var proto=null; var p=new Proxy({}, {defineProperty:function(t,k,d){ proto=Object.getPrototypeOf(d); return true; }}); Object.defineProperty(p,"x",{value:1}); proto===Object.prototype ? 1 : 0`},
		{"ToPropertyDescriptor validates accessor+data", `var p=new Proxy({}, {defineProperty:function(){ return true; }}); var t=0; try{ Object.defineProperty(p,"x",{value:1,get:function(){}}); }catch(e){ t=e instanceof TypeError?1:0; } t`},

		// ── proxy on the prototype chain (nested target + ancestor) ──
		{"nested proxy get", `var p=new Proxy(new Proxy({x:5}, {}), {}); p.x === 5 ? 1 : 0`},
		{"nested proxy get array", `var p=new Proxy(new Proxy([1,2,3], {}), {}); p[1]===2 && p.length===3 ? 1 : 0`},
		{"nested proxy method lookup", `var f=function(){ return 1; }; var p=new Proxy(new Proxy(f, {}), {}); typeof p.call === "function" ? 1 : 0`},
		{"nested apply trap-null forwards", `var inner=new Proxy(function(a,b){ return a*b; }, {}); var outer=new Proxy(inner, {apply:null}); outer(3,4) === 12 ? 1 : 0`},
		{"nested apply via .call", `var inner=new Proxy(function(){ return this.k; }, {}); var outer=new Proxy(inner, {apply:null}); outer.call({k:42}) === 42 ? 1 : 0`},
		{"proxy as prototype get", `var pp=new Proxy({}, {get:function(t,k){ return k==="z"?9:0; }}); var o=Object.create(pp); o.z === 9 ? 1 : 0`},
		{"proxy as prototype has", `var pp=new Proxy({}, {has:function(t,k){ return k==="z"; }}); var o=Object.create(pp); ("z" in o) && !("q" in o) ? 1 : 0`},
		{"proxy as prototype set", `var hit=0; var pp=new Proxy({}, {set:function(t,k,v,r){ hit=v; return true; }}); var o=Object.create(pp); o.z=7; hit===7 && !o.hasOwnProperty("z") ? 1 : 0`},
		{"Reflect.has nested", `var p=new Proxy(new Proxy({a:1}, {}), {}); Reflect.has(p, "a") ? 1 : 0`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := mem.New(1<<20, 1<<16)
			v := loadVM(t, m, tc.src)
			if err := v.InstallBuiltins(); err != nil {
				t.Fatalf("InstallBuiltins: %v", err)
			}
			got, err := v.Run()
			if err != nil {
				t.Fatalf("run %q: %v", tc.src, err)
			}
			wantNumber(t, tc.src, got, 1)
		})
	}
}
