// fs streams, every path of lib/internal/fs/streams.js: the classes' shape, option validation, the
// fs override (short reads and writes, EAGAIN, errors, writev only), a patched open(), destroying
// during I/O (a write callback that writes again and destroys), flush, autoClose false, signal,
// emitClose, positions, a read size that is no number, the writev retry with no global Buffer, and
// FileHandle streams with their bound close listener.
const fs = require('fs');
const fsp = require('fs/promises');
const path = require('path');
const util = require('util');
const T = TMP;
const p = (...a) => path.join(T, ...a);
// A path under TMP as <tmp>/..., with node's Windows separators (inspect doubles them) as slashes.
const rel = (s) => {
  if (typeof s !== 'string') return s;
  s = s.split(T.replaceAll('\\', '\\\\')).join('<tmp>').split(T).join('<tmp>');
  return s.replace(/<tmp>[^'"\s,]*/g, (m) => m.replace(/\\\\|\\/g, '/'));
};
const E = (err) => (err ? [err.name, err.code, rel(err.message)].join('|') : String(err));
const tryit = (fn) => { try { return fn(); } catch (err) { return 'throws ' + E(err); } };

const tasks = [];
function task(name, fn) { tasks.push([name, fn]); }

const alphabet = 'abcdefghijklmnopqrstuvwxyz';
fs.writeFileSync(p('abc.txt'), alphabet);
fs.writeFileSync(p('empty.txt'), '');

function wrapFs(log, over = {}) {
  const o = {
    open(pth, flags, mode, cb) { log.push('open:' + flags + ':' + mode.toString(8)); fs.open(pth, flags, mode, cb); },
    close(fd, cb) { log.push('close'); fs.close(fd, cb); },
    read(fd, buf, off, len, pos, cb) { log.push('read:' + len + ':' + pos); fs.read(fd, buf, off, len, pos, cb); },
    write(fd, buf, off, len, pos, cb) { log.push('write:' + len + ':' + pos); fs.write(fd, buf, off, len, pos, cb); },
    writev(fd, bufs, pos, cb) { log.push('writev:' + bufs.length + ':' + pos); fs.writev(fd, bufs, pos, cb); },
    fsync(fd, cb) { log.push('fsync'); fs.fsync(fd, cb); },
    ...over,
  };
  for (const k of Object.keys(o)) if (o[k] === null) delete o[k];
  return o;
}

task('shape', (done) => {
  for (const C of [fs.ReadStream, fs.WriteStream]) {
    print('class', C.name, C.length, Object.getPrototypeOf(C.prototype) === (C === fs.ReadStream ? require('stream').Readable : require('stream').Writable).prototype);
    for (const k of Reflect.ownKeys(C.prototype)) {
      const d = Object.getOwnPropertyDescriptor(C.prototype, k);
      const f = typeof d.value === 'function' ? d.value : d.get;
      print(' proto', String(k), d.enumerable, d.configurable, d.writable, 'get' in d, 'set' in d && !!d.set, f && f.name, f && f.length);
    }
  }
  const rs = fs.createReadStream(p('abc.txt'));
  const ws = fs.createWriteStream(p('shape.txt'));
  print('rs own', Reflect.ownKeys(rs).map(String).join(','));
  print('ws own', Reflect.ownKeys(ws).map(String).join(','));
  print('rs inspect', rel(util.inspect(rs, { depth: 0 })));
  print('ws inspect', rel(util.inspect(ws, { depth: 0 })));
  print('flags', rs.flags, rs.mode.toString(8), ws.flags, ws.mode.toString(8), rs.start, rs.end, rs.pos, ws.start, ws.pos, ws.flush);
  // A write stream's highWaterMark is the platform's default: 16 KiB on Windows, 64 KiB elsewhere.
  print('autoClose', rs.autoClose, ws.autoClose, rs.readableHighWaterMark,
        ws.writableHighWaterMark === require('stream').getDefaultHighWaterMark(false));
  rs.autoClose = false; ws.autoClose = false;
  print('autoClose set', rs.autoClose, ws.autoClose, rs._readableState.autoDestroy, ws._writableState.autoDestroy);
  rs.autoClose = true; ws.autoClose = true;
  const urlStream = fs.createReadStream(new URL('file://' + p('abc.txt')));
  print('url path', rel(urlStream.path));
  urlStream.destroy();
  print('close methods', rs.close.name, rs.close.length, ws.close.name, ws.close.length, ws.destroySoon === ws.end, ws.destroySoon === fs.WriteStream.prototype.end);
  rs.destroy(); ws.destroy();
  let open = 3;
  for (const stream of [rs, ws, urlStream]) stream.on('close', () => { if (--open === 0) done(); });
});

task('validation', (done) => {
  const mk = (f) => tryit(() => { const s = f(); s.on('error', () => {}); s.destroy(); return 'ok'; });
  const RS = (a, b) => () => fs.createReadStream(a, b);
  const WS = (a, b) => () => fs.createWriteStream(a, b);
  const f = p('abc.txt');
  print('rs path', mk(RS(undefined)), mk(RS(null)), mk(RS({})), mk(RS(12)), mk(RS('a\0b')));
  print('rs start', mk(RS(f, { start: 1.5 })), mk(RS(f, { start: '1' })), mk(RS(f, { start: -1 })), mk(RS(f, { start: 2 ** 53 })));
  print('rs end', mk(RS(f, { end: 'x' })), mk(RS(f, { end: -2 })), mk(RS(f, { end: Infinity })), mk(RS(f, { start: 3, end: 2 })), mk(RS(f, { start: 3, end: 3 })));
  print('rs opts', mk(RS(f, 'utf8')), mk(RS(f, 5)), mk(RS(f, 'bogus')), mk(RS(f, null)), mk(RS(f, { encoding: 'bogus' })));
  print('rs flags', mk(RS(f, { flags: 'zz' })));
  print('rs fd', mk(RS(null, { fd: 'x' })), mk(RS(null, { fd: {} })), mk(RS(null, { fd: -1 })), mk(RS(null, { fd: 1.5 })), mk(RS(null, { fd: 2 ** 31 })));
  const log = [];
  print('rs fs', mk(RS(f, { fs: {} })), mk(RS(f, { fs: { open() {} } })), mk(RS(f, { fs: { open() {}, read() {} } })),
        mk(RS(f, { fs: { open() {}, read() {}, close: 1 } })), mk(RS(f, { fs: { open() {}, read() {}, close() {} } })),
        mk(RS(f, { autoClose: false, fs: { open() {}, read() {} } })));
  print('rs fd+fs', mk(RS(null, { fd: 0, fs: { read() {}, close() {} } })), mk(RS(null, { fd: 0, autoClose: false, fs: { read() {} } })));
  print('ws path', mk(WS(undefined)), mk(WS(12)), mk(WS({})));
  print('ws start', mk(WS(f, { start: 1.5 })), mk(WS(f, { start: -1 })), mk(WS(f, { start: 'a' })));
  print('ws flush', mk(WS(f, { flush: 'yes', flags: 'r' })), mk(WS(f, { flush: null, flags: 'r' })), mk(WS(f, { flush: true, flags: 'r' })), mk(WS(f, { flush: 0, flags: 'r' })));
  print('ws fs', mk(WS(f, { fs: { open() {} } })), mk(WS(f, { fs: { open() {}, write: 1 } })), mk(WS(f, { fs: { open() {}, writev: 'x' } })),
        mk(WS(f, { fs: { open() {}, write() {}, close() {} } })), mk(WS(f, { fs: { open() {}, writev() {} }, autoClose: false })),
        mk(WS(f, { fs: { open() {}, write() {} }, autoClose: false })), mk(WS(f, { fs: { open() {}, write() {}, close() {} }, flush: true })),
        mk(WS(f, { fs: { open() {}, write() {} }, flush: true, autoClose: false })));
  print('ws fd', mk(WS(null, { fd: 'x' })), mk(WS(null, { fd: -4 })), mk(WS(null, { fd: 1.5 })));
  fsp.open(f).then((fh) => {
    print('fh+fs', mk(RS(null, { fd: fh, fs: { read() {}, close() {} } })), mk(WS(null, { fd: fh, fs: { write() {}, close() {} } })));
    return fh.close();
  }).then(() => setTimeout(done, 10));
});

task('fs override read', (done) => {
  const log = [];
  const short = wrapFs(log, {
    read(fd, buf, off, len, pos, cb) {
      log.push('read:' + len + ':' + pos);
      fs.read(fd, buf, off, Math.min(len, 5), pos, cb);
    },
  });
  const rs = fs.createReadStream(p('abc.txt'), { fs: short, start: 1, end: 17, highWaterMark: 8, flags: 'r', mode: 0o600 });
  const chunks = [];
  rs.on('data', (c) => chunks.push(c.toString() + '/' + c.length));
  rs.on('close', () => {
    print('short reads', chunks.join(','), rs.bytesRead, rs.pos, log.join(' '));
    done();
  });
});

task('fs override read no position', (done) => {
  const log = [];
  const rs = fs.createReadStream(p('abc.txt'), { fs: wrapFs(log), end: 12, highWaterMark: 5 });
  let n = 0;
  rs.on('data', (c) => { n += c.length; });
  rs.on('close', () => { print('no start', n, rs.pos, rs.bytesRead, log.join(' ')); done(); });
});

task('fs override errors', (done) => {
  const log = [];
  const eopen = Object.assign(new Error('open boom'), { code: 'EBOOM' });
  const rs = fs.createReadStream(p('abc.txt'), { fs: wrapFs(log, { open(a, b, c, cb) { log.push('open'); cb(eopen); } }) });
  rs.on('error', (e) => log.push('error:' + E(e)));
  rs.on('close', () => {
    print('open error', log.join(' '), rs.destroyed, rs.pending, rs.fd);
    const log2 = [];
    const eread = Object.assign(new Error('read boom'), { code: 'EREAD' });
    const rs2 = fs.createReadStream(p('abc.txt'), { fs: wrapFs(log2, { read(fd, b, o, l, pos, cb) { log2.push('read'); cb(eread, 0, b); } }) });
    rs2.on('error', (e) => log2.push('error:' + E(e)));
    rs2.on('data', () => log2.push('data'));
    rs2.on('close', () => {
      print('read error', log2.join(' '), rs2.destroyed, rs2.fd);
      const log3 = [];
      const eclose = Object.assign(new Error('close boom'), { code: 'ECLOSE' });
      const rs3 = fs.createReadStream(p('abc.txt'), { fs: wrapFs(log3, { close(fd, cb) { log3.push('close'); fs.close(fd, () => cb(eclose)); } }) });
      rs3.on('error', (e) => log3.push('error:' + E(e)));
      rs3.resume();
      rs3.on('close', () => {
        print('close error', log3.join(' '), rs3.destroyed, rs3.fd);
        const rs4 = fs.createReadStream(p('abc.txt'), { fs: wrapFs([], { read(fd, b, o, l, pos, cb) { cb(eread, 0, b); } }) });
        const rs5 = fs.createReadStream(p('abc.txt'), { fs: wrapFs([], { close(fd, cb) { fs.close(fd, () => cb(eclose)); } }) });
        rs4.on('error', (e) => print('both', E(e)));
        rs4.on('close', () => { rs5.on('error', (e) => print('close only', E(e))); rs5.on('close', done); rs5.destroy(); });
        rs4.resume();
      });
    });
  });
});

task('read gets zero bytes', (done) => {
  const log = [];
  const rs = fs.createReadStream(p('empty.txt'), { fs: wrapFs(log) });
  const ev = [];
  rs.on('data', () => ev.push('data'));
  rs.on('end', () => ev.push('end'));
  rs.on('close', () => { print('empty', ev.join(','), rs.bytesRead, log.join(' ')); done(); });
});

task('end 0 and start past end', (done) => {
  const rs = fs.createReadStream(p('abc.txt'), { end: 0 });
  let s = '';
  rs.on('data', (c) => { s += c; });
  rs.on('close', () => {
    print('end 0', JSON.stringify(s), rs.bytesRead);
    const r2 = fs.createReadStream(p('abc.txt'), { start: 100 });
    let n = 0;
    r2.on('data', (c) => { n += c.length; });
    r2.on('close', () => {
      print('start past end', n, r2.pos);
      const r3 = fs.createReadStream(p('abc.txt'), { start: 10, end: 5000, highWaterMark: 7 });
      const parts = [];
      r3.on('data', (c) => parts.push(c.length));
      r3.on('close', () => { print('end past size', parts.join(','), r3.pos); done(); });
    });
  });
});

task('read: no new when options.fd, autoClose false', (done) => {
  const fd = fs.openSync(p('abc.txt'), 'r');
  const rs = fs.createReadStream('ignored', { fd, autoClose: false, start: 4, highWaterMark: 3 });
  print('fd given', rs.fd === fd, rs.path, rs.flags, rs.pending, rs.autoClose);
  let s = '';
  rs.on('data', (c) => { s += c; });
  rs.on('end', () => {
    print('after end', s, rs.destroyed, rs.closed, rs.fd === fd, rs.pending);
    rs.close((err) => {
      print('close cb', err, rs.destroyed, rs.fd, rs.pending);
      const check = () => { print('fd closed', tryit(() => fs.fstatSync(fd))); done(); };
      if (rs.closed) check(); else rs.on('close', check);
    });
  });
});

task('read autoClose false without close', (done) => {
  const fd = fs.openSync(p('abc.txt'), 'r');
  const rs = fs.createReadStream(null, { fd, autoClose: false, end: 2 });
  rs.on('data', () => {});
  rs.on('end', () => setTimeout(() => {
    print('still open', rs.destroyed, rs.closed, fs.fstatSync(fd).size);
    fs.closeSync(fd);
    done();
  }, 5));
});

task('destroy during read', (done) => {
  const log = [];
  // The read's callback is held back while the stream is destroyed.
  const slow = wrapFs(log, {
    read(fd, buf, off, len, pos, cb) {
      log.push('read');
      fs.read(fd, buf, off, len, pos, (er, n, b) => {
        log.push('read ready');
        setTimeout(() => {
          log.push('destroy');
          rs.destroy();
          setTimeout(() => { log.push('read cb'); cb(er, n, b); }, 5);
        }, 10);
      });
    },
    close(fd, cb) { log.push('close'); fs.close(fd, cb); },
  });
  const rs = fs.createReadStream(p('abc.txt'), { fs: slow });
  rs.on('data', () => log.push('data'));
  rs.on('close', () => { log.push('closed'); print('destroy mid read', log.join(' '), rs.fd); done(); });
  rs.resume();
});

task('destroy mid read with error', (done) => {
  const log = [];
  let finishRead;
  const slow = wrapFs(log, { read(fd, buf, off, len, pos, cb) { log.push('read'); finishRead = () => cb(new Error('late'), 0, buf); } });
  const rs = fs.createReadStream(p('abc.txt'), { fs: slow });
  rs.on('error', (e) => log.push('error:' + e.message));
  rs.on('close', () => { log.push('closed'); print('destroy err mid read', log.join(' ')); done(); });
  rs.on('open', () => setTimeout(() => { rs.destroy(new Error('first')); setTimeout(finishRead, 5); }, 10));
  rs.resume();
});

task('emitClose, signal', (done) => {
  const rs = fs.createReadStream(p('abc.txt'), { emitClose: false });
  const ev = [];
  rs.on('close', () => ev.push('close'));
  rs.on('end', () => ev.push('end'));
  rs.resume();
  // closed is set once the descriptor is closed, which emits nothing: wait for it.
  const closed = () => {
    if (!rs.closed) return setTimeout(closed, 5);
    print('emitClose false', ev.join(','), rs.destroyed, rs.closed);
    const ac = new AbortController();
    const r2 = fs.createReadStream(p('abc.txt'), { signal: ac.signal });
    const ev2 = [];
    r2.on('error', (e) => ev2.push('error:' + E(e)));
    r2.on('close', () => { print('signal', ev2.join(','), r2.destroyed); done(); });
    ac.abort();
  };
  rs.on('end', closed);
});

task('rs.close', (done) => {
  const rs = fs.createReadStream(p('abc.txt'));
  const ev = [];
  rs.close((err) => { ev.push('cb:' + err); print('rs.close', ev.join(','), rs.destroyed); done(); });
  rs.on('close', () => ev.push('close'));
  const rs2 = fs.createReadStream(p('abc.txt'));
  rs2.close();
  rs2.close();
});

task('monkey-patched open', (done) => {
  class Sub extends fs.ReadStream {
    open() { this.opened = (this.opened || 0) + 1; fs.open(this.path, this.flags, this.mode, (er, fd) => { if (er) this.emit('error', er); else { this.fd = fd; this.emit('open', fd); } }); }
  }
  const log = [];
  const s = new Sub(p('abc.txt'), { end: 3 });
  let d = '';
  s.on('open', () => log.push('open'));
  s.on('ready', () => log.push('ready'));
  s.on('data', (c) => { d += c; });
  s.on('close', () => {
    log.push('close');
    print('patched open', d, s.opened, log.join(','), s instanceof Sub, s instanceof fs.ReadStream, Sub.name);
    const bad = new Sub(p('nope.txt'));
    bad.on('error', (e) => print('patched open error', E(e), bad.opened));
    bad.on('close', () => {
      class WSub extends fs.WriteStream { open() { fs.open(this.path, this.flags, this.mode, (er, fd) => { this.fd = fd; this.emit('open', fd); }); } }
      const w = new WSub(p('wsub.txt'));
      w.end('patched');
      w.on('close', () => { print('patched ws', fs.readFileSync(p('wsub.txt'), 'utf8')); done(); });
    });
  });
});

task('open deprecation', (done) => {
  const warnings = [];
  const on = (w) => warnings.push(w.name + ':' + w.code + ':' + w.message);
  process.on('warning', on);
  const rs = fs.createReadStream(p('abc.txt'));
  const ws = fs.createWriteStream(p('dep.txt'));
  print('open returns', rs.open(), rs.open(), ws.open(), rs.open === fs.ReadStream.prototype.open);
  rs.destroy(); ws.destroy();
  setTimeout(() => { process.off('warning', on); print('warnings', warnings.join(' | ')); done(); }, 20);
});

task('write fs override', (done) => {
  const log = [];
  const ws = fs.createWriteStream(p('w1.txt'), { fs: wrapFs(log, { writev: null }), flags: 'w', mode: 0o640, start: 2, encoding: 'latin1' });
  ws.write('ab');
  ws.end('cd', 'utf8');
  ws.on('close', () => {
    print('write override', log.join(' '), ws.bytesWritten, ws.pos, JSON.stringify(fs.readFileSync(p('w1.txt'), 'latin1')));
    done();
  });
});

task('write short writes', (done) => {
  const log = [];
  const ws = fs.createWriteStream(p('w2.txt'), {
    fs: wrapFs(log, { writev: null, write(fd, buf, off, len, pos, cb) { log.push('write:' + len + ':' + pos); fs.write(fd, buf, off, Math.min(len, 3), pos, cb); } }),
    start: 1,
  });
  ws.write(Buffer.from('0123456789'));
  ws.end(Buffer.from('ABCDE'));
  ws.on('close', () => {
    print('short writes', log.join(' '), ws.bytesWritten, JSON.stringify(fs.readFileSync(p('w2.txt'), 'latin1')));
    done();
  });
});

task('write short unpositioned', (done) => {
  const log = [];
  const ws = fs.createWriteStream(p('w2b.txt'), {
    fs: wrapFs(log, { writev: null, write(fd, buf, off, len, pos, cb) { log.push('write:' + len + ':' + pos); fs.write(fd, buf, off, Math.min(len, 4), pos, cb); } }),
  });
  ws.end(Buffer.from('0123456789'));
  ws.on('close', () => {
    print('short unpositioned', log.join(' '), ws.bytesWritten, JSON.stringify(fs.readFileSync(p('w2b.txt'), 'latin1')));
    done();
  });
});

task('write EAGAIN', (done) => {
  const log = [];
  let n = 0;
  const ws = fs.createWriteStream(p('w3.txt'), {
    fs: wrapFs(log, {
      writev: null,
      write(fd, buf, off, len, pos, cb) {
        log.push('write:' + len);
        if (n++ < 3) return cb(Object.assign(new Error('again'), { code: 'EAGAIN' }), 0, buf);
        fs.write(fd, buf, off, len, pos, cb);
      },
    }),
  });
  ws.end('eagain-data');
  ws.on('close', () => { print('EAGAIN retried', log.join(' '), ws.bytesWritten, fs.readFileSync(p('w3.txt'), 'utf8')); done(); });
});

task('write stalls', (done) => {
  const log = [];
  const ws = fs.createWriteStream(p('w4.txt'), {
    fs: wrapFs(log, { writev: null, write(fd, buf, off, len, pos, cb) { log.push('write'); cb(null, 0, buf); } }),
  });
  ws.on('error', (e) => log.push('error:' + E(e)));
  ws.write('stalled');
  ws.on('close', () => { print('stalled write', log.join(' '), ws.bytesWritten, ws.destroyed); done(); });
});

task('write error', (done) => {
  const log = [];
  const ws = fs.createWriteStream(p('w5.txt'), {
    fs: wrapFs(log, { writev: null, write(fd, buf, off, len, pos, cb) { log.push('write'); cb(Object.assign(new Error('wboom'), { code: 'EWB' }), 0, buf); } }),
  });
  ws.on('error', (e) => log.push('error:' + E(e)));
  ws.write('x', (e) => log.push('cb:' + E(e)));
  ws.write('y', (e) => log.push('cb2:' + E(e)));
  ws.on('close', () => { print('write error', log.join(' '), ws.destroyed, ws.bytesWritten); done(); });
});

task('writev override', (done) => {
  const log = [];
  const ws = fs.createWriteStream(p('wv.txt'), { fs: wrapFs(log) });
  ws.cork();
  ws.write('a'); ws.write('bb'); ws.write('ccc');
  process.nextTick(() => ws.uncork());
  ws.end('d');
  ws.on('close', () => { print('writev', log.join(' '), ws.bytesWritten, fs.readFileSync(p('wv.txt'), 'utf8')); done(); });
});

task('writev short', (done) => {
  const log = [];
  const ws = fs.createWriteStream(p('wv2.txt'), {
    start: 0,
    fs: wrapFs(log, { writev(fd, bufs, pos, cb) { log.push('writev:' + bufs.length + ':' + pos); fs.writev(fd, [bufs[0].subarray(0, 2)], pos, (er, n) => cb(er, n, bufs)); } }),
  });
  ws.cork();
  ws.write('12345'); ws.write('678'); ws.write('90');
  ws.uncork();
  ws.end();
  ws.on('close', () => { print('writev short', log.join(' '), ws.bytesWritten, fs.readFileSync(p('wv2.txt'), 'utf8')); done(); });
});

task('writev only', (done) => {
  const log = [];
  const ws = fs.createWriteStream(p('wv3.txt'), { fs: wrapFs(log, { write: null }) });
  print('writev only methods', ws._write === null, typeof ws._writev, typeof fs.WriteStream.prototype._write);
  ws.write('x'); ws.write('y');
  ws.end('z');
  ws.on('close', () => { print('writev only', log.join(' '), fs.readFileSync(p('wv3.txt'), 'utf8')); done(); });
});

task('write only', (done) => {
  const log = [];
  const ws = fs.createWriteStream(p('wv4.txt'), { fs: wrapFs(log, { writev: null }) });
  print('write only methods', typeof ws._write, ws._writev === null);
  ws.cork(); ws.write('x'); ws.write('y'); ws.uncork();
  ws.end('z');
  ws.on('close', () => { print('write only', log.join(' '), fs.readFileSync(p('wv4.txt'), 'utf8')); done(); });
});

task('writev error', (done) => {
  const log = [];
  const ws = fs.createWriteStream(p('wv5.txt'), {
    fs: wrapFs(log, { writev(fd, b, pos, cb) { cb(null, 0, b); } }),
  });
  ws.on('error', (e) => log.push('error:' + E(e)));
  ws.cork(); ws.write('a'); ws.write('b'); ws.uncork();
  ws.on('close', () => { print('writev stalled', log.join(' ')); done(); });
});

task('write after destroy', (done) => {
  const log = [];
  // The write's callback is held back while the stream is destroyed.
  const write = (fd, buf, off, len, pos, cb) => {
    log.push('write');
    fs.write(fd, buf, off, len, pos, (er, n, b) => setTimeout(() => {
      log.push('destroy');
      ws.destroy();
      setTimeout(() => { log.push('write cb'); cb(er, n, b); }, 5);
    }, 10));
  };
  const ws = fs.createWriteStream(p('wd.txt'), { fs: wrapFs(log, { writev: null, write }) });
  ws.on('error', (e) => log.push('error:' + E(e)));
  ws.on('close', () => { log.push('closed'); print('destroy mid write', log.join(' '), ws.bytesWritten); done(); });
  ws.on('open', () => ws.write('hello', (e) => log.push('cb:' + E(e))));
});

task('flush', (done) => {
  const log = [];
  const ws = fs.createWriteStream(p('fl.txt'), { fs: wrapFs(log), flush: true });
  print('flush prop', ws.flush);
  ws.end('flushed');
  ws.on('close', () => {
    print('flush order', log.join(' '));
    const log2 = [];
    const efs = Object.assign(new Error('fsync boom'), { code: 'EFS' });
    const w2 = fs.createWriteStream(p('fl2.txt'), { fs: wrapFs(log2, { fsync(fd, cb) { log2.push('fsync'); cb(efs); } }), flush: true });
    w2.on('error', (e) => log2.push('error:' + E(e)));
    w2.end('x');
    w2.on('close', () => {
      print('flush error', log2.join(' '), w2.destroyed);
      const log3 = [];
      const w3 = fs.createWriteStream(p('fl3.txt'), { fs: wrapFs(log3), flush: false });
      w3.end('x');
      w3.on('close', () => { print('no flush', log3.join(' ')); done(); });
    });
  });
});

task('flush with fd', (done) => {
  const fd = fs.openSync(p('fl4.txt'), 'w');
  const log = [];
  const ws = fs.createWriteStream(null, { fd, fs: wrapFs(log), flush: true });
  ws.end('x');
  ws.on('close', () => { print('flush fd', log.join(' '), ws.fd); done(); });
});

task('ws.close', (done) => {
  const ev = [];
  const ws = fs.createWriteStream(p('c1.txt'));
  ws.close((err) => {
    ev.push('cb1:' + err);
    ws.close((err2) => { ev.push('cb2:' + err2); print('ws.close twice', ev.join(','), ws.closed, ws.destroyed); next(); });
  });
  ws.on('finish', () => ev.push('finish'));
  ws.on('close', () => ev.push('close'));
  function next() {
    const w2 = fs.createWriteStream(p('c2.txt'), { autoClose: false });
    const ev2 = [];
    w2.on('finish', () => ev2.push('finish'));
    w2.on('close', () => ev2.push('close'));
    w2.write('data');
    w2.close(() => {
      ev2.push('cb');
      print('close autoClose false', ev2.join(','), w2.destroyed, w2.fd, fs.readFileSync(p('c2.txt'), 'utf8'));
      const w3 = fs.createWriteStream(p('c3.txt'));
      w3.destroySoon();
      w3.on('close', () => { print('destroySoon', w3.destroyed, fs.existsSync(p('c3.txt'))); done(); });
    });
  }
});

task('ws autoClose false', (done) => {
  const fd = fs.openSync(p('ac.txt'), 'w');
  const ws = fs.createWriteStream(null, { fd, autoClose: false });
  ws.end('keep open');
  ws.on('finish', () => setTimeout(() => {
    print('ws stays open', ws.destroyed, ws.closed, ws.fd === fd, fs.fstatSync(fd).size);
    fs.closeSync(fd);
    done();
  }, 5));
});

task('ws positions', (done) => {
  fs.writeFileSync(p('pos.txt'), '..........');
  const ws = fs.createWriteStream(p('pos.txt'), { flags: 'r+', start: 3 });
  ws.write('AB');
  print('pos after write', ws.pos);
  ws.write(Buffer.from('CDE'));
  print('pos after write 2', ws.pos);
  ws.end();
  ws.on('close', () => { print('positioned', fs.readFileSync(p('pos.txt'), 'utf8'), ws.bytesWritten, ws.pos); done(); });
});

task('ws encoding and decodeStrings', (done) => {
  const ws = fs.createWriteStream(p('enc.txt'), { encoding: 'hex', decodeStrings: false });
  ws.write('6869');
  ws.end('21');
  ws.on('close', () => { print('hex', fs.readFileSync(p('enc.txt'), 'utf8'), ws._writableState.decodeStrings, ws._writableState.defaultEncoding); done(); });
});

task('ws pending/ready', (done) => {
  const ws = fs.createWriteStream(p('rdy.txt'));
  const ev = [];
  print('pending', ws.pending, ws.fd);
  ws.on('open', (fd) => ev.push('open:' + (typeof fd) + ':' + (fd === ws.fd)));
  ws.on('ready', () => ev.push('ready:' + ws.pending));
  ws.end();
  ws.on('close', () => { print('events', ev.join(','), ws.pending, ws.fd); done(); });
});

task('ws open error', (done) => {
  const ws = fs.createWriteStream(p('nodir', 'x'));
  const ev = [];
  ws.on('error', (e) => ev.push('error:' + E(e)));
  ws.on('close', () => { print('ws open fail', ev.join(','), ws.fd, ws.pending); done(); });
  ws.end('x', (e) => ev.push('endcb:' + E(e)));
});

task('rs bad flags', (done) => {
  const rs = fs.createReadStream(p('abc.txt'), { flags: 'w+x' });
  rs.on('error', (e) => print('exists with wx', E(e)));
  rs.on('close', done);
});

task('fd read then pipe', (done) => {
  const fd = fs.openSync(p('abc.txt'), 'r');
  const rs = fs.createReadStream(null, { fd, start: 0, end: 25, encoding: 'utf8', highWaterMark: 10 });
  const parts = [];
  rs.on('data', (c) => parts.push(c));
  rs.on('close', () => { print('fd chunks', parts.join('|'), tryit(() => fs.fstatSync(fd))); done(); });
});

task('filehandle streams', async (done) => {
  const fh = await fsp.open(p('abc.txt'), 'r');
  const rs = fh.createReadStream({ start: 3, end: 8, highWaterMark: 4, encoding: 'utf8' });
  const parts = [];
  rs.on('data', (c) => parts.push(c));
  await new Promise((r) => rs.on('close', r));
  print('fh read', parts.join('|'), rs.bytesRead, rs.fd, rs.pending);
  print('fh closed', await fh.stat().catch(E));
  const fh2 = await fsp.open(p('abc.txt'), 'r');
  const rs2 = fs.createReadStream(null, { fd: fh2, autoClose: false, end: 1 });
  rs2.on('data', () => {});
  await new Promise((r) => rs2.on('end', r));
  print('fh autoClose false', (await fh2.stat()).size, rs2.destroyed);
  rs2.destroy();
  await new Promise((r) => rs2.on('close', r));
  print('fh2 after destroy', await fh2.stat().catch(E));
  const fh3 = await fsp.open(p('abc.txt'), 'r');
  const rs3 = fh3.createReadStream();
  const ev = [];
  rs3.on('error', (e) => ev.push('error:' + E(e)));
  rs3.on('close', () => ev.push('close'));
  await fh3.close();
  await new Promise((r) => setTimeout(r, 20));
  print('fh closed under stream', ev.join(','), rs3.destroyed);
  const wh = await fsp.open(p('fhw.txt'), 'w');
  const ws = wh.createWriteStream({ start: 2, flush: true });
  ws.write('AB');
  ws.end('CD');
  await new Promise((r) => ws.on('close', r));
  print('fh write', JSON.stringify(fs.readFileSync(p('fhw.txt'), 'latin1')), ws.bytesWritten);
  print('fh write handle closed', await wh.stat().catch(E));
  const wh2 = await fsp.open(p('fhw2.txt'), 'w');
  const ws2 = wh2.createWriteStream({ autoClose: false });
  ws2.end('x');
  await new Promise((r) => ws2.on('finish', r));
  print('fh write autoClose false', (await wh2.stat()).size);
  ws2.destroy();
  await new Promise((r) => ws2.on('close', r));
  print('after destroy', ws2.destroyed, await wh2.stat().catch(E));
  const fh4 = await fsp.open(p('abc.txt'), 'r');
  print('fh with fs', tryit(() => fs.createReadStream(null, { fd: fh4, fs: fs })), tryit(() => fs.createWriteStream(null, { fd: fh4, fs })));
  const rs4 = fh4.createReadStream({ end: 2 });
  await new Promise((r) => { rs4.on('data', () => {}); rs4.on('close', r); });
  print('refs released', await fh4.stat().catch(E));
  done();
});

task('filehandle closed before read', async (done) => {
  const fh = await fsp.open(p('abc.txt'), 'r');
  const rs = fh.createReadStream();
  const ev = [];
  rs.on('error', (e) => ev.push('error:' + E(e)));
  rs.on('data', (c) => ev.push('data:' + c.length));
  rs.on('close', () => { print('fh stream events', ev.join(','), rs.destroyed); done(); });
});

task('write callback writes again, then destroys', (done) => {
  const log = [];
  const f = p('again.txt');
  const ws = fs.createWriteStream(f, { fs: wrapFs(log, {
    write(fd, buf, off, len, pos, cb) {
      const s = buf.toString('latin1', off, off + len);
      log.push('write:' + s);
      setTimeout(() => fs.write(fd, buf, off, len, pos, (e, n, b) => { log.push('done:' + s); cb(e, n, b); }), 20);
    },
  }) });
  ws.write('a', () => {
    log.push('cb-a');
    ws.write('b', (e) => log.push('cb-b:' + (e && e.code)));
    ws.destroy();
  });
  ws.on('error', (e) => log.push('error:' + e.code));
  ws.on('close', () => {
    log.push('close event');
    setTimeout(() => { print('again', log.join(' '), JSON.stringify(fs.readFileSync(f, 'latin1'))); done(); }, 60);
  });
});

task('write callback writes again, then destroys, real fs', (done) => {
  const f = p('again-real.txt');
  const ws = fs.createWriteStream(f);
  const ev = [];
  const emit = ws.emit;
  ws.emit = function(e, ...args) {
    ev.push(typeof e === 'symbol' ? e.description : e);
    return emit.call(this, e, ...args);
  };
  ws.on('open', () => ws.write('a', () => { ws.write('b'); ws.destroy(); }));
  ws.on('error', () => {});
  ws.on('close', () => setTimeout(() => {
    print('again real', ev.join(' '), JSON.stringify(fs.readFileSync(f, 'latin1')));
    done();
  }, 50));
});

task('read end not a number', (done) => {
  const rs = fs.createReadStream(p('abc.txt'));
  rs.end = 'x';
  rs.on('data', (d) => print('end x data', String(d)));
  rs.on('error', (e) => print('end x', E(e)));
  rs.on('close', done);
});

task('writev retry without a global Buffer', (done) => {
  const saved = globalThis.Buffer;
  let first = true;
  const f = p('nobuffer.txt');
  const ws = fs.createWriteStream(f, { fs: {
    open: (...a) => fs.open(...a),
    writev(fd, bufs, pos, cb) {
      if (!first) return fs.writev(fd, bufs, pos, cb);
      first = false;
      delete globalThis.Buffer;
      fs.writev(fd, [bufs[0].subarray(0, 1)], pos, (e, n) => cb(e, n, bufs));
    },
    close: (fd, cb) => fs.close(fd, cb),
  } });
  ws.on('error', (e) => { globalThis.Buffer = saved; print('no Buffer error', E(e)); });
  ws.on('close', () => {
    globalThis.Buffer = saved;
    print('no Buffer', fs.readFileSync(f, 'latin1'));
    done();
  });
  ws.cork();
  ws.write('ab');
  ws.write('cd');
  ws.uncork();
  ws.end();
});

task('filehandle close listener, shared _construct', async (done) => {
  print('shared _construct', fs.ReadStream.prototype._construct === fs.WriteStream.prototype._construct);
  class RS extends fs.ReadStream {
    close(a, b) { return super.close(a); }
  }
  for (const C of [fs.ReadStream, RS]) {
    const fh = await fsp.open(p('abc.txt'), 'r');
    const rs = new C(undefined, { fd: fh });
    const l = fh.listeners('close');
    const b = l[l.length - 1];
    print('close listener', C.name, JSON.stringify(b.name), b.length, 'prototype' in b);
    await new Promise((resolve) => { rs.on('close', resolve); rs.resume(); });
  }
  done();
});

(async () => {
  for (const [name, fn] of tasks) {
    await new Promise((resolve) => fn(resolve));
  }
  print('all done');
})();
