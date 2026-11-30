// Calls a compiler may inline, against the callee changing, throwing, recursing, reading arguments,
// capturing variables, and the stack being observed from inside it.
Error.stackTraceLimit = 100;
function add(a, b) { return a + b; }
function callAdd(x, y) { return add(x, y); }
var s = 0;
for (var i = 0; i < 4000; i++) s += callAdd(i, 1);
print("add", s);
add = function (a, b) { return a * b; };
print("patched", callAdd(6, 7));
add = function (a) { return arguments.length + "/" + a; };
print("arity", callAdd(1, 2));
add = Math.max;
print("builtin", callAdd(3, 9));
add = class { constructor() { this.k = 1; } };
try { callAdd(1, 2); } catch (e) { print("class", e.constructor.name); }
add = function* () { yield 1; };
print("generator", Object.prototype.toString.call(callAdd(1, 2)));
add = async function () { return 1; };
print("async", Object.prototype.toString.call(callAdd(1, 2)));
add = function (a, b) { return a - b; };
print("restored", callAdd(10, 3));

function thrower(i) { if (i % 1000 == 999) throw new RangeError("r" + i); return i; }
function viaThrower(i) { try { return thrower(i) + 1; } catch (e) { return e.message; } finally { s++; } }
var res = [];
for (var i = 0; i < 4000; i++) { var v = viaThrower(i); if (typeof v == "string") res.push(v); }
print("throw", res.join(), s);
function noCatch(i) { return thrower(i); }
function outerCatch(i) { try { return noCatch(i); } catch (e) { return e instanceof RangeError ? "range" : "other"; } }
var c = 0;
for (var i = 0; i < 4000; i++) if (outerCatch(i) == "range") c++;
print("rethrow", c);

function stackDepth() { return new Error().stack.split("\n").filter(function (l) { return /at /.test(l); }).length; }
function lvl1() { return stackDepth(); }
function lvl2() { return lvl1(); }
function lvl3() { return lvl2(); }
var depths = {};
for (var i = 0; i < 4000; i++) depths[lvl3() - stackDepth()] = 1;
print("stack", Object.keys(depths).join());
function names() { var st = new Error().stack.split("\n").map(function (l) { var m = /at (\w+)/.exec(l); return m ? m[1] : ""; }); return st.slice(1, 4).join(">"); }
function n1() { return names(); }
function n2() { return n1(); }
var nm;
for (var i = 0; i < 4000; i++) nm = n2();
print("names", nm);

function fact(n) { return n <= 1 ? 1 : n * fact(n - 1); }
function callFact(n) { return fact(n); }
for (var i = 0; i < 3000; i++) callFact(10);
print("recursion", callFact(10), callFact(20));
function fib(n) { return n < 2 ? n : fib(n - 1) + fib(n - 2); }
print("fib", fib(18));
function deep(n) { return n == 0 ? 0 : 1 + deep(n - 1); }
for (var i = 0; i < 300; i++) deep(100);
var overflow;
try { (function inf() { return inf() + 1; })(); } catch (e) { overflow = e.constructor.name; }
print("overflow", overflow, deep(500));

function usesThis() { return this === undefined ? "undef" : typeof this; }
function callThis(f, o) { return f.call(o); }
for (var i = 0; i < 3000; i++) callThis(usesThis, 1);
print("this", callThis(usesThis, 1), callThis(usesThis, null), callThis(usesThis, undefined), callThis(usesThis, "s"));
(function () { "use strict"; function st() { return this === undefined ? "undef" : typeof this; } function callSt(f, o) { return f.call(o); } for (var i = 0; i < 3000; i++) callSt(st, 1); print("strict this", callSt(st, 1), callSt(st, null), callSt(st, undefined)); })();

function defaults(a, b = a + 1, ...rest) { return a + "," + b + "," + rest.length; }
function callDef(x) { return defaults(x) + "|" + defaults(x, 5) + "|" + defaults(x, undefined, 1, 2); }
for (var i = 0; i < 3000; i++) callDef(i);
print("defaults", callDef(1));
function spread(f, args) { return f(...args); }
function three(a, b, c) { return [a, b, c].join("-"); }
for (var i = 0; i < 3000; i++) spread(three, [i, 2]);
print("spread", spread(three, [1, 2, 3, 4]), spread(three, []), spread(three, "ab"));

function counter() { var n = 0; return function () { return ++n; }; }
var c1 = counter(), c2 = counter();
function tick(f) { return f(); }
for (var i = 0; i < 4000; i++) { tick(c1); }
print("closures", tick(c1), tick(c2), tick(c1));
function selfRef() { return selfRef.calls = (selfRef.calls || 0) + 1; }
function callSelf() { return selfRef(); }
for (var i = 0; i < 3000; i++) callSelf();
print("calls", callSelf());

var objm = { v: 1, get: function () { return this.v; } };
function callMethod(o) { return o.get(); }
for (var i = 0; i < 3000; i++) callMethod(objm);
objm.get = function () { return "swapped" + this.v; };
print("method", callMethod(objm));
var other = { v: 2, get: objm.get };
print("shared", callMethod(other), callMethod({ v: 3, get() { return "own"; } }));
delete objm.get;
try { callMethod(objm); } catch (e) { print("missing", e.constructor.name); }
Object.prototype.get = function () { return "proto get"; };
print("protomethod", callMethod(objm));
delete Object.prototype.get;

function cb(arr, f) { var t = 0; for (var i = 0; i < arr.length; i++) t += f(arr[i], i); return t; }
var arr = [1, 2, 3, 4];
for (var i = 0; i < 2000; i++) cb(arr, function (x, i) { return x * i; });
print("callbacks", cb(arr, function (x) { return x; }), cb(arr, function (x, i) { arr.length = 2; return x; }));
print("map", [1, 2, 3].map(function (x) { return x * 2; }).join(), [3, 1, 2].sort(function (a, b) { return a - b; }).join());
var order = [];
[3, 1, 2].forEach(function (x) { order.push(x); });
for (var i = 0; i < 3000; i++) [1, 2, 3].reduce(function (a, b) { return a + b; }, 0);
print("reduce", order.join(), [1, 2, 3].reduce(function (a, b) { return a + b; }, 0));
