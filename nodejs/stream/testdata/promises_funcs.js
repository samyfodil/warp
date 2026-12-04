const { Readable, Writable } = require('stream');
const promises = require('stream/promises');
const sink = (out) => new Writable({ write(c, e, cb) { out.push(String(c)); cb(); } });

(async () => {
  await promises.pipeline(Readable.from(['a']), sink([]));
  await promises.pipeline(Readable.from(['a']), sink([]), { end: true });
  const before = hostFunctionCount();
  const out = [];
  for (let i = 0; i < 50; i++) await promises.pipeline(Readable.from([String(i)]), sink(out));
  for (let i = 0; i < 50; i++) await promises.pipeline(Readable.from(['x']), sink(out), { end: true });
  print('pipeline', out.length, out[49], out[99], hostFunctionCount() - before);
})();
