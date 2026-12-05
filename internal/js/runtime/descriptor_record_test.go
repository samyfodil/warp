//go:build amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// CreateDataProperty, the Annex-B accessor definers, OrdinarySet's proxy-receiver path and
// Array.fromAsync all define a property from a descriptor the spec treats as a RECORD, so an inherited
// "get"/"set" on Object.prototype must not leak in through HasProperty:
//   - with Object.prototype.get or .set defined, a plain {[k]: 1} must not throw "cannot specify both
//     accessors and a value" (node: 1), and a 9-key literal must agree across tiers.
//   - __defineGetter__ with Object.prototype.set defined must not install the inherited function as
//     the property's SETTER too (node: undefined).
//
// Every expected value below was taken from node. The CONTROL rows pin the other side of the line:
// Object.defineProperty and Reflect.defineProperty take a descriptor OBJECT from the user, and there
// inheriting "get" IS spec behaviour -- a fix that bypassed ToPropertyDescriptor everywhere would
// break them, and they would still pass the pollution rows.
func TestDescriptorRecordIgnoresPrototypePollution(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"literal 9 keys + get", `(function(){ Object.prototype.get=function(){}; try { var o={a:1,b:2,c:3,d:4,e:5,f:6,g:7,h:8,i:9}; return Object.keys(o).length; } finally { delete Object.prototype.get; } })()`, "9"},
		{"literal 2 keys + get", `(function(){ Object.prototype.get=function(){}; try { var o={a:1,b:2}; return o.a+o.b; } finally { delete Object.prototype.get; } })()`, "3"},
		{"computed key + set", `(function(){ Object.prototype.set=function(){}; try { var k="x"; var o={[k]:1}; return o.x; } finally { delete Object.prototype.set; } })()`, "1"},
		{"computed key + get", `(function(){ Object.prototype.get=function(){}; try { var k="x"; var o={[k]:7}; return o.x; } finally { delete Object.prototype.get; } })()`, "7"},
		{"object spread + get", `(function(){ Object.prototype.get=function(){}; try { var o={...{a:1,b:2}}; return o.a+o.b; } finally { delete Object.prototype.get; } })()`, "3"},
		{"class field + get", `(function(){ Object.prototype.get=function(){}; try { class C { x = 5; } return new C().x; } finally { delete Object.prototype.get; } })()`, "5"},
		{"JSON.parse + get", `(function(){ Object.prototype.get=function(){}; try { return JSON.parse('{"a":1,"b":2}').b; } finally { delete Object.prototype.get; } })()`, "2"},
		{"Array.from + get", `(function(){ Object.prototype.get=function(){}; try { return Array.from([1,2,3]).length; } finally { delete Object.prototype.get; } })()`, "3"},
		{"slice + get", `(function(){ Object.prototype.get=function(){}; try { return [1,2,3].slice(1)[1]; } finally { delete Object.prototype.get; } })()`, "3"},
		{"map + get", `(function(){ Object.prototype.get=function(){}; try { return [1,2,3].map(function(x){return x*2;})[2]; } finally { delete Object.prototype.get; } })()`, "6"},
		{"Object.fromEntries + get", `(function(){ Object.prototype.get=function(){}; try { return Object.fromEntries([["a",4]]).a; } finally { delete Object.prototype.get; } })()`, "4"},
		{"__defineGetter__ + set", `(function(){ Object.prototype.set=function(){}; try { var o={}; o.__defineGetter__("q", function(){return 3;}); return o.q; } finally { delete Object.prototype.set; } })()`, "3"},
		{"__defineSetter__ + get", `(function(){ Object.prototype.get=function(){}; try { var o={}, v=0; o.__defineSetter__("q", function(x){v=x;}); o.q=9; return v; } finally { delete Object.prototype.get; } })()`, "9"},
		{"proxy no-trap + get", `(function(){ Object.prototype.get=function(){}; try { var p=new Proxy({},{}); var o={}; var r=Object.assign(p,{a:5}); return p.a; } finally { delete Object.prototype.get; } })()`, "undefined"},
		{"proxy literal-spread + get", `(function(){ Object.prototype.get=function(){}; try { var t={}; var p=new Proxy(t,{}); var o=Object.fromEntries([["z",6]]); return o.z; } finally { delete Object.prototype.get; } })()`, "6"},
		{"CONTROL defineProperty + get", `(function(){ Object.prototype.get=function(){}; try { var o={}; Object.defineProperty(o,"a",{value:5}); return o.a; } catch(e){ return "threw"; } finally { delete Object.prototype.get; } })()`, "threw"},
		{"CONTROL Reflect.defineProperty + get", `(function(){ Object.prototype.get=function(){}; try { var o={}; return Reflect.defineProperty(o,"a",{value:5}) ? o.a : "false"; } catch(e){ return "threw"; } finally { delete Object.prototype.get; } })()`, "threw"},
		{"CONTROL no pollution", `(function(){ var k="x"; var o={[k]:1,a:2,b:3,c:4,d:5,e:6,f:7,g:8,h:9}; return Object.keys(o).length; })()`, "9"},
		{"__defineGetter__ must not grow a setter", `(function(){ Object.prototype.set=function(){}; try { var o={}; o.__defineGetter__("q", function(){return 3;}); return typeof Object.getOwnPropertyDescriptor(o,"q").set; } finally { delete Object.prototype.set; } })()`, "undefined"},
		{"__defineSetter__ must not grow a getter", `(function(){ Object.prototype.get=function(){}; try { var o={}; o.__defineSetter__("q", function(x){}); return typeof Object.getOwnPropertyDescriptor(o,"q").get; } finally { delete Object.prototype.get; } })()`, "undefined"},
		{"__defineGetter__ with inherited enumerable:false", `(function(){ Object.prototype.enumerable=false; try { var o={}; o.__defineGetter__("q", function(){return 3;}); return Object.getOwnPropertyDescriptor(o,"q").enumerable; } finally { delete Object.prototype.enumerable; } })()`, "true"},
		{"literal with inherited writable:false", `(function(){ Object.prototype.writable=false; try { var o={a:1}; o.a=2; return o.a; } finally { delete Object.prototype.writable; } })()`, "2"},
		{"literal with inherited value setter", `(function(){ var hit=0; Object.defineProperty(Object.prototype,"value",{set:function(v){hit++;},configurable:true}); try { var k="x"; var o={[k]:1}; return o.x*10+hit; } finally { delete Object.prototype.value; } })()`, "10"},
	})
}

// Array.fromAsync resolves on the microtask queue, which Run drains; read the result back off a global.
func TestFromAsyncIgnoresPrototypePollution(t *testing.T) {
	const src = `
		var out = "pending";
		Object.prototype.get = function(){};
		Array.fromAsync([1, 2, 3]).then(
			function (a) { out = a.length + ":" + a[1]; },
			function (e) { out = "REJECT " + e; });
		0`
	p := compileProgram(t, src)
	for _, opts := range [][]Option{nil, {WithNative()}} {
		v := New(mem.New(1<<22, 1<<16), opts...)
		if err := v.LoadProgram(p); err != nil {
			t.Fatal(err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		if _, err := v.Run(); err != nil {
			t.Fatalf("tier %d run: %v", len(opts), err)
		}
		got, err := v.GetProperty(v.GlobalThis(), "out")
		if err != nil {
			t.Fatal(err)
		}
		s := v.ToString(got)
		v.Close()
		if s != "3:2" { // node: 3:2
			t.Fatalf("Array.fromAsync with Object.prototype.get defined = %q, want %q (opts=%d)", s, "3:2", len(opts))
		}
	}
}
