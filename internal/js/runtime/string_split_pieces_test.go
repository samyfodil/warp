package runtime

import "testing"

// TestStringSplitPieces: String.prototype.split by a string builds its result from the pieces' extents
// in one go (splitArray): limits, the empty separator, an undefined one, non-ASCII and astral subjects,
// a result past the dense chunk, and an inherited index setter, which CreateArrayFromList must not
// call. The want is what node v26.0.0 prints.
func TestStringSplitPieces(t *testing.T) {
	runTierStringCases(t, []tierStringCase{{"split", `(function () {
  var out = [];
  var cases = [
    ["a,b,c", ","], ["a,b,c", ",", 2], ["a,b,c", ",", 0], ["", ","], ["", ""], ["abc", ""], ["abc", "", 2],
    ["abc", undefined], ["abc", undefined, 0], ["/a/bc", "/"], ["/", "/"], ["//", "/"], ["aaa", "aa"],
    ["héllo wörld", "ö"], ["héllo", ""], ["a😀b😀c", "😀"], ["a😀b", ""],
    ["x", "x"], ["abc", "abcd"], ["a,b,,c,", ","], ["localhost:3704", ":"], ["a\u0000b", "\u0000"], ["abc", null],
    ["anullb", null], ["a1b1c", 1], ["abc", "b", -1], ["abc", "b", 4294967297], ["abc", "", 1.5], ["日本語", "本"]
  ];
  for (var i = 0; i < cases.length; i++) {
    var c = cases[i], r = c.length < 3 ? c[0].split(c[1]) : c[0].split(c[1], c[2]);
    out.push(JSON.stringify([c[0], String(c[1]), c[2], r, r.length, Array.isArray(r), Object.getPrototypeOf(r) === Array.prototype]));
  }
  var rb = "ab,".repeat(3000).split(",");
  out.push(rb.length + " " + rb[0] + " " + rb[2999] + "|" + rb[3000] + "|");
  out.push(JSON.stringify(new String("a-b").split("-")));
  var r2 = "a,b".split(","); r2.push("c"); r2[5] = "f"; out.push(JSON.stringify(r2));
  Object.defineProperty(Array.prototype, "1", {set: function (v) { out.push("SETTER " + v); }, configurable: true});
  out.push(JSON.stringify("p,q,r".split(",")));
  delete Array.prototype[1];
  return out.join("\n");
})()`,
		`["a,b,c",",",null,["a","b","c"],3,true,true]
["a,b,c",",",2,["a","b"],2,true,true]
["a,b,c",",",0,[],0,true,true]
["",",",null,[""],1,true,true]
["","",null,[],0,true,true]
["abc","",null,["a","b","c"],3,true,true]
["abc","",2,["a","b"],2,true,true]
["abc","undefined",null,["abc"],1,true,true]
["abc","undefined",0,[],0,true,true]
["/a/bc","/",null,["","a","bc"],3,true,true]
["/","/",null,["",""],2,true,true]
["//","/",null,["","",""],3,true,true]
["aaa","aa",null,["","a"],2,true,true]
["héllo wörld","ö",null,["héllo w","rld"],2,true,true]
["héllo","",null,["h","é","l","l","o"],5,true,true]
["a😀b😀c","😀",null,["a","b","c"],3,true,true]
["a😀b","",null,["a","\ud83d","\ude00","b"],4,true,true]
["x","x",null,["",""],2,true,true]
["abc","abcd",null,["abc"],1,true,true]
["a,b,,c,",",",null,["a","b","","c",""],5,true,true]
["localhost:3704",":",null,["localhost","3704"],2,true,true]
["a\u0000b","\u0000",null,["a","b"],2,true,true]
["abc","null",null,["abc"],1,true,true]
["anullb","null",null,["a","b"],2,true,true]
["a1b1c","1",null,["a","b","c"],3,true,true]
["abc","b",-1,["a","c"],2,true,true]
["abc","b",4294967297,["a"],1,true,true]
["abc","",1.5,["a"],1,true,true]
["日本語","本",null,["日","語"],2,true,true]
3001 ab ab||
["a","b"]
["a","b","c",null,null,"f"]
["p","q","r"]`}})
}
