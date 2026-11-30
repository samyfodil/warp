package runtime

import "testing"

// TestStrToUpperKernel: String.prototype.toUpperCase of an ASCII string answers in machine code
// (itself with no lower-case letter, else a new copy; the bytes around a to z untouched, a flattened
// rope), and hands off non-ASCII strings (the sharp s expansion, e acute) and a non-string this. The
// want is what node v26 prints.
func TestStrToUpperKernel(t *testing.T) {
	runTierStringCases(t, []tierStringCase{{"toupper", `(function () {
var out = [], i, t = 0;
var ss = ["get", "POST", "", "MiXeD-case_09", "already UPPER", "z", "a{\x60}@[", "stra\u00dfe", "caf\u00e9", "abcdefghijklmnopqrstuvwxyz0123456789"];
for (i = 0; i < 300; i++) t += ss[i % ss.length].toUpperCase().length;
out.push(t);
for (i = 0; i < ss.length; i++) out.push(ss[i].toUpperCase());
var cons = "ab"; for (i = 0; i < 3; i++) cons += "c" + i; out.push(cons.toUpperCase(), cons.toUpperCase().toLowerCase());
var up = "KEEP"; out.push(up.toUpperCase() === up, String.prototype.toUpperCase.call(true), String.prototype.toUpperCase.call(12), new String("wr").toUpperCase());
try { String.prototype.toUpperCase.call(undefined); } catch (e) { out.push(e.constructor.name); }
var u = "hello".toUpperCase(); out.push(u.length, u + "!", u.charCodeAt(1), u.indexOf("L"), u === "HELLO", u.slice(1, 3));
return JSON.stringify(out).replace(/[^\x00-\x5f\x61-\x7f]/g, function (c) { return "\\u" + ("000" + c.charCodeAt(0).toString(16)).slice(-4); });
})()`,
		`[2610,"GET","POST","","MIXED-CASE_09","ALREADY UPPER","Z","A{\u0060}@[","STRASSE","CAF\u00c9","ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789","ABC0C1C2","abc0c1c2",true,"TRUE","12","WR","TypeError",5,"HELLO!",69,2,true,"EL"]`}})
}
