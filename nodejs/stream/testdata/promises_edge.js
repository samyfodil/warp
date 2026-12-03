// stream/promises against user-visible state: a getter that throws while pipeline decides whether
// its last argument is a stream or the options, and a replaced global Promise.
const OriginalPromise = Promise;
globalThis.Promise = class MyPromise extends OriginalPromise {};
const { Readable, Writable } = require('stream');
const promises = require('stream/promises');
const sink = () => new Writable({ write(c, e, cb) { cb(); } });

(async () => {
  const p = promises.pipeline(Readable.from(['a']), sink());
  print('promise class', p.constructor === OriginalPromise, p.constructor.name);
  await p;
  const f = promises.finished(Readable.from(['a']).resume());
  print('finished class', f.constructor === OriginalPromise);
  await f;
  globalThis.Promise = OriginalPromise;

  const bad = { get [Symbol.asyncIterator]() { throw new Error('boom'); } };
  try {
    await promises.pipeline(Readable.from(['a']), sink(), bad);
    print('iterator getter', 'resolved');
  } catch (err) {
    print('iterator getter', err.message);
  }
  await promises.pipeline(Readable.from(['a']), sink());
  print('after iterator getter', 'resolved');

  try {
    await promises.pipeline(Readable.from(['a']), sink(), { get _readableState() { throw new Error('rs getter'); } });
    print('state getter', 'resolved');
  } catch (err) {
    print('state getter', err.message);
  }
  await promises.pipeline(Readable.from(['a']), sink());
  print('after state getter', 'resolved');
})();
