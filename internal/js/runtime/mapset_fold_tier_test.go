package runtime

import "testing"

// Tier battery for bytecode.FoldMapSet (m.set(k, v), Number k and v) on all three tiers; every
// `want` is printed by node v23.11.1. Covers insertion order, overwrite-in-place, -0 stored as +0,
// NaN keys, delete then re-add (a tombstone plus an append), growth past the table (the real call),
// non-number values and string keys (refused), a patched set, a subclass, and wrong receivers.
func TestBuiltinFoldMapSetTiers(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"basic", `(function(){var m=new Map();for(var i=0;i<8;i++){m.set(i,i*2);}var r=[];for(var e of m){r.push(e[0]+":"+e[1]);}return r.join(",")+"|"+m.size;})()`, "0:0,1:2,2:4,3:6,4:8,5:10,6:12,7:14|8"},
		{"overwrite_keeps_order", `(function(){var m=new Map();for(var i=0;i<6;i++){m.set(i,i);}for(var i=0;i<6;i++){m.set(5-i,100+i);}return Array.from(m).join(";")+"|"+m.size;})()`, "0,105;1,104;2,103;3,102;4,101;5,100|6"},
		{"neg_zero", `(function(){var m=new Map();for(var i=0;i<3;i++){m.set(-0,i);}var k=Array.from(m.keys())[0];return (1/k)+"|"+m.get(0)+"|"+m.size;})()`, "Infinity|2|1"},
		{"nan_keys", `(function(){var m=new Map();for(var i=0;i<4;i++){m.set(NaN,i);m.set(0/0,i+10);}return m.size+"|"+m.get(NaN);})()`, "1|13"},
		{"delete_readd", `(function(){var m=new Map();for(var i=0;i<5;i++){m.set(i,i);}m.delete(2);for(var i=0;i<5;i++){m.set(i,i+50);}return Array.from(m.keys()).join(",")+"|"+m.get(2)+"|"+m.size;})()`, "0,1,3,4,2|52|5"},
		{"growth", `(function(){var m=new Map();for(var i=0;i<200;i++){m.set(i,i);}var s=0;for(var e of m){s+=e[1];}return s+"|"+m.size+"|"+m.get(199);})()`, "19900|200|199"},
		{"non_number_value", `(function(){var m=new Map();for(var i=0;i<4;i++){m.set(i,"v"+i);}return Array.from(m.values()).join(",");})()`, "v0,v1,v2,v3"},
		{"object_value", `(function(){var m=new Map();var o={a:1};for(var i=0;i<4;i++){m.set(i,o);}return m.get(3).a+"|"+(m.get(0)===o);})()`, "1|true"},
		{"string_key", `(function(){var m=new Map();for(var i=0;i<4;i++){m.set("k"+i,i);}return m.get("k3")+"|"+m.size;})()`, "3|4"},
		{"mixed_keys", `(function(){var m=new Map();for(var i=0;i<4;i++){m.set(i,i);m.set(""+i,-i);}return m.get(2)+"|"+m.get("2")+"|"+m.size;})()`, "2|-2|8"},
		{"returns_map", `(function(){var m=new Map();var r;for(var i=0;i<3;i++){r=m.set(i,i);}return (r===m)+"|"+m.set(9,9).get(9);})()`, "true|9"},
		{"chained", `(function(){var m=new Map();for(var i=0;i<3;i++){m.set(i,1).set(i+10,2);}return m.size;})()`, "6"},
		{"patched", `(function(){var m=new Map();var o=Map.prototype.set;var r=[];for(var i=0;i<6;i++){if(i==3)Map.prototype.set=function(k,v){r.push("p"+k);return this;};m.set(i,i);}Map.prototype.set=o;return r.join(",")+"|"+m.size;})()`, "p3,p4,p5|3"},
		{"subclass", `(function(){class M extends Map{set(k,v){return super.set(k,v*10);}}var m=new M();for(var i=0;i<4;i++){m.set(i,i);}return m.get(3);})()`, "30"},
		{"on_set", `(function(){var s=new Set();try{for(var i=0;i<2;i++){Map.prototype.set.call(s,i,i);}return "no";}catch(e){return e.constructor.name;}})()`, "TypeError"},
		{"on_proxy", `(function(){var p=new Proxy(new Map(),{});try{for(var i=0;i<2;i++){p.set(i,i);}return "no";}catch(e){return e.constructor.name;}})()`, "TypeError"},
		{"float_keys", `(function(){var m=new Map();for(var i=0;i<6;i++){m.set(i+0.5,i);m.set(i+0.5,i*3);}return Array.from(m).join(";");})()`, "0.5,0;1.5,3;2.5,6;3.5,9;4.5,12;5.5,15"},
		{"large_numbers", `(function(){var m=new Map();for(var i=0;i<4;i++){m.set(2**53+i*2,i);m.set(-1e300*i,i);}return m.size+"|"+m.get(2**53+2);})()`, "8|1"},
		{"iterate_during", `(function(){var m=new Map([[0,0]]);var n=0;for(var e of m){if(e[0]<20){m.set(e[0]+1,n++);}}return m.size+"|"+n;})()`, "21|20"},
		{"size_after_clear", `(function(){var m=new Map();for(var i=0;i<5;i++){m.set(i,i);}m.clear();for(var i=0;i<3;i++){m.set(i,i);}return m.size+"|"+Array.from(m.keys()).join(",");})()`, "3|0,1,2"},
	})
}
