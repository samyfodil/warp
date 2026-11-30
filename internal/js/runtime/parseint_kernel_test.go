package runtime

import "testing"

// TestParseIntKernel: parseInt (Number.parseInt) answers a String of an optional sign and up to 15
// decimal digits, radix 10, 0 or none, in machine code (trailing junk, leading zeros, -0), and hands
// off "0x" without radix 10, white space, no digit, more digits, other radixes and non-strings. The
// want is what node v26 prints.
func TestParseIntKernel(t *testing.T) {
	runTierStringCases(t, []tierStringCase{{"parseint", `(function () {
var out = [], i, t = 0;
var ss = ["1", "42", "-7", "+9", "0", "-0", "007", "123abc", "999999999999999", "9999999999999999", "1234567890123456789", "12.75", "1e3", "0x1f", "0X1F", "0x", "-0x10", " 12", "\t-3", "", "-", "+", "abc", "x1", "\u0663", "12\u00e9"];
for (i = 0; i < 300; i++) t += parseInt(ss[i % 9], 10) + parseInt(ss[i % 7]);
out.push(t);
var radixes = [undefined, 10, 0, -0, 16, 2, 36, 8, NaN, "10", 10.5, 37, 1];
var r = [];
for (i = 0; i < ss.length; i++) {
  var row = [];
  for (var j = 0; j < radixes.length; j++) row.push(String(Object.is(parseInt(ss[i], radixes[j]), -0) ? "-0" : parseInt(ss[i], radixes[j])));
  row.push(String(parseInt(ss[i])));
  r.push(row.join("/"));
}
out.push(r.join(","));
var cons = "1"; for (i = 2; i < 6; i++) cons += i; out.push(parseInt(cons, 10), parseInt(cons));
out.push(parseInt(12.9), parseInt(-0.5), parseInt(null), parseInt(undefined), parseInt(true), parseInt({toString: function () { return "77"; }}, 10), parseInt("8", {valueOf: function () { return 10; }}));
out.push(Number.parseInt === parseInt, parseInt(), parseInt("5", 10, 99), Object.is(parseInt("-0"), -0), Object.is(parseInt("-0", 10), -0), 1 / parseInt("-000", 10));
try { parseInt(Symbol("s")); } catch (e) { out.push(e.constructor.name); }
try { parseInt("5", Symbol("r")); } catch (e) { out.push(e.constructor.name); }
try { parseInt("5", 1n); } catch (e) { out.push(e.constructor.name); }
return JSON.stringify(out);
})()`,
		`[33000000000007990,"1/1/1/1/1/1/1/1/1/1/1/NaN/NaN/1,42/42/42/42/66/NaN/146/34/42/42/42/NaN/NaN/42,-7/-7/-7/-7/-7/NaN/-7/-7/-7/-7/-7/NaN/NaN/-7,9/9/9/9/9/NaN/9/NaN/9/9/9/NaN/NaN/9,0/0/0/0/0/0/0/0/0/0/0/NaN/NaN/0,-0/-0/-0/-0/-0/-0/-0/-0/-0/-0/-0/NaN/NaN/0,7/7/7/7/7/0/7/7/7/7/7/NaN/NaN/7,123/123/123/123/1194684/1/63978744/83/123/123/123/NaN/NaN/123,999999999999999/999999999999999/999999999999999/999999999999999/691752902764108200/NaN/5.684757935676001e+22/NaN/999999999999999/999999999999999/999999999999999/NaN/NaN/999999999999999,10000000000000000/10000000000000000/10000000000000000/10000000000000000/11068046444225730000/NaN/2.0465128568433603e+24/NaN/10000000000000000/10000000000000000/10000000000000000/NaN/NaN/10000000000000000,1234567890123456800/1234567890123456800/1234567890123456800/1234567890123456800/5.373003641998677e+21/1/1.091224043987139e+28/342391/1234567890123456800/1234567890123456800/1234567890123456800/NaN/NaN/1234567890123456800,12/12/12/12/18/1/38/10/12/12/12/NaN/NaN/12,1/1/1/1/483/1/1803/1/1/1/1/NaN/NaN/1,31/0/31/31/31/0/42819/0/31/0/0/NaN/NaN/31,31/0/31/31/31/0/42819/0/31/0/0/NaN/NaN/31,NaN/0/NaN/NaN/NaN/0/33/0/NaN/0/0/NaN/NaN/NaN,-16/-0/-16/-16/-16/-0/-42804/-0/-16/-0/-0/NaN/NaN/-16,12/12/12/12/18/1/38/10/12/12/12/NaN/NaN/12,-3/-3/-3/-3/-3/NaN/-3/-3/-3/-3/-3/NaN/NaN/-3,NaN/NaN/NaN/NaN/NaN/NaN/NaN/NaN/NaN/NaN/NaN/NaN/NaN/NaN,NaN/NaN/NaN/NaN/NaN/NaN/NaN/NaN/NaN/NaN/NaN/NaN/NaN/NaN,NaN/NaN/NaN/NaN/NaN/NaN/NaN/NaN/NaN/NaN/NaN/NaN/NaN/NaN,NaN/NaN/NaN/NaN/2748/NaN/13368/NaN/NaN/NaN/NaN/NaN/NaN/NaN,NaN/NaN/NaN/NaN/NaN/NaN/1189/NaN/NaN/NaN/NaN/NaN/NaN/NaN,NaN/NaN/NaN/NaN/NaN/NaN/NaN/NaN/NaN/NaN/NaN/NaN/NaN/NaN,12/12/12/12/18/1/38/10/12/12/12/NaN/NaN/12",12345,12345,12,0,null,null,null,77,8,true,null,5,true,true,null,"TypeError","TypeError","TypeError"]`}})
}
