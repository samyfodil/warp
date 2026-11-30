package runtime

import "testing"

// TestDenseSlackIsAbsent: the slack a growth leaves behind, [length, cap), is NOT a present element. A
// packed (stride-8) elements cell has no hole representation, so rawSlot synthesises a number for every
// index below capacity; densePresent bounds a packed cell by length instead, so `in`, delete,
// defineProperty, hasOwnProperty and a store that must run a prototype setter see the slack as absent.
// An ABSENT index is a creation everywhere, so a non-extensible array rejects a hole fill BELOW length
// too. All three tiers, values from node.
func TestDenseSlackIsAbsent(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"D1", `(function(){ var a=new Array(4); Object.preventExtensions(a); a[1]=5; return String(a[1]) })()`, "undefined"},
		{"D2", `(function(){ var n=0; var a=[1,2,3]; a.push(4); a.pop(); Object.defineProperty(Array.prototype,"3",{set:function(v){ n=v },get:function(){ return 7 },configurable:true}); a[3]=9; var r=n+","+Object.prototype.hasOwnProperty.call(a,"3")+","+a[3]+","+a.length; delete Array.prototype[3]; return r })()`, "9,false,7,3"},
		{"D3", `(function(){ var a=[1,2,3]; a.push(4); a.pop(); return (3 in a)+","+a.length+","+Object.keys(a).join("") })()`, "false,3,012"},
		{"D4", `(function(){ var a=[1,2,3]; a.push(4); a.pop(); return (delete a[3])+","+a.hasOwnProperty(3)+","+a.propertyIsEnumerable(3) })()`, "true,false,false"},
		{"D5", `(function(){ var a=[1,2,3]; a.push(4); a.pop(); return JSON.stringify(a)+","+a.indexOf(4)+","+a.join("-") })()`, "[1,2,3],-1,1-2-3"},
		{"D6", `(function(){ var a=[1,2,3]; a.push(4); a.pop(); Object.defineProperty(a,"3",{get:function(){ return 42 },configurable:true}); return a[3]+","+a.length })()`, "42,4"},
		{"D7", `(function(){ var a=[1,,3]; Object.seal(a); a[1]=5; return String(a[1])+","+a.length })()`, "undefined,3"},
		{"D8", `(function(){ var a=new Array(4); Object.preventExtensions(a); var r; try { "use strict"; a[1]=5; r="no-throw" } catch(e){ r=e.constructor.name } return r+","+String(a[1]) })()`, "no-throw,undefined"},
		{"D9", `(function(){ var a=new Array(4); a[1]=5; return a[1]+","+a.length+","+(0 in a) })()`, "5,4,false"},
		{"D10", `(function(){ var a=[1,2,3]; Object.preventExtensions(a); a[1]=9; return a[1]+","+a.length })()`, "9,3"},
		{"D11", `(function(){ var a=new Array(4); Object.preventExtensions(a); return Reflect.set(a,1,5)+","+String(a[1]) })()`, "false,undefined"},
		{"D12", `(function(){ var a=[1,2,3]; a.push(4); a.pop(); var k=[]; for (var p in a) k.push(p); return k.join("") })()`, "012"},
		{"D13", `(function(){ var a=[1,2,3]; a.push(4); a.pop(); var c=0; a.forEach(function(){ c++ }); return c+","+a.filter(function(){return true}).length })()`, "3,3"},
		{"D14", `(function(){ var a=[1,2]; Object.freeze(a); a[0]=9; a[2]=3; return a[0]+","+a.length })()`, "1,2"},
		{"D15", `(function(){ var a=[1,2,3]; a.push(4); a.pop(); a[3]=8; return a[3]+","+a.length+","+(3 in a) })()`, "8,4,true"},
	})
}
