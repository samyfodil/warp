// fs streams: createReadStream (start / end, highWaterMark chunking, encoding, the open / ready /
// close events, bytesRead, pending, missing files), createWriteStream (flags, start, bytesWritten,
// writev from cork, the fd and autoClose options), copying with pipe and with pipeline, the
// FileHandle streams and readLines, fs.writev, and the ReadStream / WriteStream classes.
const fs = require('fs');
const fsp = require('fs/promises');
const path = require('path');
const { pipeline } = require('stream/promises');
const { Transform } = require('stream');
const T = TMP;
const p = (...a) => path.join(T, ...a);
const rel = (s) => (typeof s === 'string' ? s.split(T).join('<tmp>') : s);

const tasks = [];
function task(name, fn) { tasks.push([name, fn]); }

const alphabet = 'abcdefghijklmnopqrstuvwxyz';
fs.writeFileSync(p('abc.txt'), alphabet);
fs.writeFileSync(p('lines.txt'), 'first\nsecond\r\nthird\n\nlast');

task('read whole', (done) => {
  const rs = fs.createReadStream(p('abc.txt'));
  const events = [];
  rs.on('open', (fd) => events.push('open:' + typeof fd));
  rs.on('ready', () => events.push('ready'));
  const chunks = [];
  rs.on('data', (c) => chunks.push(c));
  rs.on('end', () => events.push('end'));
  rs.on('close', () => {
    events.push('close');
    print('read whole', Buffer.concat(chunks).toString(), rs.bytesRead, events.join(','),
          rel(rs.path), rs.pending, rs.destroyed);
    done();
  });
  print('pending before open', rs.pending, rs instanceof fs.ReadStream, rs.readableHighWaterMark);
});

task('start/end/hwm', (done) => {
  const rs = fs.createReadStream(p('abc.txt'), { start: 2, end: 11, highWaterMark: 4, encoding: 'utf8' });
  const chunks = [];
  rs.on('data', (c) => chunks.push(c));
  rs.on('end', () => { print('ranged', chunks.join('|'), rs.bytesRead); });
  rs.on('close', done);
});

task('missing file', (done) => {
  const rs = fs.createReadStream(p('nope.txt'));
  rs.on('error', (err) => {
    print('missing', err.code, err.syscall, rel(err.message));
  });
  rs.on('close', () => { print('closed after error', rs.destroyed); done(); });
});

task('bad options', (done) => {
  try {
    fs.createReadStream(p('abc.txt'), { start: 5, end: 2 });
  } catch (err) {
    print('start > end', err.code, err.message);
  }
  try {
    fs.createReadStream(p('abc.txt'), { start: -1 });
  } catch (err) {
    print('negative start', err.code);
  }
  try {
    fs.createReadStream(42);
  } catch (err) {
    print('bad path', err.code);
  }
  done();
});

task('write and append', (done) => {
  const ws = fs.createWriteStream(p('out.txt'));
  print('write pending', ws.pending, ws instanceof fs.WriteStream);
  ws.write('hello ');
  ws.write(Buffer.from('world'));
  ws.end('\n', () => {
    print('bytesWritten', ws.bytesWritten, JSON.stringify(fs.readFileSync(p('out.txt'), 'utf8')));
    const ap = fs.createWriteStream(p('out.txt'), { flags: 'a' });
    ap.end('again\n');
    ap.on('close', () => {
      print('appended', JSON.stringify(fs.readFileSync(p('out.txt'), 'utf8')));
      const at = fs.createWriteStream(p('out.txt'), { flags: 'r+', start: 6 });
      at.end('WORLD');
      at.on('finish', () => {
        at.on('close', () => {
          print('positioned', JSON.stringify(fs.readFileSync(p('out.txt'), 'utf8')));
          done();
        });
      });
    });
  });
});

task('cork -> writev', (done) => {
  const ws = fs.createWriteStream(p('corked.txt'));
  ws.cork();
  ws.write('1');
  ws.write('2');
  ws.write('3');
  process.nextTick(() => ws.uncork());
  ws.end('4');
  ws.on('close', () => {
    print('corked', fs.readFileSync(p('corked.txt'), 'utf8'), ws.bytesWritten);
    done();
  });
});

