// Functions re-entered through builtins, getters, proxies and callbacks while activations of them are
// live lower on the stack, so a tier that installs new code for a function does it under its own
// running frames, frames parked in Go, suspended generators and pending async functions.
function viaForEach(n) { if (n === 0) return 1; var s = 0; [1, 2].forEach(function (x) { s += x * viaForEach(n - 1); }); return s + n; }
function viaMap(n) { return n === 0 ? [0] : [n].concat([1, 2].map(function (x) { return viaMap(n - 1).length + x; })); }
function viaSort(n) { var a = [3, 1, 2]; a.sort(function (x, y) { if (n > 0 && x === 3) viaSort(n - 1); return x - y; }); return a.join("") + n; }
function viaReplace(n) { return "a-b".replace(/[ab]/g, function (m) { return n > 0 ? viaReplace(n - 1) : m.toUpperCase(); }); }
function viaJSON(n) { return JSON.stringify({ k: n }, function (key, v) { return key === "k" && v > 0 ? viaJSON(v - 1) : v; }); }
function viaGetter(n) { var o = { get g() { return n > 0 ? viaGetter(n - 1) + 1 : 0; } }; return o.g; }
function viaProxy(n) { var p = new Proxy({}, { get: function (t, k) { return n > 0 ? viaProxy(n - 1) + 2 : 0; } }); return p.anything; }
function viaToString(n) { var o = { toString: function () { return n > 0 ? "<" + viaToString(n - 1) + ">" : "."; } }; return "" + o; }
function viaReflect(n) { return n > 0 ? Reflect.apply(viaReflect, null, [n - 1]) * 2 : 1; }
function viaBound(n) { var b = viaBound.bind(null); return n > 0 ? b(n - 1) + 3 : 0; }
function viaCall(n) { return n > 0 ? viaCall.call(null, n - 1) + viaCall.apply(null, [n - 1]) : 1; }
function viaArrayFrom(n) { return Array.from({ length: 2 }, function (_, i) { return n > 0 ? viaArrayFrom(n - 1) + i : i; }).reduce(function (a, b) { return a + b; }); }
function viaReduce(n) { return [1, 2, 3].reduce(function (acc, x) { return acc + (n > 0 ? viaReduce(n - 1) : x); }, 0); }
function viaFindIndex(n) { return [5, 6, 7].findIndex(function (x) { return n > 0 ? viaFindIndex(n - 1) >= 0 && x === 6 : x === 7; }); }
var fns = [viaForEach, viaMap, viaSort, viaReplace, viaJSON, viaGetter, viaProxy, viaToString, viaReflect, viaBound, viaCall, viaArrayFrom, viaReduce, viaFindIndex];
for (var r = 0; r < 3; r++) {
  var line = [];
  for (var i = 0; i < fns.length; i++) line.push(String(fns[i](4 + r)));
  print("r" + r, line.join(" | "));
}

// A generator suspended in a loop across many calls to the functions it calls; an async function
// pending across them.
function work(x) { return x * 2 + 1; }
function* gen() { var s = 0; for (var i = 0; i < 200; i++) { s += work(i); yield s; } return s; }
var g = gen(), first = g.next().value;
for (var i = 0; i < 3000; i++) work(i);
var rest = 0;
for (var v of g) rest = v;
print("gen", first, rest);
async function pending(n) { var s = 0; for (var i = 0; i < n; i++) { s += work(i); await null; } return s; }
var p = pending(100);
for (var i = 0; i < 3000; i++) work(i);
p.then(function (v) { print("async", v); });

// A loop that calls itself recursively mid-iteration, so outer activations sit at a back edge.
function nest(d) { var s = 0; for (var i = 0; i < 50; i++) { s += i; if (i === 25 && d > 0) s += nest(d - 1); } return s; }
print("nest", nest(6));
// Exceptions crossing frames of code installed while they were live.
function thrower(n) { if (n === 0) throw new RangeError("bottom"); try { return thrower(n - 1); } finally { work(n); } }
function catcher(n) { try { return thrower(n); } catch (e) { return e.message + n; } }
for (var i = 0; i < 50; i++) catcher(i % 7);
print("throw", catcher(30));
