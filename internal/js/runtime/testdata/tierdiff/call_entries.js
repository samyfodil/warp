// tierdiff: gcstress. Calls through the functions' call entries (docs/77): fewer, as many and more
// arguments than parameters, parameters past the entry's reach, sloppy and strict this, closures of
// one function, registers the collector sees before the callee writes them, deep recursion.
function three(a, b, c) { return [a, b, c].map(function (x) { return x === undefined ? "u" : String(x); }).join(","); }
print("arity", three(), three(1), three(1, 2), three(1, 2, 3), three(1, 2, 3, 4, 5));

function none() { return "none"; }
print("zero", none(), none(1, 2));

function wide(a0, a1, a2, a3, a4, a5, a6, a7, a8, a9, b0, b1, b2, b3, b4, b5, b6, b7, b8, b9,
  c0, c1, c2, c3, c4, c5, c6, c7, c8, c9, d0, d1) {
  return [a0, b5, c9, d0, d1].map(function (x) { return x === undefined ? "u" : x; }).join(",");
}
print("wide", wide(1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16), wide.length);

function sloppyThis() { return this === globalThis ? "global" : typeof this; }
function strictThis() { "use strict"; return this === undefined ? "undef" : typeof this; }
var o = { s: sloppyThis, t: strictThis };
print("this", sloppyThis(), strictThis(), o.s(), o.t());

function adder(k) { return function (x, y) { return k + x + (y === undefined ? 0 : y); }; }
var add1 = adder(1), add10 = adder(10);
var sum = 0;
for (var i = 0; i < 200; i++) sum += add1(i) + add10(i, 1);
print("closures", sum);

function temps(a, b) {
  var p = { v: a }, q = [b, a], r = "s" + a, t = { w: q };
  var u = p.v + q.length + r.length + t.w[0];
  return u;
}
var acc = 0;
for (var j = 0; j < 300; j++) acc += temps(j, j * 2);
print("temps", acc);

function down(n, a, b) { return n === 0 ? (b === undefined ? "end" : "bad") : down(n - 1, a); }
print("recurse", down(2000, 1, 2));

function rest() { return arguments.length; }
function restP(a, ...more) { return a + more.length; }
print("generic", rest(1, 2, 3), restP(1, 2, 3, 4));
