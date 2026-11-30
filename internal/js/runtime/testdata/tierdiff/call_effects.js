// Calls whose results later instructions check, in loops that get second-tier code part-way: each call
// must run exactly once per iteration (a deopt after a call must not run it again). Counters bound
// every loop, so a repeated call shows as a count, not a hang.
var made = 0, sets = 0, gets = 0;
var base = { set z(v) { sets++; }, get g() { gets++; return this.k; } };
function mk() { if (++made > 20000) throw new Error("mk runaway"); var o = Object.create(base); o.k = made; return o; }
function run(n) { for (var i = 0; i < n; i++) { var m = mk(); m.z = 1; } return i; }
function sum(n) { var s = 0; for (var i = 0; i < n; i++) { var m = mk(); s += m.g; } return s; }
function chain(n) { var s = 0; for (var i = 0; i < n; i++) { s += mk().k & 1; } return s; }
var calls = 0;
function id(x) { if (++calls > 20000) throw new Error("id runaway"); return x; }
function kinds(n) { var s = 0; for (var i = 0; i < n; i++) { var v = id(i % 5 === 4 ? "s" : i); s = s + (typeof v === "number" ? v * 2 : 1); } return s; }
try { print("run", run(3000), made, sets); } catch (e) { print("run threw", e.message, made, sets); }
try { print("sum", sum(2000), made, gets); } catch (e) { print("sum threw", e.message, made, gets); }
try { print("chain", chain(2000), made); } catch (e) { print("chain threw", e.message, made); }
try { print("kinds", kinds(3000), calls); } catch (e) { print("kinds threw", e.message, calls); }
