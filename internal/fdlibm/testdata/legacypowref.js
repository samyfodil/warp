// legacypowref.txt.gz is this script's output under node 23.11.1, whose V8 (12.4) computes Math.pow
// with its own pow: node legacypowref.js | gzip -9 > legacypowref.txt.gz. Each line is x, y and
// Math.pow(x, y) as the hex of their bits.
'use strict';

const f64 = new Float64Array(1);
const u64 = new BigUint64Array(f64.buffer);
const hex = (v) => {
  f64[0] = v;
  return u64[0].toString(16).padStart(16, '0');
};
const fromBits = (b) => {
  u64[0] = b;
  return f64[0];
};

let seed = 0x9e3779b9;
const u32 = () => {
  seed = (seed + 0x6d2b79f5) | 0;
  let t = Math.imul(seed ^ (seed >>> 15), 1 | seed);
  t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
  return (t ^ (t >>> 14)) >>> 0;
};
const unit = () => (u32() * 2 ** 21 + (u32() >>> 11)) / 2 ** 53;
const range = (lo, hi) => lo + (hi - lo) * unit();
const anyFinite = () => {
  for (;;) {
    const v = fromBits((BigInt(u32()) << 32n) | BigInt(u32()));
    if (Number.isFinite(v)) return v;
  }
};

const specials = [0, -0, 1, -1, 2, -2, 0.5, -0.5, 1.5, 3, -3, 10, 0.1, Infinity, -Infinity, NaN,
  Number.MIN_VALUE, -Number.MIN_VALUE, 2.2250738585072014e-308, Number.MAX_VALUE, -Number.MAX_VALUE,
  1 + Number.EPSILON, 1 - Number.EPSILON / 2, 2 ** 31, 2 ** 31 + 0.5, 2 ** 53, 2 ** 53 + 2, 2 ** 64,
  2 ** 65, 1e300, 1e-300, 1023.5, 1024, -1074, -1075, -1076, 1074.5, 0.3333, 33.5, -33.5, 1e-5,
  4294967297, 1.0000001, -7, 0.25];

const pairs = [];
for (const x of specials) for (const y of specials) pairs.push([x, y]);
for (let i = 0; i < 600; i++) pairs.push([range(0.5, 4), range(-60, 60)]);
for (let i = 0; i < 600; i++) pairs.push([Math.abs(anyFinite()), range(-3, 3)]);
for (let i = 0; i < 400; i++) pairs.push([anyFinite(), anyFinite()]);
for (let i = 0; i < 400; i++) {
  const x = 1 + range(-1, 1) * 2 ** -21;
  pairs.push([x, (u32() & 1 ? -1 : 1) * range(2 ** 31, 2 ** 66)]);
}
for (let i = 0; i < 400; i++) {
  const y = Math.trunc(range(-80, 80));
  pairs.push([-range(0.1, 30), y]);
}
for (let i = 0; i < 600; i++) {
  const x = range(1.01, 64);
  const z = u32() & 1 ? range(1020, 1026) : range(-1080, -1018);
  pairs.push([x, z / Math.log2(x)]);
}
for (let i = 0; i < 300; i++) pairs.push([range(0, 1) * 2 ** -1022, range(0.3, 2.5)]);
for (let i = 0; i < 300; i++) pairs.push([range(0.5, 64), Math.trunc(range(-200, 200)) + 0.5]);

const pow = Math.pow;
const out = [];
for (const [x, y] of pairs) out.push(`${hex(x)} ${hex(y)} ${hex(pow(x, y))}`);
console.log(out.join('\n'));
