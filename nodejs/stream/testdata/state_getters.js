// The writable* and readable* flag getters read from hot code, over the states a stream goes through.
const { Writable, Readable, PassThrough } = require('stream');

function probe(w, r) {
  let k = 0;
  for (let i = 0; i < 3000; i++) {
    if (w.destroyed) k += 1;
    if (w.writable) k += 2;
    if (w.writableEnded) k += 4;
    if (w.writableFinished) k += 8;
    if (w.writableNeedDrain) k += 16;
    if (w.closed) k += 32;
    if (r.destroyed) k += 64;
    if (r.readableEnded) k += 128;
    if (r.closed) k += 256;
    if (r.readableObjectMode) k += 512;
  }
  return k;
}

const w = new Writable({ highWaterMark: 1, write(c, e, cb) { setImmediate(cb); } });
const r = new Readable({ objectMode: true, read() {} });
print('fresh', probe(w, r));
w.write('x');
print('needdrain', w.writableNeedDrain, probe(w, r));
w.on('drain', () => {
  w.end();
  print('ending', w.writable, w.writableEnded, probe(w, r));
  w.on('finish', () => {
    print('finished', w.writable, w.writableFinished, probe(w, r));
    r.push(null);
    r.resume();
    r.on('end', () => {
      print('rended', probe(w, r));
      w.destroy();
      r.destroy();
      print('destroyed', w.destroyed, r.destroyed, w.writable, probe(w, r));
      w.on('close', () => print('closed', w.closed, r.closed, probe(w, r)));
    });
  });
});

const dup = new PassThrough();
function duplexProbe(d) { let k = 0; for (let i = 0; i < 3000; i++) { if (d.destroyed) k++; } return k; }
print('duplex', dup.destroyed, dup.writable, dup.readableObjectMode, dup.closed, duplexProbe(dup));
dup._readableState.destroyed = true;
print('duplex half', dup.destroyed, duplexProbe(dup));
dup._readableState.destroyed = false;
dup.destroy();
print('duplex destroyed', dup.destroyed, dup.writable, dup.closed, duplexProbe(dup));
dup.destroyed = false;
print('duplex revived', dup.destroyed, duplexProbe(dup));
const plain = Object.create(Writable.prototype);
print('stateless', plain.destroyed);

const fat = new Writable({ write(c, e, cb) { cb(); } });
for (let i = 0; i < 150; i++) fat['x' + i] = i;
function fatProbe(w) { let k = 0; for (let i = 0; i < 3000; i++) { if (w.destroyed) k += 1; if (w.writable) k += 2; if (w.writableEnded) k += 4; } return k; }
print('fat', fatProbe(fat));
fat.end();
print('fat ended', fatProbe(fat));
fat.destroy();
print('fat destroyed', fatProbe(fat));
