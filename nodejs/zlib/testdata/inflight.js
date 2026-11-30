// Asynchronous writes in flight on many streams at once, while the collector runs: a stream's
// handle stays alive from one chunk's write to the next, which the first one's callback starts.
const zlib = require('zlib');

const big = Buffer.from('warp '.repeat(1 << 14));
const n = 300;
let done = 0, bad = 0;
for (let i = 0; i < n; i++) {
  zlib.gzip(big, (err, out) => {
    if (err || !zlib.gunzipSync(out).equals(big)) bad++;
    if (++done === n) print('done', done, 'bad', bad);
  });
}
