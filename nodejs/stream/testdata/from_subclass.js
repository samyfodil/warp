// Readable.from awaits as the engine does: a promise of a subclass takes the extra thenable
// jobs, so it interleaves with a chain of jobs differently from a native promise.
const { Readable } = require('stream');
class MyP extends Promise {}

function run(name, make) {
  return new Promise((resolve) => setImmediate(() => {
    const order = [];
    const r = make();
    let chain = Promise.resolve();
    for (let i = 1; i <= 12; i++) chain = chain.then(() => order.push('p' + i));
    r.on('data', (d) => order.push('data:' + d));
    r.on('end', () => setImmediate(() => { print(name, order.join(',')); resolve(); }));
  }));
}

(async () => {
  for (const P of [Promise, MyP]) {
    await run('async iterator ' + P.name, () => Readable.from({
      i: 0,
      [Symbol.asyncIterator]() { return this; },
      next() { return P.resolve(this.i < 2 ? { value: this.i++, done: false } : { value: undefined, done: true }); },
    }));
    await run('sync iterable ' + P.name, () => Readable.from([P.resolve('a'), 'b']));
  }
})();
