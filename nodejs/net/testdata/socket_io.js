// A socket's reads and writes over loopback (internal/stream_base_commons): writes in every encoding
// the handle has a method for and in others, writev of Buffers and of strings, a write the handle
// refuses, the onread option's own buffer, EOF and half-open, and setTimeout.
const net = require('net');
const steps = [];
const log = (...a) => steps.push(a.join(' '));

// pair calls fn(client, server) on a connected pair and resolves when both have closed.
function pair(fn, opts = {}) {
  return new Promise((done) => {
    let closed = 0;
    const close = () => { if (++closed === 2) srv.close(done); };
    const srv = net.createServer(opts.server || {}, (s) => {
      s.on('close', close);
      srv.emit('pair', s);
    });
    srv.listen(0, '127.0.0.1', () => {
      const c = net.connect({ port: srv.address().port, host: '127.0.0.1', ...opts.client });
      c.on('close', close);
      srv.once('pair', (s) => fn(c, s));
    });
  });
}

function collect(s) {
  const parts = [];
  s.on('data', (d) => parts.push(Buffer.isBuffer(d) ? d : Buffer.from(d)));
  return () => Buffer.concat(parts);
}

async function run() {
  // Strings in each encoding the handle writes itself, and in one it does not (hex), and Buffers.
  await pair((c, s) => {
    const got = collect(s);
    s.on('end', () => { log('encodings', got().toString('hex')); s.end(); });
    for (const [str, enc] of [['abc', 'utf8'], ['é', 'utf-8'], ['ÿ', 'latin1'], ['ÿ', 'binary'],
      ['hi', 'ascii'], ['€', 'ucs2'], ['€', 'utf16le'], ['ff00', 'hex'], ['aGk=', 'base64']]) {
      c.write(str, enc, (err) => log('cb', enc, err));
    }
    c.write(Buffer.from([1, 2, 3]), (err) => log('cb buffer', err));
    c.write(new Uint8Array([4, 5]), (err) => log('cb uint8array', err));
    c.end();
  });

  // writev: corked writes go out as one, all Buffers, then mixed with strings.
  await pair((c, s) => {
    const got = collect(s);
    s.on('end', () => { log('writev', got().toString()); s.end(); });
    c.cork();
    c.write(Buffer.from('a'));
    c.write(Buffer.from('b'));
    c.write(Buffer.from('c'), () => log('writev buffers cb'));
    c.uncork();
    c.cork();
    c.write('d');
    c.write(Buffer.from('e'));
    c.write('f', 'latin1', () => log('writev mixed cb'));
    c.uncork();
    log('pending', c.writableLength);
    c.end();
  });

  // A write the handle refuses: its error goes to the write's callback and destroys the socket.
  await pair((c, s) => {
    s.resume();
    s.on('end', () => s.end());
    s.on('error', () => {});
    c._handle.writeUtf8String = () => -32; // EPIPE
    c.on('error', (e) => log('refused error', e.code, e.syscall, e.errno));
    c.write('x', 'utf8', (e) => log('refused cb', e && e.code));
  });

  // The onread option: reads land in the caller's buffer, and its callback sees each.
  await new Promise((done) => {
    const srv = net.createServer((s) => s.end('0123456789'));
    srv.listen(0, '127.0.0.1', () => {
      const buf = Buffer.alloc(4);
      const seen = [];
      const c = net.connect({
        port: srv.address().port, host: '127.0.0.1',
        onread: { buffer: buf, callback: (n, b) => { seen.push(b.toString('latin1', 0, n)); } },
      });
      c.on('end', () => log('onread', seen.join('|'), c.bytesRead));
      c.on('close', () => srv.close(done));
    });
  });

  // onread with a buffer function: a new buffer for each read.
  await new Promise((done) => {
    const srv = net.createServer((s) => s.end('abcdefgh'));
    srv.listen(0, '127.0.0.1', () => {
      let made = 0;
      let total = '';
      const c = net.connect({
        port: srv.address().port, host: '127.0.0.1',
        onread: { buffer: () => { made++; return Buffer.alloc(3); }, callback: (n, b) => { total += b.toString('latin1', 0, n); } },
      });
      c.on('end', () => log('onread fn', total, made > 0));
      c.on('close', () => srv.close(done));
    });
  });

  // EOF without half-open: the socket ends its side too; with it, it stays writable.
  await pair((c, s) => {
    s.on('end', () => log('server end', s.writable, s.readyState));
    c.on('end', () => log('client end'));
    c.resume();
    c.end();
  });
  await pair((c, s) => {
    s.on('end', () => {
      log('half-open server end', s.writable, s.readyState);
      s.end('bye');
    });
    s.resume();
    const got = collect(c);
    c.on('end', () => log('half-open got', got().toString()));
    c.end();
  }, { server: { allowHalfOpen: true } });

  // setTimeout: fires once idle, its callback a 'timeout' listener; 0 turns it off; a bad callback
  // and a bad duration throw. A bad callback throws after its timer is armed, as node's does: the
  // last setTimeout(0) clears it, or a slow close sees a second 'timeout'.
  await pair((c, s) => {
    s.resume();
    s.on('end', () => s.end());
    log('setTimeout returns', c.setTimeout(20, () => log('timeout cb')) === c, c.timeout);
    c.on('timeout', () => {
      log('timeout event');
      c.setTimeout(0);
      log('timeout off', c.timeout, c.listenerCount('timeout'));
      for (const [ms, cb] of [[10, 'nope'], [-1, undefined], ['x', undefined]]) {
        try { c.setTimeout(ms, cb); } catch (e) { log('setTimeout throws', e.code); }
      }
      c.setTimeout(0);
      c.end();
    });
  });

  // Writes after the other side ended without half-open: at 'end' the socket still writes; once it
  // has ended its own side, writeAfterFIN fails the write with EPIPE.
  await pair((c, s) => {
    s.on('error', () => {});
    const got = collect(s);
    s.on('end', () => log('late server got', got().toString()));
    c.on('end', () => {
      c.write('at end', (e) => log('write at end', e && e.code));
      setImmediate(() => {
        log('ended', c.writableEnded);
        c.write('late', (e) => log('late write', e && e.code));
      });
    });
    c.on('error', (e) => log('late error', e.code, e.message));
    c.resume();
    s.end();
  });
}

run().then(() => { for (const s of steps) print(s); });
