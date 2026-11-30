package runtime

import "testing"

// TestStrTrimKernel: String.prototype.trim, trimStart and trimEnd (and trimLeft/trimRight, the same
// functions) answer an ASCII string in machine code, ASCII white space at either end or none, this
// itself when nothing is cut, and hand off a non-ASCII string (U+00A0, U+FEFF) and a non-string this.
// The want is what node v26 prints.
func TestStrTrimKernel(t *testing.T) {
	runTierStringCases(t, []tierStringCase{{"trim", `(function () {
var out = [], i, t = 0;
var strs = ["  a b  ", "x", "", "   ", "\t\n\v\f\r x \r\n", "no-space", " lead", "trail ", "\u00a0nb\u00a0", "\ufeffbom", "\u00e9 ", " \u00e9"];
for (i = 0; i < 300; i++) t += strs[i % strs.length].trim().length + strs[i % 5].trimStart().length + strs[i % 7].trimEnd().length;
out.push(t);
var r = [];
for (i = 0; i < strs.length; i++) r.push("[" + strs[i].trim() + "|" + strs[i].trimStart() + "|" + strs[i].trimEnd() + "|" + strs[i].trimLeft() + "|" + strs[i].trimRight() + "]");
out.push(r.join(","));
var cons = " a"; for (i = 0; i < 3; i++) cons += i + " "; out.push(cons.trim(), cons.trimEnd(), cons.trimStart());
var keep = "keep"; out.push(keep.trim() === keep, String.prototype.trimLeft === String.prototype.trimStart, String.prototype.trimRight === String.prototype.trimEnd);
try { String.prototype.trim.call(null); } catch (e) { out.push(e.constructor.name); }
out.push(String.prototype.trim.call(12), String.prototype.trimEnd.call(true), new String(" w ").trim(), " a ".trim(1, 2));
var tr = "  xy  ".trim(); out.push(tr.length, tr + "!", tr.charCodeAt(1), tr === "xy");
return JSON.stringify(out).replace(/[^\x00-\x7f]/g, function (c) { return "\\u" + ("000" + c.charCodeAt(0).toString(16)).slice(-4); });
})()`,
		`[2438,"[a b|a b  |  a b|a b  |  a b],[x|x|x|x|x],[||||],[||||],[x|x \r\n|\t\n\u000b\f\r x|x \r\n|\t\n\u000b\f\r x],[no-space|no-space|no-space|no-space|no-space],[lead|lead| lead|lead| lead],[trail|trail |trail|trail |trail],[nb|nb\u00a0|\u00a0nb|nb\u00a0|\u00a0nb],[bom|bom|\ufeffbom|bom|\ufeffbom],[\u00e9|\u00e9 |\u00e9|\u00e9 |\u00e9],[\u00e9|\u00e9| \u00e9|\u00e9| \u00e9]","a0 1 2"," a0 1 2","a0 1 2 ",true,true,true,"TypeError","12","true","w","a",2,"xy!",121,true]`}})
}
