// int32 arithmetic at the overflow edges, in hot loops whose operands start small and grow.
function add(a, b) { return a + b; }
function sub(a, b) { return a - b; }
function mul(a, b) { return a * b; }
function div(a, b) { return a / b; }
function mod(a, b) { return a % b; }
function neg(a) { return -a; }
function inc(a) { a++; return a; }
function dec(a) { a--; return a; }
function shl(a, b) { return a << b; }
function sar(a, b) { return a >> b; }
function shr(a, b) { return a >>> b; }
function bor(a, b) { return a | b; }
function band(a, b) { return a & b; }
function bxor(a, b) { return a ^ b; }
function bnot(a) { return ~a; }

var MAX = 2147483647, MIN = -2147483648;
var h = 0;
for (var i = 0; i < 3000; i++) {
  h = (h + add(i, 1) + sub(i, 2) + mul(i, 3) + mod(i, 7) + inc(i) + dec(i)) | 0;
  h = (h ^ shl(i, 3) ^ sar(i, 1) ^ shr(i, 2) ^ bor(i, 5) ^ band(i, 6) ^ bxor(i, 9) ^ bnot(i)) | 0;
}
print("warm", h);

print("add", add(MAX, 1), add(MIN, -1), add(MAX, MAX), add(MIN, MIN), add(1, 0.5));
print("sub", sub(MIN, 1), sub(MAX, -1), sub(0, MIN), sub(MIN, MAX));
print("mul", mul(MAX, 2), mul(65536, 65536), mul(46341, 46341), mul(46340, 46340), mul(MIN, -1));
print("mul0", Object.is(mul(0, -5), -0), Object.is(mul(-5, 0), -0), Object.is(mul(0, 5), 0), 1 / mul(-0, 1));
print("div", div(7, 2), div(MIN, -1), div(1, 0), div(-1, 0), div(0, 0), Object.is(div(0, -3), -0), div(6, 3));
print("mod", mod(-7, 2), Object.is(mod(-4, 2), -0), mod(7, -2), mod(MIN, -1), Object.is(mod(MIN, -1), -0), mod(5, 0), mod(5.5, 2));
print("neg", neg(MIN), Object.is(neg(0), -0), neg(MAX), neg(-0) === 0, Object.is(neg(-0), 0));
print("inc", inc(MAX), dec(MIN), inc(-1), Object.is(inc(-1), 0), inc(1.5), inc("7"), dec("x"));
print("shift", shl(1, 31), shl(1, 32), shl(1, 33), sar(MIN, 31), sar(-1, 0), shr(-1, 0), shr(-1, 31), shr(MIN, 0), shl(3, -1));
print("bits", bor(MAX, MIN), band(-1, MAX), bxor(MIN, -1), bnot(MIN), bnot(MAX), bor(4294967296, 0), bor(4294967297.5, 0), bor(-2147483649, 0));
print("bits2", bor(NaN, 0), bor(Infinity, 0), band(1e20, -1), shr(1e21, 0), sar(2147483648, 0));

// A hot loop that overflows int32 part-way through.
function sumTo(n) { var s = 0; for (var i = 0; i < n; i++) s += i * 1000; return s; }
for (var k = 0; k < 200; k++) sumTo(10);
print("sumTo", sumTo(10), sumTo(100000), sumTo(3000));

function prod(n) { var p = 1; for (var i = 1; i <= n; i++) p *= 3; return p; }
for (var k = 0; k < 200; k++) prod(5);
print("prod", prod(5), prod(19), prod(20), prod(21), prod(40));

function countdown(x) { var c = 0; while (x > MIN) { x -= 1073741824; c++; } return [c, x]; }
print("countdown", countdown(MAX), countdown(0));

function incLoop(x, n) { for (var i = 0; i < n; i++) x++; return x; }
for (var k = 0; k < 200; k++) incLoop(0, 5);
print("incLoop", incLoop(MAX - 3, 6), incLoop(MIN, 2), incLoop(-3, 6), Object.is(incLoop(-1, 1), 0));

function decLoop(x, n) { for (var i = 0; i < n; i++) --x; return x; }
print("decLoop", decLoop(MIN + 2, 4), decLoop(1, 1), Object.is(decLoop(1, 1), 0));

function imul(a, b) { return Math.imul(a, b); }
print("imul", imul(MAX, MAX), imul(MIN, -1), imul(65536, 65536), imul(-5, 7), imul(3.7, 2.9));

// Mixed int and double in one hot site.
var acc = 0;
for (var i = 0; i < 3000; i++) acc = add(acc, (i % 3 === 0) ? 0.5 : 1);
print("mixed", acc);
var accs = "";
for (var i = 0; i < 300; i++) accs = add(accs, i % 10);
print("strcat", accs.length, accs.slice(0, 25));
