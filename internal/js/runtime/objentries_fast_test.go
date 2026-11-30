package runtime

import "testing"

// Object.entries/values take an own-entry fast path on an ordinary object; the rows cover index-like
// keys (ordered first), a getter that deletes a later key, a getter that hides one, non-enumerable and
// symbol keys, inherited keys, and the exotics that keep the general path (function, array, string).
// The `want` is what node v26.8.1 prints.
func TestObjectEntriesFastPath(t *testing.T) {
	src := `(function(){ var r=[];
var o={a:1,b:2,c:3,"2":"two","1":"one"}; r.push(JSON.stringify(Object.entries(o)), JSON.stringify(Object.values(o)));
var g={x:1, get y(){ delete this.z; return "Y"; }, z:3, w:4}; r.push(JSON.stringify(Object.entries(g)));
var h={}; Object.defineProperty(h,"hid",{value:1,enumerable:false}); h.v=2; r.push(JSON.stringify(Object.values(h)));
var p=Object.create({inh:1}); p.own=2; r.push(JSON.stringify(Object.entries(p)));
var s=Symbol("s"); var q={[s]:1, k:2}; r.push(JSON.stringify(Object.values(q)));
var f=function(){}; f.prop=5; r.push(JSON.stringify(Object.entries(f)));
r.push(JSON.stringify(Object.entries([7,8])), JSON.stringify(Object.values("hi")));
var t={get a(){ Object.defineProperty(this,"b",{enumerable:false}); return 1;}, b:2, c:3}; r.push(JSON.stringify(Object.entries(t)));
return r.join("|"); })()`
	want := `[["1","one"],["2","two"],["a",1],["b",2],["c",3]]|["one","two",1,2,3]|[["x",1],["y","Y"],["w",4]]|[2]|[["own",2]]|[2]|[["prop",5]]|[["0",7],["1",8]]|["h","i"]|[["a",1],["c",3]]`
	runTierStringCases(t, []tierStringCase{{"entries", src, want}})
}

// Object.keys of an ordinary object without index keys returns the entries' interned name cells; one
// with an index key, and the exotics, keep the general path.
func TestObjectKeysFastPath(t *testing.T) {
	src := `(function(){ var r=[]; var o={b:1,a:2}; r.push(Object.keys(o).join());
var i={x:1,"3":2,"1":3,y:4}; r.push(Object.keys(i).join());
var h={a:1}; Object.defineProperty(h,"n",{value:1,enumerable:false}); h[Symbol()]=2; h.c=3; r.push(Object.keys(h).join());
var d={a:1,b:2,c:3}; delete d.b; d.b=4; r.push(Object.keys(d).join());
var k=Object.keys({hello:1})[0]; r.push(k==="hello", typeof k, k.length);
var e={}; r.push(Object.keys(e).length);
r.push(Object.keys(function(){}).length, Object.keys([5,6]).join(), Object.keys("ab").join());
return r.join("|"); })()`
	runTierStringCases(t, []tierStringCase{{"keys", src, "b,a|1,3,x,y|a,c|a,c,b|true|string|5|0|0|0,1|0,1"}})
}
