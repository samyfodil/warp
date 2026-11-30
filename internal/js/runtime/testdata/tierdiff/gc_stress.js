// tierdiff: gcstress. Short programs whose values live across allocations, calls and throws, run with
// the collector at every safe point on every tier: what a value kept only in a register would lose.
function Pt(x, y) { this.x = x; this.y = y; }
function mk(i) { return new Pt(i, { s: "v" + i }); }
function sumPts(n) {
  var keep = mk(-1), s = 0, str = "";
  for (var i = 0; i < n; i++) {
    var p = mk(i);
    s += p.x + keep.x;
    str = p.y.s + str.slice(0, 20);
  }
  return s + ":" + str + ":" + keep.y.s;
}
print("pts", sumPts(150));

function throwsObj(i) { if (i % 37 === 36) throw { at: i, data: [i, "x" + i] }; return [i]; }
function catcher(n) {
  var got = [], live = { tag: "live" };
  for (var i = 0; i < n; i++) {
    try { got.push(throwsObj(i)[0]); } catch (e) { got.push(e.data[1] + live.tag); }
  }
  return got.slice(30, 40).join(",") + "/" + got.length;
}
print("catch", catcher(120));

var log = [];
var acc = { _v: [1], get v() { var a = this._v.concat([this._v.length]); this._v = a; return a.length; }, set v(x) { log.push("s" + x); } };
function useAcc(n) { var t = 0; for (var i = 0; i < n; i++) { t += acc.v; if (i % 25 === 0) acc.v = i; } return t; }
print("acc", useAcc(100), log.join(""));

function kindFlip(n) {
  var x = 0, o = { k: 1 };
  for (var i = 0; i < n; i++) {
    if (i === 40) x = x + 0.5;
    if (i === 80) x = "s" + x;
    if (i === 120) x = [x];
    x = (typeof x === "string") ? x.slice(0, 8) + i % 10 : (Array.isArray(x) ? x.concat(i).slice(-3) : x + o.k);
  }
  return String(x);
}
print("flip", kindFlip(160));

function* gen(n) { var hold = { a: [1, 2, 3] }; for (var i = 0; i < n; i++) yield hold.a.concat(i).length + i; }
var gs = 0;
for (var v of gen(100)) gs += v;
print("gen", gs);

function closures(n) { var fs = []; for (let i = 0; i < n; i++) { let o = { i: i, s: "c" + i }; fs.push(function () { return o.s + o.i; }); } return fs.map(function (f) { return f(); }).slice(-3).join(); }
print("closures", closures(100));

function deep(n, acc) { if (n === 0) return acc.join("").length; return deep(n - 1, acc.concat(["n" + n])); }
print("deep", deep(60, []));

var arr = [];
function fill(n) { for (var i = 0; i < n; i++) { arr.push(i % 3 ? { i: i } : i * 0.5); if (i % 10 === 0) arr.length = arr.length >> 1; } return arr.length; }
print("fill", fill(200), JSON.stringify(arr.slice(0, 4)));

var m = new Map();
function mapWork(n) { for (var i = 0; i < n; i++) { m.set("k" + (i % 17), { v: i }); if (i % 5 === 0) m.delete("k" + (i % 7)); } var s = 0; m.forEach(function (v) { s += v.v; }); return s + ":" + m.size; }
print("map", mapWork(200));

var order = [];
async function step(i) { var o = { i: i }; await null; return o.i * 2; }
async function runSteps(n) { var s = 0; for (var i = 0; i < n; i++) s += await step(i); order.push(s); }
runSteps(50).then(function () { print("async", order.join()); });

function strs(n) { var s = ""; for (var i = 0; i < n; i++) { s += String.fromCharCode(65 + i % 26); if (s.length > 30) s = s.slice(5) + s.slice(0, 2); } return s; }
print("strs", strs(300));
