package runtime

import "testing"

// Object.values/entries, Array.prototype.sort and JSON.parse collect on vm.valStack; the rows nest a
// second user of the stack inside the first (a comparator that sorts, a getter that lists keys,
// nested arrays). Every `want` is what node v26.8.1 prints.
func TestValStackNesting(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"sort_in_comparator", `(function(){ var calls=0; var a=[5,3,8,1,9,2,7,4,6,0]; a.sort(function(x,y){ calls++; var b=[x,y,3,1,2]; b.sort(function(p,q){return q-p;}); return x-y+b[4]-b[4]; }); return a.join()+"|"+(calls>0); })()`, "0,1,2,3,4,5,6,7,8,9|true"},
		{"values_in_getter", `(function(){ var inner={p:1,q:2,r:3}; var o={a:1, get b(){ return Object.values(inner).join("")+Object.entries(inner).length; }, c:3}; var e=Object.entries(o); delete inner.q; return JSON.stringify(e)+"|"+JSON.stringify(Object.values(o)); })()`, `[["a",1],["b","1233"],["c",3]]|[1,"132",3]`},
		{"json_nested_arrays", `(function(){ var s=JSON.stringify([[1,[2,[3,[4,[5,6],7],8],9],10],[11,[12]],[],[[[]]],13]); var v=JSON.parse(s); return JSON.stringify(v)===s; })()`, "true"},
		{"entries_snapshot", `(function(){ var s=Symbol("s"); var o={b:1, 2:"two", a:2, 0:"zero"}; o[s]=3; var r1=JSON.stringify(Object.entries(o)); var p={x:1, get y(){ delete this.z; Object.defineProperty(this,"w",{enumerable:true}); this.v=9; return 2; }, z:3}; Object.defineProperty(p,"w",{value:4,enumerable:false,configurable:true}); return r1+"|"+JSON.stringify(Object.entries(p))+"|"+JSON.stringify(Object.values({q:1,[s]:2})); })()`,
			`[["0","zero"],["2","two"],["b",1],["a",2]]|[["x",1],["y",2],["w",4]]|[1]`},
		{"sort_holes", `(function(){ var a=[3,1,2,,5]; a.sort(); return a.length+":"+a.join()+":"+(4 in a); })()`, "5:1,2,3,5,:false"},
	})
}

// JSON.parse returns an escape-free string as a span of its (in-place) source and builds the rest.
// Every `want` is what node v26.8.1 prints.
func TestJSONParseStringSpans(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"mixed", `(function(){ var s=String.raw` + "`" + `{"plain":"abc","esc":"a\"b\\c\n","u":"\u00e9\ud83d\ude00x","":"","k\u0041":"v","lone":"\ud800z","arr":["x","y\t","é"]}` + "`" + `; var o=JSON.parse(s); var r=JSON.parse(s,function(k,v){ return typeof v==="string"? v.length : v; }); return JSON.stringify(o)+"|"+JSON.stringify(r)+"|"+Object.keys(o).join(","); })()`,
			`{"plain":"abc","esc":"a\"b\\c\n","u":"é😀x","":"","kA":"v","lone":"\ud800z","arr":["x","y\t","é"]}|{"plain":3,"esc":6,"u":4,"":0,"kA":1,"lone":2,"arr":[1,2,1]}|plain,esc,u,,kA,lone,arr`},
		{"control", `(function(){ try{ JSON.parse('"ab\u0001c"'); return "parsed"; }catch(e){ return e.name; } })()`, "SyntaxError"},
	})
}

// JSON.stringify's key lists stack per nesting level in the pooled stringifier; a toJSON runs a
// nested stringify in between. The `want` is what node v26.8.1 prints.
func TestJSONStringifyKeyStack(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"nested", `(function(){ var o={a:{b:{c:1,d:[{e:2,f:{g:3}}]},h:4},i:{toJSON:function(){ return JSON.stringify({x:{y:1},2:"z",1:"w"}); }},3:"n",j:{5:1,k:2,0:3}}; return JSON.stringify(o)+"|"+JSON.stringify(o,null,1).length; })()`,
			`{"3":"n","a":{"b":{"c":1,"d":[{"e":2,"f":{"g":3}}]},"h":4},"i":"{\"1\":\"w\",\"2\":\"z\",\"x\":{\"y\":1}}","j":{"0":3,"5":1,"k":2}}|223`},
	})
}

// Array.prototype.join builds on vm.byteStack: Strings (a rope among them) append their bytes, Numbers
// format in place, an element's toString joins other arrays above the outer call's mark, a cycle
// contributes "", and surrogate halves meeting across elements fuse. The `want` is what node v26.8.1
// prints.
func TestArrayJoinByteStack(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"mixed", `(function(){ var r="ab"; for(var i=0;i<5;i++) r+=i; var inner=[1.5,"x",[2,[3]]]; var o={toString:function(){ return [7,8].join("+")+inner.join("/"); }}; var cyc=[1]; cyc.push(cyc); var hi="\ud83d", lo="\ude00"; var j=[hi,lo].join(""); return [r,1e21,-0,NaN,0.1,null,undefined,true,o,[4,[5,6]]].join("|")+"#"+String(cyc)+"#"+j.length+":"+(j==="😀")+"#"+[].join()+"#"+[,,].join("-"); })()`,
			"ab01234|1e+21|0|NaN|0.1|||true|7+81.5/x/2,3|4,5,6#1,#2:true##-"},
	})
}

// Object spread snapshots its string keys on vm.refStack; a getter spreads another object above the
// outer mark, deletes a later key and hides another. The `want` is what node v26.8.1 prints.
func TestObjectSpreadRefStack(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"nested", `(function(){ var s=Symbol("s"); var inner={p:1,q:2}; var src={a:1, get b(){ var t={...inner, r:3}; delete this.c; Object.defineProperty(this,"d",{enumerable:false}); return Object.keys(t).join(""); }, c:3, d:4, e:5, 2:"two", 0:"zero"}; src[s]="sym"; var o={...src}; var {a, ...rest}=src; return JSON.stringify(o)+"|"+(o[s])+"|"+Object.keys(rest).join(",")+"|"+JSON.stringify({...{x:1,y:2}, y:3}); })()`,
			`{"0":"zero","2":"two","a":1,"b":"pqr","e":5}|sym|0,2,b,e|{"x":1,"y":3}`},
	})
}
