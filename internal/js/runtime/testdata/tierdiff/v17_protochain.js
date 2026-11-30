// Loads of properties held on prototypes (methods, getters, constants) at hot sites, against every
// change to the chain: the holder's property replaced, deleted or turned into an accessor, an object
// inserted into the chain, the receiver's own property added, a Proxy or an exotic object in the chain,
// super property access, classes extended after instances exist.
class A { m() { return "A.m"; } get g() { return "A.g"; } static s() { return "A.s"; } }
class B extends A { }
class C extends B { }
class D extends C { m() { return "D.m>" + super.m(); } get g() { return "D.g>" + super.g; } }
var objs = [new A(), new B(), new C(), new D()];
function callm(o) { return o.m(); }
function getg(o) { return o.g; }
var out = [];
for (var i = 0; i < 4000; i++) { out.push(callm(objs[i & 3])); out.push(getg(objs[i & 3])); }
print("base", out.slice(0, 8).join());
A.prototype.m = function () { return "A.m2"; };
print("replaced", objs.map(callm).join());
B.prototype.m = function () { return "B.m"; };
print("inserted", objs.map(callm).join());
delete B.prototype.m;
print("deleted", objs.map(callm).join());
Object.defineProperty(A.prototype, "m", { get() { return function () { return "A.m as getter"; }; }, configurable: true });
print("accessor", objs.map(callm).join());
Object.defineProperty(C.prototype, "g", { value: "C.g const", configurable: true });
print("constant", objs.map(getg).join());
delete C.prototype.g;
objs[1].m = function () { return "own m"; };
objs[2].g = "own g?";
print("own", objs.map(callm).join(), objs.map(getg).join());
delete objs[1].m;
print("owndel", objs.map(callm).join());
Object.setPrototypeOf(C.prototype, { m() { return "spliced m"; }, get g() { return "spliced g"; } });
print("spliced", objs.map(callm).join(), objs.map(getg).join());
Object.setPrototypeOf(C.prototype, B.prototype);
print("restored", objs.map(callm).join(), objs.map(getg).join());

// an object appears between receiver and holder: the new link shadows the holder
var holder = { v: "holder" };
var link = Object.create(holder);
var recv = Object.create(link);
function rv(o) { return o.v; }
for (var i = 0; i < 4000; i++) rv(recv);
link.v = "link";
print("shadow", rv(recv));
delete link.v; delete holder.v;
print("gone", String(rv(recv)));
holder.v = "back";
print("back", rv(recv));
Object.setPrototypeOf(link, { v: "other holder" });
print("other", rv(recv));
Object.setPrototypeOf(recv, { v: "other chain" });
print("rechain", rv(recv));

// Proxy and exotic objects in the chain
var traps = [];
var prox = new Proxy({ v: "target" }, { get(t, k, r) { traps.push(String(k)); return k === "v" ? "proxied " + (r === recv2) : Reflect.get(t, k, r); }, has(t, k) { traps.push("has " + String(k)); return k in t; } });
var recv2 = Object.create(prox);
for (var i = 0; i < 200; i++) rv({ v: i });
print("proxychain", rv(recv2), rv(recv2), traps.length);
var ta = Object.create(new Uint8Array([7, 8]));
function idx0(o) { return o[0]; }
for (var i = 0; i < 4000; i++) idx0([1]);
print("typedproto", String(idx0(ta)), idx0([2]));
var strProto = Object.create(new String("abc"));
function len(o) { return o.length; }
for (var i = 0; i < 4000; i++) len([1, 2]);
print("stringproto", len(strProto), len([1]), len("xy"), len({ length: 5 }), len(function (a, b) { }));
var argsProto = (function () { return Object.create(arguments); })(1, 2, 3);
print("argsproto", len(argsProto), idx0(argsProto));

