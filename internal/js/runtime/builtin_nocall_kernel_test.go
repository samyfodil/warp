package runtime

import "testing"

// TestNativeBuiltinsNoCall: Set.prototype.forEach and Map.prototype.forEach on a table with no entry
// (never filled, emptied by delete or clear, a subclass's), Number.isInteger and String.prototype's
// toString and valueOf answer in machine code, and hand off everything else: tables with entries, a
// callback that is not callable, a wrong receiver, a Symbol or BigInt, a String object. The want is what
// node v26 prints.
func TestNativeBuiltinsNoCall(t *testing.T) {
	runTierStringCases(t, []tierStringCase{{"nocall", `(function () {
var out = [], i, n = 0;
var s0 = new Set(), m0 = new Map(), s1 = new Set([1, 2]), m1 = new Map([["a", 1]]);
var s2 = new Set([5]); s2.delete(5);
var m2 = new Map([[1, 1]]); m2.clear();
class S extends Set {}
var sub = new S();
var seen = [];
var cb = function (v, k) { seen.push(this.tag + ":" + k + "=" + v); };
for (i = 0; i < 200; i++) {
  if (s0.forEach(cb) !== undefined) n++;
  m0.forEach(cb, {tag: "x"});
  s2.forEach(cb);
  m2.forEach(cb);
  sub.forEach(cb);
  if (i % 100 == 0) { s1.forEach(cb, {tag: "s"}); m1.forEach(cb, {tag: "m"}); }
}
out.push(n, seen.join());
var bad = [undefined, null, 1, "f", {}, Symbol("q")];
for (i = 0; i < bad.length; i++) {
  try { s0.forEach(bad[i]); out.push("no throw"); } catch (e) { out.push(e.constructor.name); }
  try { m0.forEach(bad[i]); out.push("no throw"); } catch (e) { out.push(e.constructor.name); }
}
try { s0.forEach(); } catch (e) { out.push("none " + e.constructor.name); }
try { Set.prototype.forEach.call(m0, cb); } catch (e) { out.push("brand " + e.constructor.name); }
try { Map.prototype.forEach.call(s0, cb); } catch (e) { out.push("brand " + e.constructor.name); }
try { Set.prototype.forEach.call({}, cb); } catch (e) { out.push("brand " + e.constructor.name); }
out.push(s0.forEach(class {}), s0.forEach(new Proxy(function () {}, {})), m0.forEach(async function () {}));
var late = new Set();
late.forEach(function () { late.add(1); });
out.push(late.size);
var ints = [0, -0, 1, -1, 1.5, -1.5, 0.1, 1e300, -1e300, 2 ** 53, 2 ** 63, -(2 ** 63), 2 ** 64, Infinity, -Infinity, NaN, 5e-324, 4503599627370495.5, "1", true, null, undefined, {}, [], function () {}];
var r = [];
for (i = 0; i < 200; i++) r[i % ints.length] = Number.isInteger(ints[i % ints.length]);
out.push(r.join(), Number.isInteger(), Number.isInteger(Symbol("s")), Number.isInteger(10n), Number.isInteger(new Number(1)));
var strs = ["", "a", "ab".repeat(30), "é"], t = 0;
var cons = "x"; for (i = 0; i < 4; i++) cons += i;
for (i = 0; i < 200; i++) { t += strs[i & 3].toString().length + strs[i & 3].valueOf().length; }
out.push(t, cons.toString(), cons.valueOf(), new String("w").toString(), new String("v").valueOf(), typeof new String("w").valueOf());
var bads = [1, null, undefined, {}, Symbol("z"), Object("q")];
for (i = 0; i < bads.length; i++) {
  try { out.push(String(String.prototype.toString.call(bads[i]))); } catch (e) { out.push(e.constructor.name); }
  try { out.push(String(String.prototype.valueOf.call(bads[i]))); } catch (e) { out.push(e.constructor.name); }
}
return JSON.stringify(out);
})()`,
		`[0,"s:1=1,s:2=2,m:a=1,s:1=1,s:2=2,m:a=1","TypeError","TypeError","TypeError","TypeError","TypeError","TypeError","TypeError","TypeError","TypeError","TypeError","TypeError","TypeError","none TypeError","brand TypeError","brand TypeError","brand TypeError",null,null,null,0,"true,true,true,true,false,false,false,true,true,true,true,true,true,false,false,false,false,false,false,false,false,false,false,false,false",false,false,false,false,6200,"x0123","x0123","w","v","string","TypeError","TypeError","TypeError","TypeError","TypeError","TypeError","TypeError","TypeError","TypeError","TypeError","q","q"]`}})
}
