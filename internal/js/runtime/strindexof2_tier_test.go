package runtime

import "testing"

// Tier battery for bytecode.FoldStringIndexOf2 — `s.indexOf(n, from)` — on all three tiers, every
// `want` printed by node v23.11.1. The refusal surface (negative / fractional / NaN / non-Number /
// >= 2^32 `from`, an empty or longer needle, non-ASCII, a patched method, a boxed receiver) must all
// answer through the real String.prototype.indexOf exactly as node does.
func TestBuiltinFoldStringIndexOf2Tiers(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"basic", `(function(){var s="the quick brown fox";var r=[];for(var i=0;i<8;i++){r.push(s.indexOf("o",i));}return r.join(",");})()`, "12,12,12,12,12,12,12,12"},
		{"from_zero", `(function(){var s="abcabc";var n=0;for(var i=0;i<50;i++){n+=s.indexOf("c",0);}return n;})()`, "100"},
		{"from_past_last", `(function(){var s="abcabc";var r=[];for(var i=0;i<10;i++){r.push(s.indexOf("bc",i));}return r.join(",");})()`, "1,1,4,4,4,-1,-1,-1,-1,-1"},
		{"from_beyond_len", `(function(){var s="abc";var r=[];for(var i=0;i<4;i++){r.push(s.indexOf("a",100+i));}return r.join(",");})()`, "-1,-1,-1,-1"},
		{"from_negative", `(function(){var s="abcabc";var r=[];for(var i=0;i<4;i++){r.push(s.indexOf("a",-3+i));}return r.join(",");})()`, "0,0,0,0"},
		{"from_fractional", `(function(){var s="abcabc";var r=[];for(var i=0;i<4;i++){r.push(s.indexOf("a",0.5+i));}return r.join(",");})()`, "0,3,3,3"},
		{"from_nan", `(function(){var s="abcabc";var r=[];for(var i=0;i<3;i++){r.push(s.indexOf("b",NaN));}return r.join(",");})()`, "1,1,1"},
		{"from_string", `(function(){var s="abcabc";var r=[];for(var i=0;i<3;i++){r.push(s.indexOf("b",""+(i+2)));}return r.join(",");})()`, "4,4,4"},
		{"from_undefined", `(function(){var s="abcabc";var r=[];for(var i=0;i<3;i++){r.push(s.indexOf("c",undefined));}return r.join(",");})()`, "2,2,2"},
		{"empty_needle", `(function(){var s="abc";var r=[];for(var i=0;i<5;i++){r.push(s.indexOf("",i));}return r.join(",");})()`, "0,1,2,3,3"},
		{"needle_longer", `(function(){var s="ab";var r=[];for(var i=0;i<3;i++){r.push(s.indexOf("abc",i));}return r.join(",");})()`, "-1,-1,-1"},
		{"non_ascii", `(function(){var s="héllo héllo";var r=[];for(var i=0;i<6;i++){r.push(s.indexOf("é",i));}return r.join(",");})()`, "1,1,7,7,7,7"},
		{"rope", `(function(){var s="";for(var k=0;k<5;k++){s+="xyz";}var r=[];for(var i=0;i<8;i++){r.push(s.indexOf("zx",i));}return r.join(",");})()`, "2,2,2,5,5,5,8,8"},
		{"number_needle", `(function(){var s="a1b1c1";var r=[];for(var i=0;i<4;i++){r.push(s.indexOf(1,i));}return r.join(",");})()`, "1,1,3,3"},
		{"patched", `(function(){var s="abcabc";var r=[];var o=String.prototype.indexOf;for(var i=0;i<6;i++){if(i==3)String.prototype.indexOf=function(){return 42;};r.push(s.indexOf("a",i));}String.prototype.indexOf=o;return r.join(",");})()`, "0,3,3,42,42,42"},
		{"boxed", `(function(){var s=new String("abcabc");var r=[];for(var i=0;i<4;i++){r.push(s.indexOf("c",i));}return r.join(",");})()`, "2,2,2,5"},
		{"large_from", `(function(){var s="abc";var r=[];for(var i=0;i<3;i++){r.push(s.indexOf("a",4294967296+i));}return r.join(",");})()`, "-1,-1,-1"},
	})
}
