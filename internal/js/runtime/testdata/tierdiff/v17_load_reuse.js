// A property loaded twice in a function with something between the loads that can change it: a call,
// a getter, a store through an alias, a setter, a delete, a Proxy trap, a push onto the array being
// read. A compiler that reuses the first load is wrong here.
function twice(o, f) { var a = o.x; f(o); var b = o.x; return [a, b]; }
function bump(o) { o.x++; }
function noop(o) { }
function del(o) { delete o.x; o.x = "new"; }
function proto(o) { Object.setPrototypeOf(o, { x: "other" }); delete o.x; }
function acc(o) { Object.defineProperty(o, "x", { get() { return "got"; }, configurable: true }); }
var s = 0;
for (var i = 0; i < 4000; i++) { var r = twice({ x: i }, i & 1 ? bump : noop); s += r[0] + r[1]; }
print("calls", s);
print("del", twice({ x: 1 }, del).join(), "proto", twice({ x: 1 }, proto).join(), "acc", twice({ x: 1 }, acc).join());

function alias(o) { var p = o; var a = o.x; p.x = a + 1; return a + o.x; }
s = 0;
for (var i = 0; i < 4000; i++) s += alias({ x: i });
print("alias", s);

function viaGetter(o) { var a = o.g; var b = o.g; return a + "," + b; }
var cnt = 0;
var og = { get g() { return ++cnt; } };
for (var i = 0; i < 4000; i++) viaGetter(og);
print("getter", viaGetter(og), cnt);

function selfMutGetter(o) { var a = o.x, b = o.y, c = o.x; return [a, b, c].join(); }
var mg = { x: 1, get y() { this.x = 99; return 2; } };
for (var i = 0; i < 4000; i++) { mg.x = 1; selfMutGetter(mg); }
mg.x = 1;
print("selfmut", selfMutGetter(mg));

function proxied(o) { var a = o.x; var b = o.x; return a + "," + b; }
var pc = 0;
var px = new Proxy({ x: 1 }, { get(t, k) { return k === "x" ? ++pc : undefined; } });
for (var i = 0; i < 100; i++) proxied({ x: 1 });
print("proxy", proxied(px), pc);
for (var i = 0; i < 4000; i++) proxied(i & 7 ? { x: i } : px);
print("proxymix", pc);

function arrlen(a, f) { var n = a.length; f(a); return n + ":" + a.length; }
function push(a) { a.push(1); }
function shrink(a) { a.length = 0; }
var out = [];
for (var i = 0; i < 4000; i++) out.push(arrlen([1, 2, 3], i % 3 == 0 ? push : i % 3 == 1 ? shrink : noop));
print("arrlen", out.slice(-3).join(), out.filter(function (v) { return v.slice(0, 1) != v.slice(-1); }).length);

function elem(a, i, f) { var x = a[i]; f(a); return x + "," + a[i]; }
function setElem(a) { a[0] = "chg"; }
function holey(a) { a[5] = 1; a.length = 3; }
for (var i = 0; i < 4000; i++) elem([i, 2], 0, i & 1 ? setElem : noop);
print("elem", elem([1, 2], 0, setElem), elem([1, 2], 1, holey), elem([1, , 3], 1, noop));

function str(o, f) { var a = o.s.length; f(o); return a + ":" + o.s.length; }
function longer(o) { o.s += "xyz"; }
for (var i = 0; i < 4000; i++) str({ s: "ab" }, i & 1 ? longer : noop);
print("string", str({ s: "q" }, longer));

function loopRead(o, n) { var t = 0; for (var i = 0; i < n; i++) { t += o.v; if (i == 3) o.v = 100; } return t; }
for (var i = 0; i < 2000; i++) loopRead({ v: 1 }, 8);
print("loopstore", loopRead({ v: 1 }, 8));
function loopDelete(o, n) { var t = 0; for (var i = 0; i < n; i++) { t += o.v | 0; if (i == 2) delete o.v; if (i == 5) o.v = 7; } return t; }
for (var i = 0; i < 2000; i++) loopDelete({ v: 1 }, 8);
print("loopdelete", loopDelete({ v: 1 }, 8));
function loopCall(o, n) { var t = 0; for (var i = 0; i < n; i++) { t += o.v; o.next(); } return t; }
var oc = { v: 1, next: function () { this.v++; } };
for (var i = 0; i < 2000; i++) { oc.v = 1; loopCall(oc, 5); }
oc.v = 1;
print("loopcall", loopCall(oc, 5));
oc.next = function () { this.v += 10; };
oc.v = 1;
print("loopcall2", loopCall(oc, 5));

// this-values, arguments objects and closures that see a property written after the closure ran
function withClosure(o) { var f = function () { return o.x; }; var a = f(); o.x = a + 1; return a + "," + f(); }
for (var i = 0; i < 4000; i++) withClosure({ x: i });
print("closure", withClosure({ x: 5 }));
function viaArgs(o) { var a = o.x; arguments[0] = { x: "replaced" }; return a + "," + o.x; }
for (var i = 0; i < 4000; i++) viaArgs({ x: i });
print("arguments", viaArgs({ x: 1 }));
(function () { "use strict"; function sargs(o) { var a = o.x; arguments[0] = { x: "r" }; return a + "," + o.x; } for (var i = 0; i < 4000; i++) sargs({ x: i }); print("strict arguments", sargs({ x: 1 })); })();
