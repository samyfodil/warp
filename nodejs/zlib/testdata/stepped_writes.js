// Asynchronous writes small enough for the loop to step itself, and ones it hands to the thread
// pool: a write completes after the ticks queued when it returns (its first 'data' and callback
// come after them), the streams' bytes are those of the one-shot functions (flushed streams: their
// lengths), and inflating them gives the input back.
const zlib = require('zlib');

const small = Buffer.from('<p>warp streams a page</p>'.repeat(160)); // 4 KB
const big = Buffer.from('a page larger than the loop steps itself, '.repeat(1600)); // 67 KB

function pieces(buf, n) {
  const out = [];
  for (let i = 0; i < n; i++) out.push(buf.subarray((i * buf.length) / n | 0, ((i + 1) * buf.length) / n | 0));
  return out;
}

function run(make, chunks, flushEach) {
  return new Promise((resolve, reject) => {
    const z = make();
    const out = [];
    const order = [];
    let calls = 0;
    z.on('data', (d) => {
      if (!order.includes('data')) order.push('data');
      out.push(d);
    });
    z.on('error', reject);
    z.on('end', () => resolve({ out: Buffer.concat(out), first: order.slice(0, 3).join(','), calls }));
    let i = 0;
    const next = () => {
      if (i === chunks.length) {
        z.end();
        return;
      }
      z.write(chunks[i++], () => {
        if (++calls === 1) order.push('cb');
      });
      if (i === 1) process.nextTick(() => order.push('tick'));
      if (flushEach) z.flush(zlib.constants.Z_SYNC_FLUSH, next);
      else setImmediate(next);
    };
    next();
  });
}

(async () => {
  const cases = [
    ['small, 20 flushed writes', small, pieces(small, 20), true],
    ['small, 20 writes', small, pieces(small, 20), false],
    ['big, one write', big, [big], false],
    ['big, one flushed write', big, [big], true],
    ['small then big then small', Buffer.concat([small, big, small]), [small, big, small], false],
  ];
  for (const [name, input, chunks, flushEach] of cases) {
    const r = await run(() => zlib.createGzip(), chunks, flushEach);
    const back = zlib.gunzipSync(r.out).equals(input);
    const same = flushEach ? r.out.length : r.out.equals(zlib.gzipSync(input));
    print(name, 'first', r.first, 'calls', r.calls, 'inflates back', back, flushEach ? 'length' : 'as gzipSync', same);
  }
  const packed = zlib.gzipSync(Buffer.concat([big, big, big]));
  const r = await run(() => zlib.createGunzip(), pieces(packed, 40), false);
  print('gunzip in 40 writes', 'first', r.first, 'calls', r.calls, 'bytes back', r.out.equals(Buffer.concat([big, big, big])));
  const d = await run(() => zlib.createDeflateRaw({ level: 9 }), pieces(big, 7), true);
  print('raw level 9, 7 flushed writes', 'first', d.first, 'length', d.out.length, 'inflates back', zlib.inflateRawSync(d.out).equals(big));
})();
