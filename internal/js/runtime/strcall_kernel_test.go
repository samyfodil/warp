package runtime

import "testing"

// TestStrCallKernel: String(x) as a value (OpStrCall) answers a String x in machine code while the
// global String is an intrinsic %String%, through the global box cache the handoff fills -- and hands
// off for every other argument, a reassigned, shadowed, deleted or accessor String binding, and a
// restored one. String called as a function (map(String)) runs its native kernel. The want is what
// node v26.0.0 prints.
func TestStrCallKernel(t *testing.T) {
	runTierStringCases(t, []tierStringCase{{"strcall", `(function () {
var out = [], n = 0, i;
var strs = ["a", "", "éx", "a".repeat(40)];
for (i = 0; i < 200; i++) n += String(strs[i & 3]).length;
out.push(n, String(1), String(-0), String(null), String(undefined), String(true), String(Symbol("s")), String({toString: function () { return "o"; }}), String([1, [2]]), String(10n));
var saved = String;
String = function (x) { return "patched:" + x; };
for (i = 0; i < 3; i++) out.push(String("a" + i));
String = saved;
out.push(String("back"));
function f() { var String = function () { return 1; }; return String("x"); }
out.push(f());
var cons = "a"; for (i = 0; i < 3; i++) cons += i; out.push(String(cons));
delete globalThis.String;
try { String("gone"); } catch (e) { out.push(e.constructor.name); }
globalThis.String = saved;
out.push(String("again"), typeof String, new String("w").length, String());
Object.defineProperty(globalThis, "String", {get: function () { out.push("getter"); return saved; }, configurable: true});
out.push(String("via getter"));
Object.defineProperty(globalThis, "String", {value: saved, writable: true, configurable: true, enumerable: false});
out.push(["x", "y"].map(String).join(), String("last"));
return JSON.stringify(out);
})()`,
		`[2150,"1","0","null","undefined","true","Symbol(s)","o","1,2","10","patched:a0","patched:a1","patched:a2","back",1,"a012","ReferenceError","again","function",1,"","getter","via getter","x,y","last"]`}})
}
