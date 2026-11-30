// Stack traces taken in and through hot code: thrown and captured, from frames that entered the hot
// code at their call, moved onto it at a loop back edge, or run inside a try. The lines and columns
// must not depend on the tier (no node golden: node's file names differ).
function where() { return new Error("w").stack.split("\n").slice(1, 5).map(function (l) { return l.trim(); }).join(" | "); }
function leaf(i) { if (i < 0) throw new TypeError("neg " + i); return i; }
function mid(i) {
  var x = leaf(i);
  return x + 1;
}
function loopy(n, at) {
  var s = 0, st = "";
  for (var i = 0; i < n; i++) {
    s += mid(i);
    if (i === at) st = where();
  }
  return [s, st];
}
for (var k = 0; k < 5; k++) loopy(10, -1);
print("captured", loopy(3000, 2999)[1]);
print("capturedEarly", loopy(3000, 3)[1]);

function thrower(n) {
  for (var i = n; i > -5; i--) {
    try {
      mid(i);
    } catch (e) {
      return e.stack.split("\n").slice(0, 4).map(function (l) { return l.trim(); }).join(" | ");
    }
  }
}
for (var k = 0; k < 5; k++) thrower(3);
print("thrown", thrower(3000));

function rethrow(i) {
  try {
    return mid(i);
  } catch (e) {
    e.message += " (rethrown)";
    throw e;
  }
}
function outer(n) {
  var c = 0;
  for (var i = 0; i < n; i++) {
    try { c += rethrow(i === n - 1 ? -1 : i); } catch (e) { return e.message + " @ " + e.stack.split("\n").slice(1, 4).map(function (l) { return l.trim(); }).join(" | "); }
  }
  return c;
}
for (var k = 0; k < 5; k++) outer(5);
print("rethrow", outer(3000));

var o = {
  get g() { return where(); },
  m: function () { return this.g; },
};
var last;
for (var k = 0; k < 3000; k++) last = o.m();
print("getter", last);

class K { constructor(i) { this.s = i > 2990 ? where() : ""; } static make(i) { return new K(i); } }
var ks;
for (var k = 0; k < 3000; k++) ks = K.make(k).s;
print("ctor", ks);

function cb(f) { return [1, 2, 3].map(f)[2]; }
var cs;
for (var k = 0; k < 2000; k++) cs = cb(function (x) { return x === 3 && k === 1999 ? where() : x; });
print("callback", cs);

function deepThrow(d) { if (d === 0) return null.x; return deepThrow(d - 1); }
for (var k = 0; k < 2000; k++) {
  try { deepThrow(k % 5); } catch (e) { if (k === 1999) print("deep", e.constructor.name, e.stack.split("\n").length, e.stack.split("\n").slice(1, 3).map(function (l) { return l.trim(); }).join(" | ")); }
}
