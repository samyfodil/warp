package runtime

import "testing"

// TestArrayJoinKernel: Array.prototype.join of an array of ASCII strings, undefined and null with a
// string separator or none answers in machine code (one element itself, empty arrays, empty and long
// separators, flattened ropes), and hands off holes (read through the prototype), numbers, objects,
// a separator to coerce, non-ASCII parts, results of 1024 bytes or more and array-likes. The want is
// what node v26 prints.
func TestArrayJoinKernel(t *testing.T) {
	runTierStringCases(t, []tierStringCase{{"join", `(function () {
var out = [], i, t = 0;
var a1 = ["", "home", "user", "file.js"], a2 = ["only"], a3 = [], a4 = ["a", undefined, null, "b"], a5 = ["x", "y"];
for (i = 0; i < 300; i++) t += a1.join("/").length + a2.join("-").length + a3.join().length + a4.join().length + a5.join("").length + a5.join(", ").length;
out.push(t, a1.join("/"), a2.join("/") === "only", a3.join("+"), a4.join(), a4.join("--"), a5.join(""), a5.join(), a5.join(undefined), a5.join("<sep>"));
var cons = "c"; for (i = 0; i < 3; i++) cons += i; out.push([cons, cons].join("|"), ["p", "q"].join(cons));
var holes = ["a", , "c"]; out.push(holes.join("-"));
Array.prototype[1] = "proto"; out.push(holes.join("-")); delete Array.prototype[1];
out.push([1, 2, 3].join("-"), ["a", 1].join(), [true, "x"].join(), [{toString: function () { return "obj"; }}, "s"].join("+"), [[1, 2], "s"].join(";"));
out.push(["\u00e9", "a"].join("/"), ["a", "b"].join("\u00e9"), ["\ud800", "\udc00"].join(""), ["x"].join(1), ["x", "y"].join(1), ["x", "y"].join(null), ["x", "y"].join({toString: function () { out.push("sep ts"); return "~"; }}));
var big = []; for (i = 0; i < 200; i++) big.push("abcdefgh"); out.push(big.join("/").length, big.join("").length);
var f = [1.5, 2.5]; out.push(f.join("|"));
out.push(Array.prototype.join.call({length: 2, 0: "a", 1: "b"}, "-"), Array.prototype.join.call("str", "."));
try { Array.prototype.join.call(null); } catch (e) { out.push(e.constructor.name); }
var sym = [Symbol("s")]; try { sym.join(); } catch (e) { out.push(e.constructor.name); }
var self = ["a"]; self.push(self); out.push(self.join("-"));
var long8 = ["12345678", "abcdefghijk", "z"]; out.push(long8.join("::"), long8.join("").length);
return JSON.stringify(out).replace(/[^\x00-\x7f]/g, function (c) { return "\\u" + ("000" + c.charCodeAt(0).toString(16)).slice(-4); });
})()`,
		`[9900,"/home/user/file.js",true,"","a,,,b","a------b","xy","x,y","x,y","x<sep>y","c012|c012","pc012q","a--c","a-proto-c","1-2-3","a,1","true,x","obj+s","1,2;s","sep ts","\u00e9/a","a\u00e9b","\ud800\udc00","x","x1y","xnully","x~y",1799,1600,"1.5|2.5","a-b","s.t.r","TypeError","TypeError","a-","12345678::abcdefghijk::z",20]`}})
}
