// Numbers kept in machine registers across a function: values a register copy can go stale on
// (mapped arguments, eval, with, closures, calls that write the frame), conversions at their edges,
// and loop phis that change representation part-way.
function aliasA(a, b) { var s = a + b; arguments[0] = 100; return a + s; }
function aliasB(a, b) { var s = a * 2; arguments[1] = s; return a + b; }
function aliasLen(a) { var s = a + 1; arguments.length = 0; return s + a + arguments.length; }
function aliasLoop(a, n) { var t = 0; for (var i = 0; i < n; i++) { t += a; if (i === n >> 1) arguments[0] = 0.5; } return t; }
var t = 0;
for (var i = 0; i < 3000; i++) t += aliasA(i, 1) + aliasB(i, 2) + aliasLen(i) + aliasLoop(i & 7, 4);
print("alias", t, aliasA(1, 2), aliasB(3, 4), aliasLen(5), aliasLoop(3, 10));

function evalWrite(a) { var x = a + 1; eval("x = x * 10; a = 7"); return x + a; }
for (var i = 0; i < 300; i++) evalWrite(i);
print("eval", evalWrite(2), evalWrite(-1.5));
function withWrite(o, a) { var x = a * 2; with (o) { x = x + 1; } return x; }
for (var i = 0; i < 3000; i++) withWrite({}, i);
print("with", withWrite({}, 4), withWrite({ x: 10 }, 4), withWrite({ get x() { return 0.5; }, set x(v) {} }, 4));
function closureWrite(a) { var x = a + 1; function bump() { x = x * 3; } bump(); var y = x + a; bump(); return x + y; }
for (var i = 0; i < 3000; i++) closureWrite(i);
print("closure", closureWrite(2), closureWrite(0.25));
function cbWrite(n) { var s = 0; [1, 2, 3].forEach(function (v) { s += v * n; }); return s + n; }
for (var i = 0; i < 3000; i++) cbWrite(i);
print("callback", cbWrite(5), cbWrite(-0.5));

// ToInt32 / ToUint32 at the representable edges inside hot loops.
function toI(x) { return x | 0; }
function toU(x) { return x >>> 0; }
function sh(x, c) { return (x << c) + (x >> c) + (x >>> c); }
var edge = [0, -0, 0.5, -0.5, 1.5, -1.5, 2147483647, 2147483648, -2147483648, -2147483649, 4294967295, 4294967296, 4294967297, 1e20, -1e20, 2 ** 53, 2 ** 53 + 2, -(2 ** 53), 2 ** 64, 1e308, 5e-324, Infinity, -Infinity, NaN];
for (var i = 0; i < 3000; i++) { toI(i * 0.75); toU(i - 1500); sh(i, i & 63); }
print("toI", edge.map(toI).join(","));
print("toU", edge.map(toU).join(","));
print("sh", edge.map(function (x) { return sh(x, 33) + "/" + sh(x, -1) + "/" + sh(x, 0); }).join(","));

// Int32 arithmetic results that are not int32: -0, overflow, fractions, in loop phis.
function phiMul(n, f) { var x = 1; for (var i = 0; i < n; i++) x = x * f; return x; }
for (var i = 0; i < 300; i++) phiMul(3, 2);
print("phiMul", phiMul(31, 2), phiMul(32, 2), phiMul(3, -0), 1 / phiMul(3, -0), 1 / phiMul(2, -0), phiMul(1100, 2), phiMul(5, 0.5));
function phiNeg(n) { var x = 0; for (var i = 0; i < n; i++) x = -x; return 1 / x; }
for (var i = 0; i < 300; i++) phiNeg(2);
print("phiNeg", phiNeg(1), phiNeg(2), phiNeg(3));
function phiDiv(n, d) { var x = 1000000; for (var i = 0; i < n; i++) x = x / d; return x; }
for (var i = 0; i < 300; i++) phiDiv(2, 10);
print("phiDiv", phiDiv(3, 10), phiDiv(7, 10), phiDiv(2, 0), phiDiv(2, -0), phiDiv(1, 3));
function phiMod(n, m) { var x = n; var c = 0; while (x !== 0 && c < 50) { x = x % m - 1; c++; } return [x, c, 1 / x]; }
for (var i = 0; i < 300; i++) phiMod(9, 4);
print("phiMod", phiMod(9, 4).join(), phiMod(-9, 4).join(), phiMod(7.5, 2).join(), phiMod(1, -1).join());
function modZero(a, b) { return a % b; }
for (var i = 1; i < 3000; i++) modZero(i, 7);
print("modZero", 1 / modZero(-4, 2), 1 / modZero(-0, 5), modZero(5, 0), modZero(-2147483648, -1), 1 / modZero(-2147483648, -1), modZero(2147483647, 2147483647));
function sub0(a, b) { return a - b; }
for (var i = 0; i < 3000; i++) sub0(i, i);
print("sub0", 1 / sub0(-0, 0), 1 / sub0(0, 0), 1 / sub0(-0, -0), 1 / sub0(0, -0));
function addLoop(n) { var x = 2147483600; for (var i = 0; i < n; i++) x = x + 1; return x; }
for (var i = 0; i < 300; i++) addLoop(10);
print("addLoop", addLoop(47), addLoop(48), addLoop(100));
function subLoop(n) { var x = -2147483600; for (var i = 0; i < n; i++) x = x - 1; return x; }
print("subLoop", subLoop(48), subLoop(49));
function negMin(x) { return -x; }
for (var i = 0; i < 3000; i++) negMin(i);
print("negMin", negMin(-2147483648), 1 / negMin(0), negMin(2147483647));

