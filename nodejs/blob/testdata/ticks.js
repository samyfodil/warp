// The ticks arrayBuffer(), text() and bytes() take to settle: node pulls a blob's entries one at a
// time, a microtask between pulls, so the count follows the entries a blob holds: its parts, empty
// ones too, a nested blob's flattened, and a slice's, which starts in the entry its start is in, or
// at the end of.
async function ticks(label, f) {
  let n = 0, done = false;
  const p = f().then(() => { done = true; });
  const count = () => { if (!done && n < 100) { n++; return Promise.resolve().then(count); } };
  count();
  await p;
  print(label, n);
}

(async () => {
  const two = new Blob(['abc', 'def']);
  const shapes = {
    none: [], empty: [''], one: ['a'], two: ['a', 'b'], emptyFirst: ['', 'a'], emptyMid: ['a', '', 'b'],
    emptyAll: ['', ''], nested: [new Blob(['a', 'b'])], mixed: ['a', new Blob(['b', 'c'])],
    buffers: [new Uint8Array([1, 2]), new ArrayBuffer(3)], emptyBuffer: [new Uint8Array(0)],
    big: ['x'.repeat(1 << 20)], emptyBlob: [new Blob([])], blobOfEmpty: [new Blob([''])],
  };
  const blobs = Object.entries(shapes).map(([k, parts]) => [k, new Blob(parts)]);
  for (const [k, a, b] of [['s11', 1, 1], ['s12', 1, 2], ['s03', 0, 3], ['s34', 3, 4], ['s36', 3, 6], ['s06', 0, 6], ['s00', 0, 0], ['s26', 2, 6], ['s-2', -2]]) {
    blobs.push([k, two.slice(a, b)]);
  }
  blobs.push(['sliceOfSlice', two.slice(1, 5).slice(1, 3)], ['sliceEmptyFirst', new Blob(['', 'a']).slice(0, 1)]);
  for (const [k, b] of blobs) {
    await ticks('arrayBuffer ' + k, () => b.arrayBuffer());
    await ticks('text ' + k, () => b.text());
    await ticks('bytes ' + k, () => b.bytes());
  }
  const b = new Blob(['a', 'b']);
  const order = [];
  b.text().then(() => order.push('text'));
  b.arrayBuffer().then(() => order.push('arrayBuffer'));
  new Blob([]).text().then(() => order.push('empty text'));
  b.bytes().then(() => order.push('bytes'));
  await new Promise((r) => setTimeout(r, 1));
  print(order.join());
})();
