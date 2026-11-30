// Values from another realm at sites that were hot on this realm's values, plus globals, eval and
// with: what makes a site's assumptions about scope change.
var other = new ShadowRealm();
function apply(f, x) { return f(x); }
for (var i = 0; i < 3000; i++) apply(function (v) { return v + 1; }, i);
var wrapped = other.evaluate("(function (x) { return x * 3; })");
var s = 0;
for (var i = 0; i < 3000; i++) s += apply(wrapped, i);
print("realmCall", s);
var wthrow = other.evaluate("(function (x) { if (x === 7) throw new Error('inner'); return x; })");
try { for (var i = 0; i < 10; i++) apply(wthrow, i); } catch (e) { print("realmThrow", e.constructor.name, e instanceof TypeError); }
print("realmPrims", other.evaluate("typeof Array"), other.evaluate("[1,2,3].length"), other.evaluate("globalThis === this"));

// Global variables: declared, implicit, deleted, shadowed by a later let in another script.
var gv = 1;
function readGv() { return gv; }
function writeGv(v) { gv = v; }
var s2 = 0;
for (var i = 0; i < 3000; i++) { writeGv(i); s2 += readGv(); }
print("globals", s2);
function readImplicit() { return typeof implicitG === "undefined" ? "none" : implicitG; }
for (var i = 0; i < 3000; i++) readImplicit();
globalThis.implicitG = "now";
print("implicit", readImplicit());
delete globalThis.implicitG;
print("deleted", readImplicit());
Object.defineProperty(globalThis, "gacc", { get: function () { return "getter"; }, configurable: true });
function readAcc() { return gacc; }
for (var i = 0; i < 3000; i++) readAcc();
Object.defineProperty(globalThis, "gacc", { value: "data", configurable: true, writable: true });
print("globalAcc", readAcc());

// eval and with change what an identifier means inside a hot function.
function withScope(o) { with (o) { return x + 1; } }
var x = 100;
var ws = 0;
for (var i = 0; i < 3000; i++) ws += withScope(i % 2 ? { x: i } : {});
print("with", ws);
var unsc = { x: 1, [Symbol.unscopables]: { x: true } };
print("unscopables", withScope(unsc));
function evalLocal(code) { var local = 5; return eval(code); }
var es = 0;
for (var i = 0; i < 300; i++) es += evalLocal("local + " + (i % 3));
print("eval", es, evalLocal("var local = 9; local"), (0, eval)("typeof local"));
function sloppyEvalVar() { eval("var injected = 3"); return injected; }
for (var i = 0; i < 300; i++) sloppyEvalVar();
print("evalVar", sloppyEvalVar());

// new Function and Function.prototype.toString at a hot site.
var mul = new Function("a", "b", "return a * b");
var ms = 0;
for (var i = 0; i < 3000; i++) ms += apply(mul.bind(null, 2), i);
print("newFunction", ms, mul.length, mul.name);

// JSON and String round trips through hot code.
function rt(v) { return JSON.parse(JSON.stringify(v)); }
var big = { a: [1, 2, { b: "c" }], d: null, e: 1.5, f: " \n", g: -0 };
var last;
for (var i = 0; i < 1000; i++) last = rt(big);
print("json", JSON.stringify(last), JSON.stringify({ u: undefined, f: function () {}, s: Symbol() }), JSON.stringify([undefined, function () {}]));
print("reviver", JSON.stringify(JSON.parse('{"a":[1,2],"b":{"c":3}}', function (k, v) { return typeof v === "number" ? v * 10 : v; })));
var sb = "";
for (var i = 0; i < 3000; i++) sb += String.fromCharCode(97 + (i % 26));
print("strings", sb.length, sb.indexOf("xyz"), sb.lastIndexOf("abc"), sb.charCodeAt(2999), sb.slice(-3), sb.split("a").length, sb.replace(/b/g, "").length);
