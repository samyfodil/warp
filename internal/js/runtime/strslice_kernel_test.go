package runtime

import "testing"

// TestStrSliceKernel: String.prototype.slice and substring of an ASCII string answer in machine code
// between Number positions (negative, past the ends, fractional, NaN, infinite, huge, out of order),
// this itself for the whole string, and hand off a non-ASCII string, a position to coerce or that
// throws, and a non-string this. The want is what node v26 prints.
func TestStrSliceKernel(t *testing.T) {
	runTierStringCases(t, []tierStringCase{{"slice", `(function () {
var out = [], i, t = 0;
var s = "/abc/def.js", u = "héllo wörld", big = "0123456789".repeat(5);
var cons = "ab"; for (i = 0; i < 5; i++) cons += i;
for (i = 0; i < 200; i++) t += s.slice(1).length + s.substring(2, 5).length + big.slice(i % 60).length;
out.push(t);
var pos = [undefined, 0, -0, 1, 3, -1, -3, 100, -100, 1.7, -1.7, NaN, Infinity, -Infinity, 2 ** 40, -(2 ** 40), 2 ** 70, -(2 ** 70)];
var r1 = [], r2 = [];
for (i = 0; i < pos.length; i++) {
  r1.push(s.slice(pos[i]), s.substring(pos[i]), u.slice(pos[i]), u.substring(pos[i]));
  for (var j = 0; j < pos.length; j += 3) r2.push(s.slice(pos[i], pos[j]) + "|" + s.substring(pos[i], pos[j]) + "|" + cons.slice(pos[i], pos[j]));
}
out.push(r1.join(","), r2.join(","));
out.push(s.slice(), s.substring(), "".slice(1), "".substring(0, 5), s.slice("2"), s.substring("1", "3"), s.slice(true), s.slice(null, 3), s.substring(2, null));
out.push(s.slice({valueOf: function () { out.push("vo"); return 2; }}), s.slice(1, 3, 99), s.slice(0) === s, s.slice(0, 11) === s);
try { String.prototype.slice.call(null, 1); } catch (e) { out.push(e.constructor.name); }
try { String.prototype.substring.call(undefined); } catch (e) { out.push(e.constructor.name); }
out.push(String.prototype.slice.call(12345, 1, 3), String.prototype.substring.call(true, 1), new String("wrap").slice(1), s.slice(Symbol.iterator === 1 ? 0 : 1));
try { s.slice(Symbol("x")); } catch (e) { out.push(e.constructor.name); }
try { s.substring(1, 2n); } catch (e) { out.push(e.constructor.name); }
var piece = big.slice(5, 15); out.push(piece, piece.length, piece + "!", piece.charCodeAt(2), piece.indexOf("9"), piece === "5678901234");
return JSON.stringify(out);
})()`,
		`[7235,"/abc/def.js,/abc/def.js,héllo wörld,héllo wörld,/abc/def.js,/abc/def.js,héllo wörld,héllo wörld,/abc/def.js,/abc/def.js,héllo wörld,héllo wörld,abc/def.js,abc/def.js,éllo wörld,éllo wörld,c/def.js,c/def.js,lo wörld,lo wörld,s,/abc/def.js,d,héllo wörld,.js,/abc/def.js,rld,héllo wörld,,,,,/abc/def.js,/abc/def.js,héllo wörld,héllo wörld,abc/def.js,abc/def.js,éllo wörld,éllo wörld,s,/abc/def.js,d,héllo wörld,/abc/def.js,/abc/def.js,héllo wörld,héllo wörld,,,,,/abc/def.js,/abc/def.js,héllo wörld,héllo wörld,,,,,/abc/def.js,/abc/def.js,héllo wörld,héllo wörld,,,,,/abc/def.js,/abc/def.js,héllo wörld,héllo wörld","/abc/def.js|/abc/def.js|ab01234,/|/|a,/abc/def||ab01,/|/|a,/abc/def.js|/abc/def.js|ab01234,||,/abc/def.js|/abc/def.js|ab01234,/|/|a,/abc/def||ab01,/|/|a,/abc/def.js|/abc/def.js|ab01234,||,/abc/def.js|/abc/def.js|ab01234,/|/|a,/abc/def||ab01,/|/|a,/abc/def.js|/abc/def.js|ab01234,||,abc/def.js|abc/def.js|b01234,||,abc/def|/|b01,||,abc/def.js|abc/def.js|b01234,|/|,c/def.js|c/def.js|1234,|ab|,c/def|/ab|1,|ab|,c/def.js|c/def.js|1234,|/ab|,s|/abc/def.js|4,|/|,||,|/|,s|/abc/def.js|4,||,.js|/abc/def.js|234,|/|,||,|/|,.js|/abc/def.js|234,||,||,|abc/def.js|,|/abc/def.js|,|abc/def.js|,||,|/abc/def.js|,/abc/def.js|/abc/def.js|ab01234,/|/|a,/abc/def||ab01,/|/|a,/abc/def.js|/abc/def.js|ab01234,||,abc/def.js|abc/def.js|b01234,||,abc/def|/|b01,||,abc/def.js|abc/def.js|b01234,|/|,s|/abc/def.js|4,|/|,||,|/|,s|/abc/def.js|4,||,/abc/def.js|/abc/def.js|ab01234,/|/|a,/abc/def||ab01,/|/|a,/abc/def.js|/abc/def.js|ab01234,||,||,|abc/def.js|,|/abc/def.js|,|abc/def.js|,||,|/abc/def.js|,/abc/def.js|/abc/def.js|ab01234,/|/|a,/abc/def||ab01,/|/|a,/abc/def.js|/abc/def.js|ab01234,||,||,|abc/def.js|,|/abc/def.js|,|abc/def.js|,||,|/abc/def.js|,/abc/def.js|/abc/def.js|ab01234,/|/|a,/abc/def||ab01,/|/|a,/abc/def.js|/abc/def.js|ab01234,||,||,|abc/def.js|,|/abc/def.js|,|abc/def.js|,||,|/abc/def.js|,/abc/def.js|/abc/def.js|ab01234,/|/|a,/abc/def||ab01,/|/|a,/abc/def.js|/abc/def.js|ab01234,||","/abc/def.js","/abc/def.js","","","bc/def.js","ab","abc/def.js","/ab","/a","vo","bc/def.js","ab",true,true,"TypeError","TypeError","23","rue","rap","abc/def.js","TypeError","TypeError","5678901234",10,"5678901234!",55,4,true]`}})
}