// Object.prototype and Function/Array/String prototypes extended and shrunk
function opt(o) { return o.opt; }
for (var i = 0; i < 4000; i++) opt({});
Object.prototype.opt = "on Object.prototype";
print("objproto", opt({}), opt([]), opt(function () { }), opt(Object.create(null)), opt("s"), opt(1));
Object.defineProperty(Object.prototype, "opt", { get() { return typeof this; }, configurable: true });
print("objproto getter", opt({}), opt("s"), opt(1), opt(true), opt(Symbol.iterator));
delete Object.prototype.opt;
print("objproto gone", String(opt({})), String(opt("s")));
Array.prototype.last = function () { return this[this.length - 1]; };
function last(a) { return a.last(); }
for (var i = 0; i < 4000; i++) last([1, 2, 3]);
print("arrayproto", last([1, 2, 3]), last(Object.assign([4, 5], { x: 1 })));
Array.prototype.last = function () { return "replaced last"; };
print("arrayproto2", last([1]));
delete Array.prototype.last;
try { last([1]); } catch (e) { print("arrayproto3", e.constructor.name); }
var origPush = Array.prototype.push;
function pusher(a, v) { a.push(v); return a.length; }
for (var i = 0; i < 4000; i++) pusher([], i);
Array.prototype.push = function (v) { origPush.call(this, v, v); return -1; };
print("patched push", pusher([], 1), pusher([1], 2));
var own = [];
own.push = function (v) { return "own push"; };
print("own push", pusher(own, 1));
Array.prototype.push = origPush;
print("restored push", pusher([], 1));
String.prototype.shout = function () { return this.toUpperCase() + "!"; };
function shout(s) { return s.shout(); }
for (var i = 0; i < 4000; i++) shout("a");
print("stringproto", shout("hey"), shout(new String("obj")));
delete String.prototype.shout;
try { shout("x"); } catch (e) { print("string gone", e.constructor.name); }

// getters on prototypes that read other prototype properties; constants through several levels
function Level0() { }
Level0.prototype.K = 1;
function Level1() { }
Level1.prototype = Object.create(Level0.prototype);
function Level2() { }
Level2.prototype = Object.create(Level1.prototype);
var l2 = new Level2();
function k(o) { return o.K; }
for (var i = 0; i < 4000; i++) k(l2);
Level1.prototype.K = 2;
print("levels", k(l2));
Level2.prototype.K = 3;
print("levels2", k(l2));
delete Level2.prototype.K; delete Level1.prototype.K;
print("levels3", k(l2));
Level0.prototype = { K: "replaced prototype object" };
print("levels4", k(l2), k(new Level0()));
var Level0b = Level0.prototype;
Level1.prototype.__proto__ = Level0b;
print("levels5", k(l2));

// instanceof / in / hasOwnProperty with changing chains
function inch(o) { return ("K" in o) + "," + o.hasOwnProperty("K") + "," + (o instanceof Level1); }
for (var i = 0; i < 4000; i++) inch(l2);
print("in", inch(l2), inch({}), inch(Object.create(null) instanceof Object ? 1 : { hasOwnProperty: Object.prototype.hasOwnProperty }));
Symbol.hasInstance in Level1;
Object.defineProperty(Level1, Symbol.hasInstance, { value: function (x) { return false; }, configurable: true });
print("hasInstance", inch(l2));

// Reflect.get with receivers, super in object literals and static methods
var base = { get who() { return "base " + this.name; }, greet() { return "hi " + this.name; } };
var derived = { __proto__: base, name: "derived", greet() { return super.greet() + "!"; } };
function greet(o) { return o.greet(); }
function who(o) { return o.who; }
for (var i = 0; i < 4000; i++) { greet(derived); who(derived); }
print("super", greet(derived), who(derived), Reflect.get(base, "who", { name: "recv" }));
base.greet = function () { return "patched " + this.name; };
print("super2", greet(derived));
Object.setPrototypeOf(derived, { greet() { return "new base"; } });
print("super3", greet(derived));
class S { static make() { return new this(); } static get tag() { return "S tag " + this.name; } }
class T extends S { }
function tag(c) { return c.tag; }
for (var i = 0; i < 4000; i++) { tag(S); tag(T); }
print("static", tag(S), tag(T), T.make() instanceof T);
Object.setPrototypeOf(T, null);
print("static2", String(tag(T)));
