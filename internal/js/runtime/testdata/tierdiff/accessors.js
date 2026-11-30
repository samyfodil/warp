// Getters and setters at hot sites: own, inherited, changing the receiver, throwing, and turning into
// data properties mid-loop.
var calls = 0;
var o = { _v: 1, get v() { calls++; return this._v; }, set v(x) { this._v = x * 2; } };
function rd(o) { return o.v; }
function wr(o, x) { o.v = x; }
var s = 0;
for (var i = 0; i < 3000; i++) { wr(o, i); s += rd(o); }
print("own", s, calls, o._v);

function P() {}
Object.defineProperty(P.prototype, "w", { get: function () { return this.k * 3; }, set: function (x) { this.k = x + 1; }, configurable: true });
var p = new P();
s = 0;
for (var i = 0; i < 3000; i++) { p.w = i; s += p.w; }
print("inherited", s);
Object.defineProperty(P.prototype, "w", { value: 5, writable: true, configurable: true });
print("toData", p.w, (p.w = 8, p.w), P.prototype.w, Object.keys(p).join());

// A getter that changes the receiver's layout on every call.
var grow = { n: 0, get g() { this["k" + this.n] = this.n; return this.n++; } };
function rdg(o) { return o.g; }
s = 0;
for (var i = 0; i < 500; i++) s += rdg(grow);
print("grow", s, Object.keys(grow).length);

// A getter that throws once.
var bomb = { get b() { if (++this.c === 1500) throw new TypeError("boom"); return this.c; }, c: 0 };
function rdb(o) { return o.b; }
var caught = 0;
s = 0;
for (var i = 0; i < 3000; i++) { try { s += rdb(bomb); } catch (e) { caught++; print("bomb", e.message, i); } }
print("bombsum", s, caught);

// Getter installed on an object a site read as data, then removed again.
var d = { x: 1 };
function rdx(o) { return o.x; }
var trace = [];
for (var i = 0; i < 3000; i++) {
  if (i === 1000) Object.defineProperty(d, "x", { get: function () { return "got"; }, configurable: true });
  if (i === 2000) Object.defineProperty(d, "x", { value: 3, writable: true, enumerable: true, configurable: true });
  if (i % 999 === 0) trace.push(rdx(d));
}
print("flip", trace.join(","));

// Setters with a hot loop: setter on the proto chain blocks a store transition.
var log = 0;
var base = { set z(v) { log += v; } };
function mk() { return Object.create(base); }
for (var i = 0; i < 3000; i++) { var m = mk(); m.z = 1; }
print("protoSetter", log, Object.keys(mk()).length);

// Class accessors and static accessors, with super.
class C { #p = 0; get p() { return this.#p; } set p(v) { this.#p = v; } static get s() { return "S"; } }
class D extends C { get p() { return super.p + 100; } set p(v) { super.p = v * 2; } }
var dd = new D();
s = 0;
for (var i = 0; i < 3000; i++) { dd.p = i; s += dd.p; }
print("class", s, D.s, C.s);
try { C.prototype.p; } catch (e) { print("brand", e.constructor.name); }

// Object.defineProperty getters on arrays and indexes.
var arr = [1, 2, 3];
Object.defineProperty(arr, 1, { get: function () { return 20; } });
function idx(a, i) { return a[i]; }
s = 0;
for (var i = 0; i < 3000; i++) s += idx(arr, i % 3);
print("arrGetter", s);
var proto = [];
Object.defineProperty(Array.prototype, 5, { get: function () { return "fromproto"; }, configurable: true });
var holey = [0, 1, 2, , 4];
holey.length = 7;
print("holeProto", idx(holey, 5), idx(holey, 3), idx([], 5));
delete Array.prototype[5];
print("holeProto2", idx(holey, 5));

// Getter on a primitive's prototype.
Object.defineProperty(Number.prototype, "twice", { get: function () { return this * 2; }, configurable: true });
function tw(n) { return n.twice; }
s = 0;
for (var i = 0; i < 3000; i++) s += tw(i);
print("primGetter", s);
Object.defineProperty(String.prototype, "first", { get: function () { "use strict"; return typeof this + this[0]; }, configurable: true });
print("strGetter", "abc".first);

// Proxy at a site that was monomorphic on plain objects.
function rdy(o) { return o.y; }
for (var i = 0; i < 3000; i++) rdy({ y: i });
var px = new Proxy({ y: 1 }, { get: function (t, k, r) { return k === "y" ? "trapped" : t[k]; } });
print("proxy", rdy(px), rdy({ y: 2 }), rdy(Object.create(px)));
