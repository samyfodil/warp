package runtime

import "testing"

// TestStrLastIndexOfKernel: String.prototype.lastIndexOf of one ASCII string over an ASCII string
// answers in machine code (the empty string, overlapping and longer needles, a flattened rope), and
// hands off a position argument, a non-ASCII string or needle and a needle to coerce; indexOf,
// includes, startsWith and endsWith over the same strings keep their answers. The want is what node
// v26 prints.
func TestStrLastIndexOfKernel(t *testing.T) {
	runTierStringCases(t, []tierStringCase{{"lastindexof", `(function () {
var out = [], i, t = 0;
var hay = ["/a/b/c.js", "aaaa", "", "abcabc", "x", "caf\u00e9/x", "no-slash"];
var needles = ["/", "a", "aa", "", "abc", "c", "zz", "\u00e9", "abcabcabc"];
for (i = 0; i < 300; i++) t += hay[i % 7].lastIndexOf(needles[i % 9]) + hay[i % 5].indexOf(needles[i % 4]);
out.push(t);
var r = [];
for (i = 0; i < hay.length; i++) for (var j = 0; j < needles.length; j++) r.push(hay[i].lastIndexOf(needles[j]) + ":" + hay[i].indexOf(needles[j]) + ":" + hay[i].includes(needles[j]) + ":" + hay[i].startsWith(needles[j]) + ":" + hay[i].endsWith(needles[j]));
out.push(r.join(","));
var cons = "ab/"; for (i = 0; i < 3; i++) cons += i + "/"; out.push(cons.lastIndexOf("/"), cons.lastIndexOf("1/"), cons.indexOf("/"));
out.push("abcabc".lastIndexOf("abc", 2), "abcabc".lastIndexOf("c", -5), "abc".lastIndexOf("b", NaN), "abc".lastIndexOf(1), "a1b1".lastIndexOf(1), "nulln".lastIndexOf(null), "x".lastIndexOf(), "undefined".lastIndexOf());
try { String.prototype.lastIndexOf.call(null, "a"); } catch (e) { out.push(e.constructor.name); }
out.push(String.prototype.lastIndexOf.call(12321, "2"), new String("abab").lastIndexOf("ab"));
return JSON.stringify(out);
})()`,
		`[-5,"4:0:true:true:false,1:1:true:false:false,-1:-1:false:false:false,9:0:true:true:true,-1:-1:false:false:false,5:5:true:false:false,-1:-1:false:false:false,-1:-1:false:false:false,-1:-1:false:false:false,-1:-1:false:false:false,3:0:true:true:true,2:0:true:true:true,4:0:true:true:true,-1:-1:false:false:false,-1:-1:false:false:false,-1:-1:false:false:false,-1:-1:false:false:false,-1:-1:false:false:false,-1:-1:false:false:false,-1:-1:false:false:false,-1:-1:false:false:false,0:0:true:true:true,-1:-1:false:false:false,-1:-1:false:false:false,-1:-1:false:false:false,-1:-1:false:false:false,-1:-1:false:false:false,-1:-1:false:false:false,3:0:true:true:false,-1:-1:false:false:false,6:0:true:true:true,3:0:true:true:true,5:2:true:false:true,-1:-1:false:false:false,-1:-1:false:false:false,-1:-1:false:false:false,-1:-1:false:false:false,-1:-1:false:false:false,-1:-1:false:false:false,1:0:true:true:true,-1:-1:false:false:false,-1:-1:false:false:false,-1:-1:false:false:false,-1:-1:false:false:false,-1:-1:false:false:false,4:4:true:false:false,1:1:true:false:false,-1:-1:false:false:false,6:0:true:true:true,-1:-1:false:false:false,0:0:true:true:false,-1:-1:false:false:false,3:3:true:false:false,-1:-1:false:false:false,-1:-1:false:false:false,5:5:true:false:false,-1:-1:false:false:false,8:0:true:true:true,-1:-1:false:false:false,-1:-1:false:false:false,-1:-1:false:false:false,-1:-1:false:false:false,-1:-1:false:false:false",8,5,2,0,-1,1,-1,3,0,-1,0,"TypeError",3,2]`}})
}
