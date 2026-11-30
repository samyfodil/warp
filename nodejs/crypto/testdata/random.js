// Random bytes and numbers: randomBytes, randomFill(Sync), randomInt, randomUUID, getRandomValues.
// The values are random; what is checked is their shape, their bounds, where they land, and the
// errors.
const crypto = require('crypto');
const show = (label, f) => {
  try {
    print(label, f());
  } catch (e) {
    print(label, 'throws', e.name, e.code, e.message);
  }
};

for (const n of [0, 1, 16, 1000]) {
  const b = crypto.randomBytes(n);
  print('randomBytes', n, Buffer.isBuffer(b), b.length);
}
const distinct = new Set();
for (let i = 0; i < 50; i++) distinct.add(crypto.randomBytes(8).toString('hex'));
print('distinct', distinct.size);
show('randomBytes negative', () => crypto.randomBytes(-1));
show('randomBytes string', () => crypto.randomBytes('1'));
show('randomBytes huge', () => crypto.randomBytes(2 ** 31));
show('randomBytes callback type', () => crypto.randomBytes(1, 'x'));

const buf = Buffer.alloc(16);
crypto.randomFillSync(buf, 4, 8);
print('randomFillSync range', buf.subarray(0, 4).toString('hex'), buf.subarray(12).toString('hex'),
  buf.subarray(4, 12).some((x) => x !== 0) || 'all zero (improbable)');
const u32 = new Uint32Array(8);
crypto.randomFillSync(u32, 2, 3);
print('randomFillSync typed', u32[0], u32[1], u32[5], u32[6], u32[7], [u32[2], u32[3], u32[4]].some((x) => x !== 0));
const ab = new ArrayBuffer(8);
print('randomFillSync ArrayBuffer', crypto.randomFillSync(ab) === ab);
const dv = new DataView(new ArrayBuffer(12), 4, 4);
crypto.randomFillSync(dv);
print('randomFillSync DataView', new Uint8Array(dv.buffer, 0, 4).join(), new Uint8Array(dv.buffer, 8).join());
show('randomFillSync offset', () => crypto.randomFillSync(Buffer.alloc(4), 5));
show('randomFillSync size', () => crypto.randomFillSync(Buffer.alloc(4), 1, 4));
show('randomFillSync type', () => crypto.randomFillSync([1, 2]));
show('randomFill callback', () => crypto.randomFill(Buffer.alloc(4)));

for (const [min, max] of [[0, 1], [0, 10], [-5, 5], [1000, 1001], [0, 2 ** 48 - 1], [-(2 ** 47), 2 ** 47 - 1]]) {
  let ok = true;
  for (let i = 0; i < 200; i++) {
    const n = crypto.randomInt(min, max);
    if (!Number.isInteger(n) || n < min || n >= max) ok = false;
  }
  print('randomInt', min, max, ok);
}
let one = true;
for (let i = 0; i < 50; i++) if (crypto.randomInt(3) >= 3) one = false;
print('randomInt max only', one);
show('randomInt order', () => crypto.randomInt(10, 5));
show('randomInt range', () => crypto.randomInt(0, 2 ** 48 + 1));
show('randomInt range max', () => crypto.randomInt(2 ** 48 + 1));
show('randomInt float', () => crypto.randomInt(1.5));
show('randomInt unsafe', () => crypto.randomInt(0, 2 ** 53));
show('randomInt callback', () => crypto.randomInt(0, 10, 'x'));

const uuidRe = /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/;
const uuids = new Set();
for (let i = 0; i < 300; i++) uuids.add(crypto.randomUUID());
print('randomUUID', uuids.size, [...uuids].every((u) => uuidRe.test(u)),
  uuidRe.test(crypto.randomUUID({ disableEntropyCache: true })));
show('randomUUID options', () => crypto.randomUUID({ disableEntropyCache: 1 }));
show('randomUUID options type', () => crypto.randomUUID(5));

for (const T of [Int8Array, Uint8Array, Uint8ClampedArray, Int16Array, Uint16Array, Int32Array, Uint32Array, BigInt64Array, BigUint64Array]) {
  const a = new T(4);
  print('getRandomValues', T.name, crypto.getRandomValues(a) === a, a.length);
}
for (const bad of [new Float32Array(1), new Float64Array(1), new ArrayBuffer(4), [1], new DataView(new ArrayBuffer(4)), new Uint8Array(65537)]) {
  try {
    crypto.getRandomValues(bad);
    print('getRandomValues accepted', bad.constructor.name);
  } catch (e) {
    print('getRandomValues', bad.constructor.name, e.name, e.message);
  }
}
print('getRandomValues 65536', crypto.getRandomValues(new Uint8Array(65536)).length);

const steps = [
  (next) => crypto.randomBytes(12, (err, b) => { print('randomBytes async', err, b.length); next(); }),
  (next) => {
    const t = Buffer.alloc(6);
    crypto.randomFill(t, 2, (err, r) => { print('randomFill async', err, r === t, t.subarray(0, 2).toString('hex')); next(); });
  },
  (next) => crypto.randomInt(5, 7, (err, n) => { print('randomInt async', err, n === 5 || n === 6); next(); }),
  (next) => crypto.randomInt(9, (err, n) => { print('randomInt async max', err, n >= 0 && n < 9); next(); }),
];
const run = () => { const s = steps.shift(); if (s) s(run); else print('done'); };
run();