// Compares and branches on NaN-producing loops.
function nanPhi(n) { var x = 0, c = 0; for (var i = 0; i < n; i++) { x = i === 5 ? 0 / 0 : x + 1; if (x < 3) c++; else if (x >= 3) c += 10; else c += 100; } return c; }
for (var i = 0; i < 300; i++) nanPhi(4);
print("nanPhi", nanPhi(4), nanPhi(8));
function cmpMix(a, b) { var r = 0; if (a < b) r |= 1; if (a <= b) r |= 2; if (a > b) r |= 4; if (a >= b) r |= 8; if (a == b) r |= 16; if (a != b) r |= 32; if (!(a < b)) r |= 64; return r; }
for (var i = 0; i < 3000; i++) cmpMix(i, 1500);
print("cmpMix", cmpMix(NaN, 1), cmpMix(1, NaN), cmpMix(-0, 0), cmpMix(Infinity, Infinity), cmpMix(2147483648, -2147483648), cmpMix(0.1 + 0.2, 0.3), cmpMix("10", 9), cmpMix(null, 0), cmpMix(undefined, 0));

// NaN payloads through typed arrays and arithmetic in hot code (implementation-defined encodings; the
// tiers must agree with each other).
var f64 = new Float64Array(4), u8 = new Uint8Array(f64.buffer), u32 = new Uint32Array(f64.buffer);
u32[0] = 0x00000001; u32[1] = 0x7ff00000; // a signalling-ish NaN payload
u32[2] = 0xdeadbeef; u32[3] = 0xfff80000;
function copyF(a, i, j) { a[j] = a[i]; }
function copyArith(a, i, j) { a[j] = a[i] + 0; }
for (var i = 0; i < 3000; i++) { copyF(new Float64Array([1, 2]), 0, 1); copyArith(new Float64Array([1, 2]), 0, 1); }
var g = new Float64Array(f64);
print("nanClone", Array.from(new Uint32Array(g.buffer)).map(function (x) { return x.toString(16); }).join(","));
copyF(g, 0, 2);
copyF(g, 1, 3);
print("nanCopy", isNaN(g[2]), isNaN(g[3]), Object.is(g[2], g[3]));
var h = new Float64Array(f64);
copyArith(h, 0, 2);
print("nanArith", (new Uint32Array(h.buffer)[5] >>> 19).toString(16), isNaN(h[2]));

// Large loop counters and float induction variables.
function floatInd(n) { var c = 0; for (var x = 0; x < n; x += 0.1) c++; return c; }
for (var i = 0; i < 100; i++) floatInd(1);
print("floatInd", floatInd(1), floatInd(10));
function bigInd() { var c = 0; for (var x = 2147483640; x <= 2147483650; x++) c += x & 1; return c; }
for (var i = 0; i < 100; i++) bigInd();
print("bigInd", bigInd());
function downInd() { var c = 0; for (var x = -2147483640; x >= -2147483655; x--) c++; return c; }
print("downInd", downInd());
