// The Readable operators: map (with concurrency), filter, flatMap, take, drop, toArray, reduce,
// forEach, some, every, find, asIndexedPairs is gone, and their argument validation and abort.
const { Readable } = require('stream');

(async () => {
  const src = () => Readable.from([1, 2, 3, 4, 5]);
  print('map', (await src().map((x) => x * 10).toArray()).join(','));
  print('async map concurrency', (await src().map(async (x) => {
    await new Promise((r) => setTimeout(r, (6 - x) * 2));
    return x;
  }, { concurrency: 3 }).toArray()).join(','));
  print('filter', (await src().filter((x) => x % 2).toArray()).join(','));
  print('flatMap', (await src().flatMap((x) => [x, -x]).toArray()).join(','));
  print('take', (await src().take(2).toArray()).join(','));
  print('drop', (await src().drop(3).toArray()).join(','));
  print('reduce', await src().reduce((a, b) => a + b, 0));
  print('reduce no initial', await src().reduce((a, b) => a * b));
  const seen = [];
  await src().forEach((x) => { seen.push(x); });
  print('forEach', seen.join(','));
  print('some', await src().some((x) => x > 4), await src().some((x) => x > 5));
  print('every', await src().every((x) => x > 0), await src().every((x) => x > 1));
  print('find', await src().find((x) => x > 2), await src().find((x) => x > 9));
  print('chained', (await src().filter((x) => x > 1).map((x) => x * x).take(2).toArray()).join(','));
  try {
    src().map(42);
  } catch (err) {
    print('map validation', err.code);
  }
  try {
    await src().reduce(null);
  } catch (err) {
    print('reduce validation', err.code);
  }
  try {
    await Readable.from([]).reduce((a, b) => a + b);
  } catch (err) {
    print('reduce empty', err.name, err.code);
  }
  try {
    src().take(-1);
  } catch (err) {
    print('take range', err.code);
  }
  const ac = new AbortController();
  const p = Readable.from((async function* () {
    yield 1;
    await new Promise((r) => setTimeout(r, 50));
    yield 2;
  })()).toArray({ signal: ac.signal });
  setTimeout(() => ac.abort(), 5);
  try {
    await p;
  } catch (err) {
    print('toArray aborted', err.name);
  }
  print('all done');
})();
