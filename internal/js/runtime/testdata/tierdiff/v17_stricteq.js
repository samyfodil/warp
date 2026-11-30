// === and !== against number constants, the operands of every kind: ints, doubles, NaN, both zeros,
// infinities, bigints, strings, booleans, null, undefined, objects with valueOf, boxed numbers, values
// that came out of arithmetic and typed arrays.
var vals = [0, -0, 1, -1, 2, 0.5, 1.5, -1.5, NaN, Infinity, -Infinity, 2147483647, 2147483648, -2147483648, 4294967295, 4294967296,
  9007199254740991, 9007199254740992, 1e21, 5e-324, 0n, 1n, "0", "1", "", " ", true, false, null, undefined, {}, [], [0], [1],
  { valueOf() { return 1; } }, new Number(1), new Number(0), Symbol("s"), function () { }, new Date(0)];
function eq0(x) { return x === 0; }
function ne0(x) { return x !== 0; }
function eq1(x) { return x === 1; }
function ne1(x) { return x !== 1; }
function eqm1(x) { return x === -1; }
function eqh(x) { return x === 0.5; }
function eqbig(x) { return x === 4294967296; }
function eq53(x) { return x === 9007199254740992; }
function eqnan(x) { return x === NaN; }
function nenan(x) { return x !== NaN; }
function eqinf(x) { return x === Infinity; }
function eqmin(x) { return x === -2147483648; }
function eqzl(x) { return 0 === x; }
function eqol(x) { return 1 === x; }
function branch(x) { if (x === 1) return "one"; if (x === 0) return "zero"; if (x !== 2) return "other"; return "two"; }
var fns = [eq0, ne0, eq1, ne1, eqm1, eqh, eqbig, eq53, eqnan, nenan, eqinf, eqmin, eqzl, eqol, branch];
for (var r = 0; r < 300; r++) for (var f = 0; f < fns.length; f++) for (var i = 0; i < 12; i++) fns[f](vals[i]);
function row(f) { return vals.map(function (v) { return f(v) ? 1 : 0; }).join(""); }
for (var f = 0; f < fns.length; f++) if (fns[f] !== branch) print(fns[f].name, row(fns[f]));
print("branch", vals.map(branch).join());

// results of arithmetic: a double that is integral is === to the int constant
function calc(a, b, k) { return k == 0 ? (a + b) === 3 : k == 1 ? (a * b) === 6 : k == 2 ? (a / b) === 0.5 : k == 3 ? (a - b) === 0 : k == 4 ? (a % b) === 1 : (-a) === 0; }
var out = [];
for (var i = 0; i < 3000; i++) calc(1, 2, i % 6);
for (var k = 0; k < 6; k++) out.push([calc(1, 2, k), calc(1.5, 1.5, k), calc(3, 2, k), calc(0, 1, k), calc(-0, 1, k), calc(2147483647, 1, k), calc(NaN, 1, k)].map(Number).join(""));
print("calc", out.join(" "));

// -0 produced in different ways meets === 0 and === -0
function negz(a) { return a === -0; }
function posz(a) { return a === 0; }
function mk(k) { return k == 0 ? -0 : k == 1 ? 0 * -1 : k == 2 ? Math.round(-0.2) : k == 3 ? -1 % 1 : k == 4 ? 0 / -1 : k == 5 ? Math.min(0, -0) : k == 6 ? (-1) * 0 : [-0][0]; }
for (var i = 0; i < 3000; i++) { negz(mk(i & 7)); posz(mk(i & 7)); }
print("negzero", [0, 1, 2, 3, 4, 5, 6, 7].map(function (k) { return Number(negz(mk(k))) + "" + Number(posz(mk(k))) + Object.is(mk(k), -0); }).join());

// typed arrays and arrays hold the values in other formats
var f32 = new Float32Array([0.5, 1, -0, NaN, 16777217]);
var i8 = new Int8Array([0, 1, -1, 127, 128]);
var u32 = new Uint32Array([4294967295, 0, 1]);
var f64 = new Float64Array([0.1 + 0.2, 0.3, -0, 1e21]);
function cnt(arr, c) { var n = 0; for (var i = 0; i < arr.length; i++) if (arr[i] === c) n++; return n; }
for (var i = 0; i < 2000; i++) { cnt(f32, 1); cnt(i8, 1); }
print("typed", cnt(f32, 1), cnt(f32, 0), cnt(f32, 16777216), cnt(i8, -1), cnt(i8, -128), cnt(u32, 4294967295), cnt(u32, -1), cnt(f64, 0.3), cnt(f64, 0), cnt(f64, 1e21));
var mixed = [1, 1.0, "1", 1n, true, [1], 0.1 + 0.9, 3 / 3, 2 - 1, Math.sqrt(1), 10 % 3, 1 << 0, "1" * 1, +true, parseInt("1"), ~~1.9];
print("mixed", mixed.map(function (v) { return v === 1 ? 1 : 0; }).join(""));
function inLoop(a) { var n = 0; for (var i = 0; i < a.length; i++) { if (a[i] === 0) n += 1; else if (a[i] !== 7) n += 10; } return n; }
for (var i = 0; i < 2000; i++) inLoop([0, 1, 7, 7]);
print("loop", inLoop([0, -0, 0.0, "0", 7, 7.0, NaN, undefined, null, false]));

// switch on number constants
function sw(x) { switch (x) { case 0: return "z"; case 1: return "o"; case -1: return "m"; case 1.5: return "h"; case 4294967296: return "big"; case NaN: return "nan"; default: return "d"; } }
for (var i = 0; i < 3000; i++) sw(i & 3);
print("switch", vals.map(sw).join(""));
// includes/indexOf use their own equalities
print("includes", [NaN].includes(NaN), [NaN].indexOf(NaN), [-0].includes(0), [0].indexOf(-0), [1n].includes(1), [1].indexOf(1.0));
