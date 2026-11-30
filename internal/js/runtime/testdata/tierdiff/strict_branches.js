// Branches on === and !== (and switch, which compares strictly) against constants of every kind, fed
// values of every kind after the site saw only small int32s: a tier speculating on the compared
// value's kind must deoptimize when the speculation fails, never take an edge.
function eq8(x) { if (x === 8) { return "T"; } return "F"; }
function ne8(x) { if (x !== 8) { return "T"; } return "F"; }
function eqH(x) { if (x === 0.5) return "T"; return "F"; }
function eqS(x) { if (x === "8") return "T"; return "F"; }
function eqU(x) { if (x === undefined) return "T"; if (x === null) return "N"; return "F"; }
function eqB(x) { if (x === true) return "T"; if (x === false) return "f"; return "F"; }
function eqZ(x) { if (x === 0) return "T"; return "F"; }
function eqVar(x, y) { if (x === y) return "T"; return "F"; }
function cnt(x) { var n = 0; for (var i = 0; i < 4; i++) { if (x === i) n += 10; else n++; } return n; }
function sw(x) { switch (x) { case 1: return "one"; case 8: return "eight"; case "8": return "s8"; case 0.5: return "half"; case undefined: return "undef"; case null: return "null"; default: return "dflt"; } }
var fs = [eq8, ne8, eqH, eqS, eqU, eqB, eqZ, cnt, sw];
for (var r = 0; r < 300; r++) for (var j = 0; j < fs.length; j++) fs[j](r & 7);
for (var r = 0; r < 300; r++) eqVar(r & 3, 2);
var vals = [8, 1, 0, -0, 0.5, 8.5, NaN, "8", "x", undefined, null, true, false, 8n, {}, [8], Symbol.iterator, 2147483648, -1];
var lines = [];
for (var i = 0; i < vals.length; i++) {
  var v = vals[i], row = [];
  for (var j = 0; j < fs.length; j++) row.push(fs[j](v));
  row.push(eqVar(v, 8), eqVar(8, v), eqVar(v, v), eqVar(v, "8"), eqVar(v, NaN));
  lines.push(i + ":" + row.join(","));
}
print(lines.join("\n"));

