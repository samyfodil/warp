// Generators and async functions that are hot, and hot functions that drive them.
function* range(n) { for (var i = 0; i < n; i++) yield i; }
function sumGen(n) { var s = 0; for (var v of range(n)) s += v; return s; }
var t = 0;
for (var i = 0; i < 300; i++) t += sumGen(20);
print("gen", t, sumGen(1000));

function* withReturn() { try { yield 1; yield 2; } finally { print("cleanup"); } }
function takeOne() { for (var v of withReturn()) return v; }
for (var i = 0; i < 3; i++) takeOne();
print("takeOne", takeOne());

function* thrower() { var x = yield 1; if (x === "bad") throw new Error("gen threw"); yield x; }
var g = thrower();
g.next();
try { g.next("bad"); } catch (e) { print("genThrow", e.message, JSON.stringify(g.next())); }

function* delegating() { yield* [1, 2]; var r = yield* inner(); yield r; }
function* inner() { yield "a"; return "ret"; }
var all = [];
for (var i = 0; i < 500; i++) all = [...delegating()];
print("delegate", all.join(","));

function* twoWay() { var acc = 0; while (true) { var x = yield acc; if (x === undefined) return acc; acc += x; } }
var tw = twoWay(); tw.next();
for (var i = 0; i < 3000; i++) tw.next(i);
print("twoWay", JSON.stringify(tw.next()));

var it = range(5);
print("manual", it.next().value, JSON.stringify(it.return(9)), JSON.stringify(it.next()));
var it2 = range(5); it2.next();
try { it2.throw(new Error("injected")); } catch (e) { print("injected", e.message, JSON.stringify(it2.next())); }

// Async functions in a hot loop, awaiting values, promises and thenables, with rejections.
var order = [];
async function addAsync(a, b) { var x = await a; var y = await Promise.resolve(b); return x + y; }
async function failing(i) { await null; if (i % 1000 === 999) throw new Error("rej " + i); return i; }
async function mainAsync() {
  var s = 0;
  for (var i = 0; i < 3000; i++) s += await addAsync(i, 1);
  order.push("sum " + s);
  var rej = 0;
  for (var i = 0; i < 3000; i++) { try { await failing(i); } catch (e) { rej++; order.push(e.message); } }
  order.push("rej " + rej);
  var thenable = { then(res) { res(42); } };
  order.push("thenable " + (await thenable));
  var settled = await Promise.allSettled([failing(999), failing(1), Promise.reject(new TypeError("x"))]);
  order.push(settled.map(function (r) { return r.status; }).join("/"));
  return "done";
}
mainAsync().then(function (v) { order.push(v); print("async", order.join(" | ")); });

async function* agen(n) { for (var i = 0; i < n; i++) { await null; yield i * 2; } }
async function drain() { var s = 0; for await (var v of agen(500)) s += v; return s; }
drain().then(function (s) { print("asyncGen", s); });

var ticks = [];
Promise.resolve().then(function () { ticks.push(1); });
Promise.resolve().then(function () { ticks.push(2); });
(async function () { ticks.push(0); await undefined; ticks.push(3); })();
Promise.resolve().then(function () { ticks.push(4); }).then(function () { print("ticks", ticks.join("")); });
