// Call sites a specializing tier makes direct: the callee changing to another closure of the same
// code, to a bound function, a builtin, a class, a generator or an async function; arity mismatches;
// this in plain and method calls; and a method load fused with its call.
function mkAdder(k) { return function (x) { return x + k; }; }
var a1 = mkAdder(1), a2 = mkAdder(1000);
function call1(f, x) { return f(x); }
var s = 0;
for (var i = 0; i < 3000; i++) s += call1(a1, i);
print("sameCode", s, call1(a2, 1), call1(a1, 1), call1(mkAdder(-5), 0));
var flip = 0;
for (var i = 0; i < 3000; i++) flip += call1(i & 1 ? a1 : a2, 0);
print("alternate", flip);

function callBound(f) { return f(2); }
function mul(a, b) { return (this && this.base || 0) + a * b; }
for (var i = 0; i < 3000; i++) callBound(mul.bind(null, i));
print("bound", callBound(mul.bind(null, 7)), callBound(mul.bind({ base: 100 }, 3)), callBound(mul.bind(null, 1, 9)));

function callAny(f, x, y) { return f(x, y); }
for (var i = 0; i < 3000; i++) callAny(Math.max, i, 5);
print("builtins", callAny(Math.max, 1, 2), callAny(Math.min, 1, 2), callAny(parseInt, "ff", 16), callAny(String.fromCharCode, 65, 66), callAny(Array, 2, 3).length, callAny(Object, 1, 2) instanceof Number, callAny(Number, "7", 0), callAny(Boolean, 0, 1), callAny(Symbol, "d", 0).toString());
try { callAny(class C {}, 1, 2); } catch (e) { print("class", e.constructor.name); }
function* gen(a, b) { yield a; yield b; }
print("generator", [...callAny(gen, 1, 2)].join());
async function asy(a, b) { return a + b; }
callAny(asy, 1, 2).then(function (v) { print("async", v); });
var arrow = (a, b) => [a, b, typeof this];
print("arrow", callAny(arrow, 1, 2).join());

// Arity: missing, extra, arguments, rest and defaults behind one hot site.
function none() { return arguments.length; }
function one(a) { return a; }
function three(a, b, c) { return [a, b, c].join("|"); }
function restf(...r) { return r.length; }
function deff(a, b = 9) { return a + b; }
function argsf() { return Array.prototype.slice.call(arguments).join("+"); }
var fs = [none, one, three, restf, deff, argsf];
var res = [];
for (var r = 0; r < 500; r++) for (var j = 0; j < fs.length; j++) { var v = callAny(fs[j], r, 1); if (r === 499) res.push(v); }
print("arity", res.join(" ; "));
print("arity2", one(), three(1), three(1, 2, 3, 4), deff(1), deff(1, undefined), deff(1, null), restf(), argsf(1, 2, 3));

// this: plain calls of methods, method calls, call/apply with primitives, sloppy vs strict.
var obj = { v: 1, m: function () { return this === obj ? "obj" : this === globalThis ? "global" : typeof this; }, sm: function () { "use strict"; return this === undefined ? "undef" : typeof this; } };
function plain(f) { return f(); }
function method(o) { return o.m() + "/" + o.sm(); }
var tt = [];
for (var i = 0; i < 3000; i++) { plain(obj.m); method(obj); }
tt.push(plain(obj.m), plain(obj.sm), method(obj), method({ m: obj.m, sm: obj.sm }), obj.m.call(5), obj.sm.call(5), (0, obj.m)(), (obj.m)());
print("this", tt.join(","));

// A method load fused with its call: the method replaced, deleted, turned into a getter, on primitives.
var proto = { greet: function () { return "hi " + this.n; } };
function greetAll(arr) { var out = ""; for (var i = 0; i < arr.length; i++) out += arr[i].greet().length; return out.length; }
var people = [];
for (var i = 0; i < 100; i++) { var p = Object.create(proto); p.n = "p" + i; people.push(p); }
for (var r = 0; r < 30; r++) greetAll(people);
var log = [];
function greetOne(o) { return o.greet(); }
for (var i = 0; i < 3000; i++) greetOne(people[i % 100]);
log.push(greetOne(people[0]));
proto.greet = function () { return "hello " + this.n; };
log.push(greetOne(people[0]));
Object.defineProperty(proto, "greet", { get: function () { var self = this; return function () { return "getter " + self.n; }; }, configurable: true });
log.push(greetOne(people[1]));
people[2].greet = function () { return "own"; };
log.push(greetOne(people[2]));
delete proto.greet;
try { greetOne(people[3]); } catch (e) { log.push(e.constructor.name); }
String.prototype.greet = function () { return "str " + this.length; };
log.push(greetOne("abc"));
Number.prototype.greet = function () { "use strict"; return typeof this; };
log.push(greetOne(5));
delete String.prototype.greet; delete Number.prototype.greet;
try { greetOne(null); } catch (e) { log.push(e.constructor.name); }
print("fused", log.join(","));

// Recursion through a direct call site whose callee binding changes mid-recursion.
function rec(n) { if (n === 0) return 0; if (n === 50) { var old = rec; rec = function (m) { rec = old; return 1000 + old(m); }; } return 1 + rec(n - 1); }
for (var i = 0; i < 10; i++) rec(10);
print("rebind", rec(100), rec(10));

// new at hot sites: constructor changing, returning primitives / objects, new.target, derived classes.
function make(C, x) { return new C(x); }
function F1(x) { this.x = x; }
function F2(x) { this.y = x; return 5; }
function F3(x) { return { z: x }; }
class D extends F1 { constructor(x) { super(x * 2); this.d = new.target === D; } }
var made = [];
for (var i = 0; i < 3000; i++) make(i & 1 ? F1 : F2, i);
made.push(JSON.stringify(make(F1, 1)), JSON.stringify(make(F2, 2)), JSON.stringify(make(F3, 3)), JSON.stringify(make(D, 4)), make(Date, 0).getTime(), make(Array, 3).length, make(Map, [[1, 2]]).size, make(Boolean, 0).valueOf());
try { make(arrow, 1); } catch (e) { made.push(e.constructor.name); }
try { make(Math.max, 1); } catch (e) { made.push(e.constructor.name); }
print("new", made.join(" "));
