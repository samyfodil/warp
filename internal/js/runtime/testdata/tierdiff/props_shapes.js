// Property sites going monomorphic, polymorphic and megamorphic, and guards failing after the shapes
// or prototypes they checked change.
function getX(o) { return o.x; }
function setX(o, v) { o.x = v; return o; }
function getXY(o) { return o.x + o.y; }

function Pt(x, y) { this.x = x; this.y = y; }
var mono = [];
for (var i = 0; i < 100; i++) mono.push(new Pt(i, i * 2));
var s = 0;
for (var r = 0; r < 30; r++) for (var i = 0; i < 100; i++) s += getX(mono[i]) + getXY(mono[i]);
print("mono", s);

// Polymorphic: 2-4 layouts at one site.
var poly = [{ x: 1 }, { y: 2, x: 3 }, { z: 0, y: 1, x: 5 }, { w: 0, z: 0, y: 1, x: 7 }];
s = 0;
for (var i = 0; i < 4000; i++) s += getX(poly[i & 3]);
print("poly", s);

// Megamorphic: many layouts, including dictionary-mode and missing x.
var mega = [];
for (var k = 0; k < 40; k++) {
  var o = {};
  o["p" + k] = k;
  if (k % 3) o.x = k;
  if (k % 7 === 0) { o.tmp = 1; delete o.tmp; }
  mega.push(o);
}
mega.push(Object.create(null));
mega.push(Object.create({ x: "proto" }));
mega.push([1, 2, 3]);
mega.push("str");
mega.push(42);
mega.push(function x() {});
s = "";
for (var r = 0; r < 60; r++) for (var i = 0; i < mega.length; i++) { var v = getX(mega[i]); if (r === 59) s += typeof v === "function" ? "f" : v === undefined ? "u" : v; }
print("mega", s);

// Stores: transitions, existing, then frozen / non-writable / setter in proto.
var objs = [];
for (var i = 0; i < 3000; i++) objs.push(setX({ a: i }, i));
print("store", objs[2999].x, Object.keys(objs[5]).join(","));
var fr = Object.freeze({ x: 1 });
setX(fr, 2);
print("frozen", fr.x);
var nw = {}; Object.defineProperty(nw, "x", { value: 9, writable: false });
setX(nw, 3);
print("nonwritable", nw.x);
var log = [];
var withSetter = Object.create({ set x(v) { log.push("set " + v); } });
setX(withSetter, 4);
print("protoSetter", log.join(";"), Object.keys(withSetter).length);
var ne = Object.preventExtensions({ y: 1 });
setX(ne, 5);
print("nonext", ne.x, "x" in ne);
"use strict";
function setXStrict(o, v) { "use strict"; o.x = v; }
for (var i = 0; i < 3000; i++) setXStrict({ x: 0 }, i);
try { setXStrict(fr, 1); print("strict frozen no throw"); } catch (e) { print("strict frozen", e.constructor.name); }
try { setXStrict(ne, 1); print("strict nonext no throw"); } catch (e) { print("strict nonext", e.constructor.name); }

// Prototype guard: a method found on the prototype, then shadowed, replaced, deleted, re-parented.
function Animal(n) { this.n = n; }
Animal.prototype.speak = function () { return this.n + ":a"; };
function talk(o) { return o.speak(); }
var cat = new Animal("cat");
var out = [];
for (var i = 0; i < 3000; i++) talk(cat);
out.push(talk(cat));
Animal.prototype.speak = function () { return this.n + ":b"; };
out.push(talk(cat));
cat.speak = function () { return "own"; };
out.push(talk(cat));
delete cat.speak;
out.push(talk(cat));
Object.setPrototypeOf(cat, { speak: function () { return "reparented"; } });
out.push(talk(cat));
Object.setPrototypeOf(cat, Animal.prototype);
out.push(talk(cat));
delete Animal.prototype.speak;
Object.prototype.speak = function () { return "objproto"; };
out.push(talk(cat));
delete Object.prototype.speak;
try { talk(cat); } catch (e) { out.push(e.constructor.name); }
print("protoGuard", out.join(" | "));

// A proto getter installed mid-loop at a site that loaded a data property from the proto.
function Base() {}
Base.prototype.k = 1;
function getK(o) { return o.k; }
var b = new Base();
var sum = 0;
for (var i = 0; i < 3000; i++) {
  if (i === 1500) Object.defineProperty(Base.prototype, "k", { get: function () { return 100; }, configurable: true });
  if (i === 2500) Object.defineProperty(Base.prototype, "k", { value: 7, writable: true, configurable: true });
  sum += getK(b);
}
print("protoGetter", sum);

// Holder deep in the chain; an intermediate object gains the name.
var top = { deep: "top" }, mid = Object.create(top), low = Object.create(mid), leaf = Object.create(low);
function getDeep(o) { return o.deep; }
var seen = [];
for (var i = 0; i < 3000; i++) {
  if (i === 1000) mid.deep = "mid";
  if (i === 2000) low.deep = "low";
  if (i === 2999) delete low.deep;
  if (i % 500 === 0 || i === 2999) seen.push(getDeep(leaf));
}
seen.push(getDeep(leaf));
print("deep", seen.join(","));

// The same site sees an object, then a primitive of each kind.
function len(o) { return o.length; }
for (var i = 0; i < 3000; i++) len([1, 2]);
print("len", len("abcd"), len([1]), len({ length: "L" }), len(function (a, b) {}), len(new Uint8Array(3)), len(arguments_like()));
function arguments_like() { return arguments; }
try { len(null); } catch (e) { print("lenNull", e.constructor.name); }
try { len(undefined); } catch (e) { print("lenUndef", e.constructor.name); }

// Computed keys: integer, string, symbol, numeric strings at one site.
function getK2(o, k) { return o[k]; }
var sym = Symbol("s");
var ko = { a: 1, 2: "two", [sym]: "sym", "1.5": "onehalf", "-1": "neg" };
for (var i = 0; i < 3000; i++) getK2(ko, "a");
print("computed", getK2(ko, "a"), getK2(ko, 2), getK2(ko, "2"), getK2(ko, sym), getK2(ko, 1.5), getK2(ko, -1), getK2(ko, "b"), getK2(ko, { toString() { return "a"; } }));

// Deleting and re-adding properties during a hot loop over the same object.
var dobj = { p: 1, q: 2, r: 3 };
function readPQR(o) { return (o.p || 0) + (o.q || 0) * 10 + (o.r || 0) * 100; }
var trace = [];
for (var i = 0; i < 3000; i++) {
  if (i === 1000) delete dobj.q;
  if (i === 1500) dobj.q = 5;
  if (i === 2000) { delete dobj.p; delete dobj.r; }
  if (i === 2500) dobj.r = 9;
  if (i % 500 === 0) trace.push(readPQR(dobj));
}
print("deleteReadd", trace.join(","), readPQR(dobj), Object.keys(dobj).join(""));