task('write error', (done) => {
  const ws = fs.createWriteStream(p('no', 'such', 'dir', 'x.txt'));
  ws.on('error', (err) => print('write open error', err.code, err.syscall));
  ws.on('close', () => { print('write stream closed', ws.destroyed); done(); });
  ws.write('x');
});

task('pipe copy', (done) => {
  const big = Buffer.alloc(200000);
  for (let i = 0; i < big.length; i++) big[i] = i % 251;
  fs.writeFileSync(p('big.bin'), big);
  const rs = fs.createReadStream(p('big.bin'), { highWaterMark: 16384 });
  const ws = fs.createWriteStream(p('big.copy'));
  let chunks = 0;
  rs.on('data', () => chunks++);
  rs.pipe(ws);
  ws.on('finish', () => {
    const copy = fs.readFileSync(p('big.copy'));
    print('pipe copy', copy.length, copy.equals(big), chunks);
    done();
  });
});

task('pipeline transform', async (done) => {
  await pipeline(
    fs.createReadStream(p('abc.txt'), { highWaterMark: 5 }),
    new Transform({ transform(c, e, cb) { cb(null, String(c).toUpperCase()); } }),
    fs.createWriteStream(p('upper.txt')),
  );
  print('pipeline', fs.readFileSync(p('upper.txt'), 'utf8'));
  done();
});

task('fd option', (done) => {
  const fd = fs.openSync(p('abc.txt'), 'r');
  const rs = fs.createReadStream(null, { fd, autoClose: false, end: 3 });
  let s = '';
  rs.on('data', (c) => { s += c; });
  rs.on('end', () => {
    print('fd stream', s, rs.fd === fd);
    // autoClose false leaves the fd open.
    print('fd still open', fs.fstatSync(fd).size);
    fs.closeSync(fd);
    done();
  });
});

task('filehandle streams', async (done) => {
  const fh = await fsp.open(p('abc.txt'), 'r');
  const chunks = [];
  for await (const c of fh.createReadStream({ start: 20, encoding: 'utf8' })) chunks.push(c);
  print('handle read', chunks.join(''));
  let closed = false;
  try {
    await fh.stat();
  } catch (err) {
    closed = err.code;
  }
  print('handle closed by stream', closed);
  const wh = await fsp.open(p('fh.txt'), 'w');
  const ws = wh.createWriteStream();
  ws.end('via handle');
  await new Promise((r) => ws.on('close', r));
  print('handle write', fs.readFileSync(p('fh.txt'), 'utf8'));
  done();
});

task('readLines', async (done) => {
  const fh = await fsp.open(p('lines.txt'));
  const lines = [];
  for await (const line of fh.readLines()) lines.push(JSON.stringify(line));
  print('readLines', lines.join(','));
  done();
});

task('writev', (done) => {
  const fd = fs.openSync(p('v.txt'), 'w');
  const n = fs.writevSync(fd, [Buffer.from('ab'), new Uint8Array([99, 100])]);
  fs.writev(fd, [Buffer.from('EF')], 1, (err, written, bufs) => {
    print('writev', n, err, written, bufs.length);
    fs.closeSync(fd);
    print('writev content', fs.readFileSync(p('v.txt'), 'utf8'));
    done();
  });
});

task('classes', (done) => {
  const rs = new fs.ReadStream(p('abc.txt'), { end: 1 });
  const rs2 = fs.ReadStream(p('abc.txt'), { end: 1 });
  print('ReadStream without new', rs2 instanceof fs.ReadStream, fs.FileReadStream === fs.ReadStream);
  rs2.destroy();
  let s = '';
  rs.on('data', (c) => { s += c; });
  rs.on('close', () => {
    print('class read', s, typeof rs.close);
    const ws = new fs.WriteStream(p('cls.txt'));
    ws.close((err) => {
      print('WriteStream close', err, fs.existsSync(p('cls.txt')));
      done();
    });
  });
});

(async () => {
  for (const [name, fn] of tasks) {
    await new Promise((resolve) => fn(resolve));
  }
  print('all done');
})();
