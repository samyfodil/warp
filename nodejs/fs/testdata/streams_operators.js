// fs streams do node's JS arithmetic on pos, bytesRead and bytesWritten, whatever is in them: a
// string concatenates, a BigInt mixed with a Number throws, an object converts through
// Symbol.toPrimitive or valueOf / toString with the operator's hint as many times as node's
// expressions read it, and a getter runs as many times as they read the property. The fs override
// (options.fs) gives each read and write the result the case wants.
const fs = require('fs');

const tasks = [];
function task(name, fn) { tasks.push([name, fn]); }

const show = (v) => {
  switch (typeof v) {
    case 'string': return JSON.stringify(v);
    case 'bigint': return v + 'n';
    case 'object': return v === null ? 'null' : 'object';
  }
  return String(v);
};
const E = (err) => err.name + ': ' + err.message;

// fakeFs is an fs override whose read / write / writev answer with results in turn (a read past
// them answers 0, a write its full length) from setImmediate; results may be a function of the log.
// A throw from the stream's callback is logged and ends the task.
function fakeFs(results, log, end) {
  if (typeof results === 'function') results = results(log);
  let i = 0;
  const next = (dflt) => (i < results.length ? results[i++] : dflt);
  const answer = (cb, ...args) => setImmediate(() => {
    try {
      cb(null, ...args);
    } catch (err) {
      log.push('callback threw ' + E(err));
      end();
    }
  });
  return {
    read(fd, buf, off, len, pos, cb) {
      log.push(`read len=${show(len)} pos=${show(pos)}`);
      answer(cb, next(0), buf);
    },
    write(fd, buf, off, len, pos, cb) {
      log.push(`write len=${show(len)} pos=${show(pos)} data=${buf.toString('latin1', off, off + len)}`);
      answer(cb, next(len), buf);
    },
    writev(fd, bufs, pos, cb) {
      log.push(`writev pos=${show(pos)} data=${bufs.map((b) => b.toString('latin1')).join('|')}`);
      answer(cb, next(bufs.reduce((n, b) => n + b.length, 0)), bufs);
    },
    close(fd, cb) { process.nextTick(cb); },
  };
}

function readCase(name, results, opts, setup) {
  task(name, (done) => {
    const log = [];
    let finished = false;
    let rs;
    const end = () => {
      if (finished) return;
      finished = true;
      let state;
      try {
        state = `pos=${show(rs.pos)} bytesRead=${show(rs.bytesRead)}`;
      } catch (err) {
        state = 'state throws ' + E(err);
      }
      print(name, '|', log.join('; '), '|', state);
      done();
    };
    rs = fs.createReadStream(null, { fd: 99, fs: fakeFs(results, log, end), highWaterMark: 16, ...opts });
    setup?.(rs, log);
    rs.on('data', (c) => log.push('data ' + c.length));
    rs.on('error', (err) => log.push('error ' + E(err)));
    rs.on('close', end);
  });
}

function writeCase(name, results, opts, setup, chunks = ['abc', 'de']) {
  task(name, (done) => {
    const log = [];
    let finished = false;
    let ws;
    const end = () => {
      if (finished) return;
      finished = true;
      let state;
      try {
        state = `pos=${show(ws.pos)} bytesWritten=${show(ws.bytesWritten)}`;
      } catch (err) {
        state = 'state throws ' + E(err);
      }
      print(name, '|', log.join('; '), '|', state);
      done();
    };
    ws = fs.createWriteStream(null, { fd: 99, fs: fakeFs(results, log, end), ...opts });
    setup?.(ws, log);
    ws.on('error', (err) => log.push('error ' + E(err)));
    ws.on('close', end);
    const attempt = (fn) => {
      try {
        fn();
      } catch (err) {
        log.push('write threw ' + E(err));
      }
    };
    // Each chunk is written once the one before it is done (a _write each), or all corked (one
    // _writev), after the stream is constructed so that a throw reaches the write call.
    const write = (k) => attempt(() => {
      if (k === chunks.length) ws.end();
      else ws.write(chunks[k], (err) => { if (!err) write(k + 1); });
    });
    setImmediate(() => {
      if (!opts.corked) return write(0);
      attempt(() => {
        ws.cork();
        for (const c of chunks) ws.write(c);
        ws.uncork();
        ws.end();
      });
    });
  });
}

const valueOfLog = (log, v) => ({ valueOf() { log.push('valueOf'); return v; }, toString() { log.push('toString'); return 'S'; } });
const hintLog = (log, v) => ({ [Symbol.toPrimitive](hint) { log.push('hint ' + hint); return v; } });
const getterLog = (o, key, log, init) => {
  let cur = init;
  Object.defineProperty(o, key, {
    configurable: true,
    get() { log.push('get ' + key); return cur; },
    set(v) { log.push('set ' + key + ' ' + show(v)); cur = v; },
  });
};

