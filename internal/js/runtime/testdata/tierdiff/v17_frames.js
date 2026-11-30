// What a program can observe about its frames while small functions are hot: Error.stack function names
// and depth, prepareStackTrace call sites, arguments.callee and caller, new.target, this in nested
// calls, unwinding through finally blocks, exceptions created in a callee and thrown from its caller.
Error.stackTraceLimit = 50;
function names(e) { return e.stack.split("\n").slice(1).map(function (l) { var m = /at (?:new )?([\w$.<>]+)/.exec(l); return m ? m[1].split(".").pop() : "?"; }).filter(function (n) { return /^(f\d|g\d|Ctor|wrap|thrown|thrower|catcher2?|rethrow|method|o\.method|Object\.method)$/.test(n); }).join(">"); }
function f1() { return names(new Error()); }
function f2() { return f1(); }
function f3() { return f2(); }
function g1() { try { null.x; } catch (e) { return names(e); } }
function g2() { return g1(); }
var r;
for (var i = 0; i < 4000; i++) { r = f3(); g2(); }
print("names", r, g2());
function Ctor() { this.s = names(new Error()); }
function wrap() { return new Ctor().s; }
var o = { method: function () { return names(new Error()); } };
function viaMethod() { return o.method(); }
for (var i = 0; i < 3000; i++) { wrap(); viaMethod(); }
print("ctor", wrap(), viaMethod());

function cs() { var old = Error.prepareStackTrace; Error.prepareStackTrace = function (e, sites) { return sites.map(function (s) { return String(s.getFunctionName()) + ":" + (typeof s.getLineNumber()); }).slice(0, 4).join(); }; var s = new Error().stack; Error.prepareStackTrace = old; return s; }
function cs1() { return cs(); }
function cs2() { return cs1(); }
for (var i = 0; i < 2000; i++) cs2();
print("callsites", cs2());

function callee1() { return arguments.callee === callee1; }
function viaCallee() { return callee1(); }
function callerOf() { return callerOf.caller === viaCaller ? "viaCaller" : "other"; }
function viaCaller() { return callerOf(); }
for (var i = 0; i < 3000; i++) { viaCallee(); viaCaller(); }
print("callee/caller", viaCallee(), viaCaller(), callerOf());
function nt() { return new.target === undefined ? "call" : "new:" + (new.target === nt); }
function callnt() { return nt(); }
function newnt() { return new nt(); }
for (var i = 0; i < 3000; i++) { callnt(); newnt(); }
print("new.target", callnt(), typeof newnt(), Reflect.construct(nt, [], Object) instanceof Object);

var log = [];
function lvl(n) { try { if (n == 0) throw new Error("bottom"); return lvl(n - 1); } finally { log.push(n); } }
function top() { try { lvl(3); } catch (e) { return e.message + ":" + log.join(""); } }
for (var i = 0; i < 2000; i++) { log = []; top(); }
log = [];
print("finally", top());
function thrower() { return new Error("made in thrower"); }
function thrown() { throw thrower(); }
function catcher() { try { thrown(); } catch (e) { return names(e) + "|" + e.message; } }
for (var i = 0; i < 3000; i++) catcher();
print("origin", catcher());
function rethrow() { try { thrown(); } catch (e) { throw e; } }
function catcher2() { try { rethrow(); } catch (e) { return names(e); } }
for (var i = 0; i < 3000; i++) catcher2();
print("rethrow", catcher2());
function deepStack(n) { return n == 0 ? new Error().stack.split("\n").length : deepStack(n - 1); }
for (var i = 0; i < 1000; i++) deepStack(5);
print("depth", deepStack(5) - deepStack(0), deepStack(20) - deepStack(10));
function recurseUntil() { try { return recurseUntil() + 1; } catch (e) { return e.constructor.name + ":" + (e.stack.length > 0); } }
print("overflow", recurseUntil() === "RangeError:true" || typeof recurseUntil());
Promise.reject(new Error("rej")).catch(function (e) { print("promise stack", names(e), e.message); });
(async function af1() { try { await Promise.reject(new Error("aw")); } catch (e) { print("async stack", e.message, typeof e.stack); } })();
function gthis() { return this === undefined ? "u" : typeof this; }
function outerThis() { return [gthis(), gthis.call(1), gthis.call("s"), (function () { return this === undefined ? "u" : typeof this; }).call(null), (() => typeof this)()].join(); }
for (var i = 0; i < 3000; i++) outerThis();
print("this", outerThis(), outerThis.call({}));
