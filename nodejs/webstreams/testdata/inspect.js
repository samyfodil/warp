const util = require('util');
const ts = new TransformStream();
print(util.inspect(ts, { depth: 1 }).endsWith('backpressure: true }') || util.inspect(ts, { depth: 1 }).endsWith('backpressure: true\n}'));
print(util.inspect(new CountQueuingStrategy({ highWaterMark: 3 })));
print(util.inspect(new ByteLengthQueuingStrategy({ highWaterMark: 4 })));
const rs = new ReadableStream({ type: 'bytes' });
print(util.inspect(rs, { depth: 1 }));
print(util.inspect(new WritableStream(), { depth: 1 }));
for (const hwm of [NaN, 'abc', '7', -1, Infinity, null, true, 1.5]) {
  for (const S of [CountQueuingStrategy, ByteLengthQueuingStrategy]) {
    const s = new S({ highWaterMark: hwm });
    print(S.name, String(hwm), Object.is(s.highWaterMark, NaN) ? 'NaN' : s.highWaterMark, util.inspect(s));
    for (const make of [() => new ReadableStream({}, s), () => new WritableStream({}, s), () => new TransformStream({}, s)]) {
      try {
        make();
        print('  accepted');
      } catch (e) {
        print('  throws', e.name, e.code);
      }
    }
  }
}
