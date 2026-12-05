// zlib called the ways only a program reaching past its API does: missing callbacks and receivers
// that are no streams throw the TypeErrors node's own code throws, and what the methods return;
// Brotli and zstd params read as node reads them; a frozen DeflateRaw options object; the options'
// reads in node's order; the Zstd classes' prototypes; and a synchronous zlib error, whose onerror
// is a nested callback scope, so the ticks wait for the outermost scope to close: in the main script,
// an uncaught exception handler, an fs, crypto or dns callback, an immediate, a tick and a promise
// job (after a timer, and after WebAssembly.compile).
const zlib = require('zlib');
const fs = require('fs');
const crypto = require('crypto');
const dns = require('dns');

let onUncaught = (e) => print('uncaught', e.name, e.message);
process.on('uncaughtException', (e) => onUncaught(e));

function attempt(label, fn) {
  try {
    const v = fn();
    print(label, 'ok', typeof v);
  } catch (e) {
    print(label, e.name, e.code, e.message);
  }
}

const tasks = [];
function task(name, fn) { tasks.push([name, fn]); }

task('receivers and callbacks', (done) => {
  const base = Object.getPrototypeOf(Object.getPrototypeOf(zlib.Gzip.prototype));
  attempt('_final()', () => zlib.createGzip()._final());
  attempt('_final(cb)', () => zlib.createGzip()._final(() => 5));
  attempt('_destroy(null)', () => zlib.createGzip()._destroy(null));
  attempt('_destroy(null, cb)', () => zlib.createGzip()._destroy(null, () => 5));
  attempt('close()', () => zlib.createGzip().close());
  attempt('close on undefined', () => zlib.createGzip().close.call(undefined));
  attempt('flush on null', () => zlib.createGzip().flush.call(null));
  attempt('_transform(null)', () => zlib.createGzip()._transform(null, '', () => print('transform cb')));
  attempt('_closed on undefined', () => Object.getOwnPropertyDescriptor(base, '_closed').get.call(undefined));
  attempt('reset on null', () => base.reset.call(null));
  attempt('_processChunk with no handle', () => {
    const d = zlib.createDeflate();
    d._handle = null;
    return d._processChunk(Buffer.from('abc'), zlib.constants.Z_FINISH);
  });
  done();
});

task('no owner', (done) => {
  const g = zlib.createGzip();
  g._handle.jsref = null;
  g.write('abc');
  g.end();
  setTimeout(done, 20);
});

task('params', (done) => {
  for (const [ctor, name] of [['createBrotliCompress', 'Brotli'], [(o) => new zlib.ZstdCompress(o), 'Zstd']]) {
    const make = typeof ctor === 'string' ? (o) => zlib[ctor](o) : ctor;
    attempt(name + ' string params', () => make({ params: 'ab' }));
    attempt(name + ' hex key', () => make({ params: { '0x1': 'x' } }));
    attempt(name + ' binary key taken', () => make({ params: { 1: 2, '0b1': 3 } }));
    attempt(name + ' BOM key', () => make({ params: { '﻿2': 'x' } }));
    attempt(name + ' fraction key', () => make({ params: { '1.5': 1 } }));
    const reads = [];
    attempt(name + ' params getter', () => make({ get params() { reads.push('params'); return { 1: 'x' }; } }));
    print(name, 'params read', reads.length);
  }
  done();
});

task('deflateRaw windowBits 8', (done) => {
  attempt('frozen', () => zlib.createDeflateRaw(Object.freeze({ windowBits: 8 })));
  const opts = { windowBits: 8 };
  zlib.createDeflateRaw(opts).close();
  print('rewritten', opts.windowBits);
  done();
});

task('option reads', (done) => {
  for (const [ctor, o] of [['createGzip', { encoding: 'utf8' }], ['createDeflate', {}],
    ['createInflate', { windowBits: 15 }], ['createInflate', { windowBits: 0 }], ['createInflate', {}],
    ['createDeflateRaw', { windowBits: 8 }], ['createGzip', { objectMode: true, writableObjectMode: true }]]) {
    const log = [];
    const p = new Proxy(o, {
      get(t, k, r) { log.push(String(k)); return Reflect.get(t, k, r); },
      ownKeys(t) { log.push('ownKeys'); return Reflect.ownKeys(t); },
    });
    const s = zlib[ctor](p);
    print(ctor, JSON.stringify(o), log.join(','));
    s.close();
  }
  done();
});

task('zstd classes', (done) => {
  for (const C of [zlib.ZstdCompress, zlib.ZstdDecompress, Object.getPrototypeOf(zlib.ZstdCompress)]) {
    const d = Object.getOwnPropertyDescriptor(C, 'prototype');
    print(C.name, d.writable, d.enumerable, d.configurable);
  }
  done();
});

const bad = Buffer.from('bad');

function syncError(order) {
  process.nextTick(() => order.push('tick'));
  try {
    zlib.inflateSync(bad);
  } catch {
    order.push('caught');
  }
  order.push('end');
}

// Each waits for its callback to have run: a thread-pool callback can take longer than any timer.
function after(label, order, start) {
  return (done) => {
    start(order);
    const wait = () => {
      if (!order.includes('end')) return setTimeout(wait, 5);
      setTimeout(() => { print(label, order.join(' ')); done(); }, 5);
    };
    wait();
  };
}

task('sync error in the main script', (done) => {
  print('main script', mainOrder.join(' '));
  done();
});

task('sync error in an uncaught exception handler', after('uncaught handler', [], (order) => {
  onUncaught = () => {
    onUncaught = (e) => print('uncaught', e.name, e.message);
    syncError(order);
  };
  setTimeout(() => { throw new Error('timer'); }, 1);
}));
task('sync error in an fs callback', after('fs callback', [], (order) => fs.stat('.', () => syncError(order))));
task('sync error in an immediate', after('immediate', [], (order) => setImmediate(() => syncError(order))));
task('sync error in a tick', after('tick', [], (order) => setImmediate(() => process.nextTick(() => syncError(order)))));
task('sync error in a promise job', after('promise job', [], (order) => setTimeout(() => Promise.resolve().then(() => syncError(order)), 1)));
task('sync error in a crypto callback', after('randomBytes', [], (order) => crypto.randomBytes(4, () => syncError(order))));
task('sync error in a pbkdf2 callback', after('pbkdf2', [], (order) => crypto.pbkdf2('a', 'b', 1, 8, 'sha256', () => syncError(order))));
task('sync error in a dns callback', after('lookup', [], (order) => dns.lookup('localhost', () => syncError(order))));
task('sync error after WebAssembly.compile', after('wasm', [], (order) => {
  WebAssembly.compile(new Uint8Array([0, 0x61, 0x73, 0x6d, 1, 0, 0, 0])).then(() => syncError(order));
}));

const mainOrder = [];
syncError(mainOrder);

(async () => {
  for (const [name, fn] of tasks) {
    print('--', name);
    await new Promise((resolve) => fn(resolve));
  }
  print('all done');
})();
