// A property site specialized to a receiver's entry at a fixed index, then the same object changed in
// place: the entry turned read-only, frozen, into an accessor and back, deleted and refilled, the
// object grown far past its first storage, made a dictionary; and receivers that only look plain.
function rd(o) { return o.x; }
function st(o, v) { o.x = v; return o.x; }
function stStrict(o, v) { "use strict"; o.x = v; return o.x; }
var o = { x: 1, y: 2 };
for (var i = 0; i < 3000; i++) { st(o, i); rd(o); stStrict(o, i); }
var out = [];
Object.defineProperty(o, "x", { writable: false });
out.push(st(o, 5), rd(o));
try { stStrict(o, 6); out.push("no throw"); } catch (e) { out.push(e.constructor.name); }
Object.defineProperty(o, "x", { get: function () { return "acc"; }, set: function (v) { out.push("set" + v); }, configurable: true });
out.push(rd(o), st(o, 7));
Object.defineProperty(o, "x", { value: 8, writable: true, enumerable: true, configurable: true });
out.push(rd(o), st(o, 9));
delete o.x;
out.push(rd(o), st(o, 10), Object.keys(o).join(""));
Object.freeze(o);
out.push(st(o, 11));
try { stStrict(o, 12); } catch (e) { out.push(e.constructor.name); }
print("inplace", out.join(","));

// Growth: a site reading the 10th property while the object gains a hundred more.
var big = {};
for (var k = 0; k < 10; k++) big["p" + k] = k;
function rd9(o) { return o.p9; }
function st9(o, v) { o.p9 = v; }
for (var i = 0; i < 3000; i++) { rd9(big); st9(big, i); }
for (var k = 10; k < 110; k++) big["p" + k] = k;
st9(big, "after");
print("grow", rd9(big), big.p109, Object.keys(big).length);
// Dictionary: many deletions under a hot site.
var dict = {};
for (var k = 0; k < 64; k++) dict["d" + k] = k;
function rdD(o) { return o.d40; }
for (var i = 0; i < 3000; i++) rdD(dict);
for (var k = 0; k < 40; k++) delete dict["d" + k];
dict.d40 = "dict";
print("dict", rdD(dict), Object.keys(dict).length);

// Prototype entries: deleted, refilled with another name at the same place, replaced by an accessor.
var P = { a: "pa", m: "pm", z: "pz" };
var objs = [];
for (var k = 0; k < 4; k++) objs.push(Object.create(P));
function rdm(o) { return o.m; }
for (var i = 0; i < 3000; i++) rdm(objs[i & 3]);
var pr = [rdm(objs[0])];
delete P.m; P.n = "pn";
pr.push(rdm(objs[1]));
P.m = "pm2";
pr.push(rdm(objs[2]));
Object.defineProperty(P, "m", { get: function () { return "pget"; }, configurable: true });
pr.push(rdm(objs[3]));
objs[0].m = "own";
pr.push(rdm(objs[0]), rdm(objs[1]));
Object.setPrototypeOf(objs[1], { m: "other" });
pr.push(rdm(objs[1]));
print("proto", pr.join(","));

// Receivers that only look plain at the site.
function rdLen(o) { return o.length; }
for (var i = 0; i < 3000; i++) rdLen({ length: i });
function F(a, b) {}
var ta = new Uint16Array(5);
print("lengths", rdLen([1, 2, 3]), rdLen(F), rdLen("abcd"), rdLen(new String("xy")), rdLen(ta), rdLen(arguments_of(1, 2, 3, 4)), rdLen({ length: "own" }), rdLen(Object.create({ length: "inh" })));
function arguments_of() { return arguments; }
function rdName(f) { return f.name; }
for (var i = 0; i < 3000; i++) rdName({ name: "n" });
print("names", rdName(F), rdName(function () {}), rdName(class Kls {}), rdName(F.bind(null)), rdName(Math.max), rdName({ name: 5 }));
function rdProto(f) { return typeof f.prototype; }
for (var i = 0; i < 3000; i++) rdProto({ prototype: 1 });
print("protos", rdProto(F), rdProto(() => 1), rdProto(class {}), rdProto(Math.max), rdProto(async function () {}), rdProto(function* () {}));
var g = this;
g.gx = 1;
function rdG(o) { return o.gx; }
for (var i = 0; i < 3000; i++) rdG(g);
g.gx = 2;
delete g.gx;
print("global", rdG(g), rdG(globalThis), rdG({ gx: 3 }));
var px = new Proxy({ x: "target" }, { get: function (t, k) { return "trap:" + String(k); } });
print("proxy", rd(px), rd(Object.create(px)), rd(new Proxy({ x: 1 }, {})));
function mapped(a) { function inner(o) { return o[0]; } var s = 0; for (var i = 0; i < 100; i++) s += inner(arguments); arguments[0] = 7; return s + "/" + inner(arguments) + "/" + a; }
print("arguments", mapped(1));