// Reads.
readCase('read numbers', [3, 2], { start: 0 });
readCase('read pos string', [3, 2], { start: 0 }, (rs) => { rs.pos = '1'; });
readCase('read bytesRead string', [3, 2], {}, (rs) => { rs.bytesRead = '5'; });
readCase('read bytesRead string with end', [4, 3], { end: 9 }, (rs) => { rs.bytesRead = '2'; });
readCase('read pos string with end', [4, 3], { start: 0, end: 9 }, (rs) => { rs.pos = '3'; });
readCase('read bytesRead BigInt', [3], {}, (rs) => { rs.bytesRead = 5n; });
readCase('read end and pos BigInt', [3], { start: 0 }, (rs) => { rs.end = 20n; rs.pos = 1n; });
readCase('read end BigInt', [3], { start: 0 }, (rs) => { rs.end = 20n; });
readCase('read pos Symbol', [3], { start: 0 }, (rs) => { rs.pos = Symbol('p'); });
readCase('read pos valueOf', [3], { start: 0 }, (rs, log) => { rs.pos = valueOfLog(log, 2); });
readCase('read pos toString', [3], { start: 0 }, (rs, log) => {
  rs.pos = { toString() { log.push('toString'); return '7'; } };
});
readCase('read pos toPrimitive', [3], { start: 0 }, (rs, log) => { rs.pos = hintLog(log, 4); });
readCase('read bytesRead toPrimitive string', [3, 2], { end: 30 }, (rs, log) => { rs.bytesRead = hintLog(log, '1'); });
readCase('read pos getter', [3, 2], { start: 0 }, (rs, log) => { getterLog(rs, 'pos', log, 0); });
readCase('read pos getter undefined', [3], {}, (rs, log) => { getterLog(rs, 'pos', log, undefined); });
readCase('read bytesRead getter', [3, 2], {}, (rs, log) => { getterLog(rs, 'bytesRead', log, 0); });
readCase('read end getter', [3], { start: 0 }, (rs, log) => { getterLog(rs, 'end', log, 50); });
readCase('read bytesRead throwing getter', [3], {}, (rs) => {
  Object.defineProperty(rs, 'bytesRead', { configurable: true, get() { throw new RangeError('boom'); } });
});
readCase('read pos throwing valueOf', [3], { start: 0 }, (rs) => {
  rs.pos = { valueOf() { throw new EvalError('vo'); } };
});
readCase('read result BigInt with pos', [3n], { start: 0 });
readCase('read result BigInt', [3n], {});
readCase('read result string', ['3'], { start: 0 });
readCase('read result valueOf', (log) => [valueOfLog(log, 3)], { start: 0 });
readCase('read result valueOf no pos', (log) => [valueOfLog(log, 3)], {});
readCase('read result toPrimitive', (log) => [hintLog(log, 3)], { start: 0 });
readCase('read result toPrimitive string', (log) => [hintLog(log, '16')], { start: 0 });
readCase('read result negative string', ['-1'], { start: 0 });
readCase('read result zero string', ['0'], { start: 0 });
readCase('read result throwing valueOf', [{ valueOf() { throw new SyntaxError('cmp'); } }], { start: 0 });

// Writes.
writeCase('write numbers', [], { start: 0 });
writeCase('write pos string', [], { start: 0 }, (ws) => { ws.pos = '1'; });
writeCase('write bytesWritten string', [], {}, (ws) => { ws.bytesWritten = '2'; });
writeCase('write result string', ['1'], { start: 0 });
writeCase('write result string no pos', ['1'], {});
writeCase('write result BigInt', [3n], { start: 0 });
writeCase('write bytesWritten BigInt', [], {}, (ws) => { ws.bytesWritten = 1n; });
writeCase('write both BigInt', [3n], { start: 0 }, (ws) => { ws.bytesWritten = 0n; });
writeCase('write size BigInt', [3n], { start: 0 }, (ws) => { ws.bytesWritten = 0n; ws.pos = 'p'; });
writeCase('write pos BigInt', [], { start: 0 }, (ws) => { ws.pos = 1n; });
writeCase('write pos valueOf', [], { start: 0 }, (ws, log) => { ws.pos = valueOfLog(log, 10); });
writeCase('write pos getter', [], { start: 0 }, (ws, log) => { getterLog(ws, 'pos', log, 0); });
writeCase('write bytesWritten getter', [], {}, (ws, log) => { getterLog(ws, 'bytesWritten', log, 0); });
writeCase('write bytesWritten throwing getter', [], {}, (ws) => {
  Object.defineProperty(ws, 'bytesWritten', { configurable: true, get() { throw new RangeError('boom'); } });
});
writeCase('write result throwing valueOf', [{ valueOf() { throw new SyntaxError('vo'); } }], { start: 0 });
writeCase('writev numbers', [], { start: 0, corked: true });
writeCase('writev pos getter', [], { start: 0, corked: true }, (ws, log) => { getterLog(ws, 'pos', log, 0); });
writeCase('writev result string', ['2'], { start: 0, corked: true });
writeCase('writev pos string', [], { start: 0, corked: true }, (ws) => { ws.pos = '1'; });

writeCase('write result valueOf', (log) => [valueOfLog(log, 3)], { start: 0 });
writeCase('write result valueOf no pos', (log) => [valueOfLog(log, 3)], {});
writeCase('write result valueOf partial', (log) => [valueOfLog(log, 2)], { start: 0 });
writeCase('write result toPrimitive partial', (log) => [hintLog(log, 1)], { start: 0 });
writeCase('write result toPrimitive string', (log) => [hintLog(log, '2')], { start: 0 });
writeCase('writev result toPrimitive', (log) => [hintLog(log, 2)], { start: 0, corked: true });

(async () => {
  for (const [name, fn] of tasks) {
    await new Promise((resolve) => fn(resolve));
  }
  print('all done');
})();
