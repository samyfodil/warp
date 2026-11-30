// Property loads and stores guarded by shape, against everything that changes the shape or what the
// load means after the function was compiled: added and deleted properties, key order, prototype
// swaps, defineProperty, freeze, class fields, dictionary-mode objects, numeric keys, symbols.
function rdx(o) { return o.x; }
function sum2(o) { return o.x + o.y; }
function wrx(o, v) { o.x = v; }

function mk(order) { var o = {}; for (var i = 0; i < order.length; i++) o[order[i]] = i + 1; return o; }
var A = mk(["x", "y"]), B = mk(["y", "x"]), C = mk(["x", "y", "z"]), D = mk(["z", "y", "x"]);
var s = 0;
for (var i = 0; i < 4000; i++) s += sum2(A);
print("mono", s);
print("poly", sum2(B), sum2(C), sum2(D), sum2(A), sum2(B));
for (var i = 0; i < 4000; i++) s += sum2(i & 1 ? A : B);
for (var i = 0; i < 4000; i++) { var t = i % 4; s += sum2(t == 0 ? A : t == 1 ? B : t == 2 ? C : D); }
print("megamorphic", s);

// deletion and re-adding
var d = { x: 1, y: 2 };
for (var i = 0; i < 3000; i++) sum2(d);
delete d.x;
print("deleted", String(rdx(d)), sum2(d), Object.keys(d).join());
d.x = 10;
print("readded", rdx(d), sum2(d), Object.keys(d).join());
delete d.y; d.y = 5; delete d.x; d.x = 7;
print("reorder", sum2(d), Object.keys(d).join());

// the load finds the property on the prototype, then the receiver gets its own
function Pt() {}
Pt.prototype.x = "proto";
var p = new Pt();
for (var i = 0; i < 3000; i++) rdx(p);
print("inherited", rdx(p));
p.x = "own";
print("shadowed", rdx(p));
delete p.x;
print("unshadowed", rdx(p));
Pt.prototype.x = "proto2";
print("protochanged", rdx(p));
Object.setPrototypeOf(p, { x: "other proto" });
print("swapped", rdx(p));
Object.setPrototypeOf(p, null);
print("null proto", String(rdx(p)));
var mid = Object.create({ x: "far" });
var leaf = Object.create(mid);
for (var i = 0; i < 3000; i++) rdx(leaf);
mid.x = "mid";
print("chain", rdx(leaf));
delete mid.x;
print("chain2", rdx(leaf));
Object.prototype.x = "object proto";
print("objectproto", rdx({}), rdx(leaf));
delete Object.prototype.x;
print("objectproto gone", String(rdx({})));

// a data property becomes an accessor, read-only, non-configurable
var q = { x: 1 };
for (var i = 0; i < 3000; i++) { wrx(q, i); rdx(q); }
Object.defineProperty(q, "x", { get: function () { return "getter"; }, set: function (v) { this._s = v; }, configurable: true });
print("accessor", rdx(q), (wrx(q, 5), q._s));
Object.defineProperty(q, "x", { value: 3, writable: false });
wrx(q, 9);
print("readonly", rdx(q), q.x);
var fz = { x: 1 };
for (var i = 0; i < 3000; i++) wrx(fz, i);
Object.freeze(fz);
wrx(fz, 100);
print("frozen", rdx(fz));
(function () { "use strict"; try { fz.x = 1; } catch (e) { print("strict frozen", e.constructor.name); } })();
var sl = Object.seal({ x: 1 });
wrx(sl, 4); delete sl.x;
print("sealed", rdx(sl), Object.isSealed(sl));
var ne = Object.preventExtensions({ y: 1 });
wrx(ne, 3);
print("nonext", rdx(ne), Object.keys(ne).join());

// dictionary-mode objects: many properties, many deletes
var big = {};
for (var i = 0; i < 300; i++) big["k" + i] = i;
big.x = "big";
for (var i = 0; i < 3000; i++) rdx(big);
for (var i = 0; i < 300; i += 2) delete big["k" + i];
print("dict", rdx(big), Object.keys(big).length);
delete big.x; big.x = "again";
print("dict2", rdx(big));

// numeric-like and symbol keys do not collide with named ones
var ks = { x: 1, 1: "one", [Symbol.iterator]: "sym" };
for (var i = 0; i < 3000; i++) rdx(ks);
ks[2] = "two"; ks[0] = "zero";
print("order", Object.keys(ks).join(), rdx(ks));

// class fields, private names, getters on prototypes, instances of different classes at one site
class K1 { x = 1; y = 2; }
class K2 { y = 2; x = 3; }
class K3 { #x = 4; get x() { return this.#x; } }
class K4 extends K1 { z = 9; }
for (var i = 0; i < 3000; i++) { rdx(new K1()); }
print("classes", rdx(new K1()), rdx(new K2()), rdx(new K3()), rdx(new K4()), rdx(new K1()));
var kk = [new K1(), new K2(), new K3(), new K4()];
var ss = 0;
for (var i = 0; i < 4000; i++) ss += rdx(kk[i & 3]);
print("classmix", ss);
Object.defineProperty(K1.prototype, "x", { get() { return "getter on proto"; }, configurable: true });
print("fieldshadow", rdx(new K1()), rdx(new K4()));

// the same shape reached by different transition paths, and a shape that transitions after the load
function Mk(a) { this.x = a; this.y = a + 1; }
function Mk2(a) { this.y = a + 1; this.x = a; }
var mm = [];
for (var i = 0; i < 3000; i++) mm.push(i & 1 ? new Mk(i) : new Mk2(i));
var t = 0;
for (var r = 0; r < 3; r++) for (var i = 0; i < mm.length; i++) t += sum2(mm[i]);
print("paths", t);
for (var i = 0; i < mm.length; i += 3) mm[i].w = 1;
for (var i = 0; i < mm.length; i += 5) delete mm[i].y;
t = 0;
for (var i = 0; i < mm.length; i++) t += isNaN(sum2(mm[i])) ? -1 : sum2(mm[i]);
print("after", t);

// stores that add, stores through setters in the chain, stores to non-writable inherited
var base = {};
Object.defineProperty(base, "x", { value: 1, writable: false });
var derived = Object.create(base);
for (var i = 0; i < 3000; i++) wrx(derived, i);
print("inheritedReadonly", rdx(derived), Object.keys(derived).length);
var withSetter = Object.create({ set x(v) { this._viaSetter = v; } });
for (var i = 0; i < 3000; i++) wrx(withSetter, i);
print("setterInChain", withSetter._viaSetter, Object.keys(withSetter).join());
var st = Object.create(null);
for (var i = 0; i < 3000; i++) wrx(st, i);
print("nullproto", rdx(st));
