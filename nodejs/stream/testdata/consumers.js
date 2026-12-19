// stream/consumers: its async functions over node streams, web streams, async generators and plain
// async iterables; multibyte text split across chunks; the errors of a source, of a chunk and of
// JSON; the iterator closed when the body throws; and the ticks each takes to settle.
const consumers = require('stream/consumers');
const { arrayBuffer, blob, buffer, text, json } = consumers;
const { Readable } = require('stream');
const { ReadableStream } = require('stream/web');

const keys = (o) => Object.getOwnPropertyNames(o).join();
const AsyncFunction = Object.getPrototypeOf(async function () {});
print(Object.keys(consumers).join(), consumers === require('node:stream/consumers'));
for (const f of [arrayBuffer, blob, buffer, text, json]) print(f.name, f.length, keys(f), Object.getPrototypeOf(f) === AsyncFunction);

// An async iterable of values, each step a resolved promise.
const values = (...v) => ({
  [Symbol.asyncIterator]() {
    let i = 0;
    return { next: () => Promise.resolve(i < v.length ? { done: false, value: v[i++] } : { done: true, value: undefined }) };
  },
});

async function ticks(label, f) {
  let n = 0;
  let done = false;
  const p = f().then(() => { done = true; });
  const count = () => { if (!done && n < 100) { n++; return Promise.resolve().then(count); } };
  count();
  await p;
  print('ticks', label, n);
}

(async () => {
  print('text', await text(Readable.from(['a', Buffer.from('b'), new Uint8Array([0xc3]), new Uint8Array([0xa9])])));
  print('text split euro', JSON.stringify(await text(Readable.from([Buffer.from([0xe2, 0x82]), Buffer.from([0xac])]))));
  print('text dangling', JSON.stringify(await text(Readable.from([Buffer.from([0xe2, 0x82])]))));
  print('json', JSON.stringify(await json(Readable.from(['{"a":', '[1,2]}']))));
  try { await json(Readable.from(['{bad'])); } catch (e) { print('json bad', e.name, e.message); }
  const b = await blob(Readable.from([Buffer.from('ab'), 'cd', new Uint8Array([101])]));
  print('blob', b.constructor.name, b.size, JSON.stringify(b.type), await b.text());
  const ab = await arrayBuffer(Readable.from([Buffer.from('xyz')]));
  print('arrayBuffer', ab.constructor.name, ab.byteLength, [...new Uint8Array(ab)].join());
  const buf = await buffer(Readable.from([Buffer.from('xy'), 'z']));
  print('buffer', Buffer.isBuffer(buf), buf.toString());
  print('empty', JSON.stringify(await text(Readable.from([]))), (await buffer(values())).length, (await blob(values())).size);

  const rs = new ReadableStream({ start(c) { c.enqueue(new TextEncoder().encode('web')); c.enqueue('!'); c.close(); } });
  print('web text', await text(rs));
  async function* gen() { yield 'g1'; yield Buffer.from('g2'); }
  print('gen buffer', (await buffer(gen())).toString());
  print('sync iterable', await text(['s', 'y']));

  for (const [label, f] of [
    ['text 5', () => text(5)],
    ['blob null', () => blob(null)],
    ['json undefined', () => json()],
    ['text number chunk', () => text(Readable.from([1], { objectMode: true }))],
    ['buffer object chunk', () => buffer(values({}))],
    ['json number chunk', () => json(values(7))],
  ]) {
    try { print(label, await f()); } catch (e) { print(label, 'threw', e.name, e.code, e.message); }
  }
  const failing = new Readable({ read() { this.destroy(new Error('boom')); } });
  try { await text(failing); } catch (e) { print('stream error', e.message, failing.destroyed); }

  let returned = 0;
  const closable = {
    [Symbol.asyncIterator]() {
      let i = 0;
      return { next: async () => ({ done: i > 2, value: i++ }), return: async () => { returned++; return { done: true }; } };
    },
  };
  try { await text(closable); } catch (e) { print('closed', e.name, returned); }
  await blob(closable);
  print('not closed at end', returned);

  await ticks('text', () => text(values('a', 'b')));
  await ticks('json', () => json(values('[1', ']')));
  await ticks('blob', () => blob(values('a', 'b')));
  await ticks('arrayBuffer', () => arrayBuffer(values('a', 'b')));
  await ticks('buffer', () => buffer(values('a', 'b')));
  await ticks('text empty', () => text(values()));
  print('returns a promise', text(values()) instanceof Promise);
})();
