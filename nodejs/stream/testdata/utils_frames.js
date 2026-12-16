// internal/streams/utils' stream-kind predicates: what each answers for each kind of value, the
// order of its reads, and the frames of a throw from each read, called plainly and as a method.
// Under node it runs with --expose-internals; warp's test hands it the module.
const utils = globalThis.streamUtils ?? require('internal/streams/utils');
Error.stackTraceLimit = 50;
const frames = (e) => {
  const out = [];
  for (let l of String(e && e.stack).split('\n').map((s) => s.trim())) {
    if (!l.startsWith('at ')) continue;
    l = l.slice(3);
    if (/^(probe|main) /.test(l)) break;
    out.push(l.includes('node:') ? l : (/^(?:async |new )?(\S+(?: \[as \S+\])?) \(/.exec(l) || [, '<anonymous>'])[1]);
  }
  return out.join(' | ');
};
const fn = () => {};
const kinds = {
  'empty': {},
  'write on': { write: fn, on: fn },
  'write': { write: fn },
  'pipe on': { pipe: fn, on: fn },
  'pipe': { pipe: fn },
  'readableState': { _readableState: { x: 1 } },
  'writableState': { _writableState: {} },
  'falsy states': { _readableState: 0, _writableState: '', write: fn, on: fn },
  'readable web': { pipeThrough: fn, getReader: fn, cancel: fn },
  'readable web no cancel': { pipeThrough: fn, getReader: fn },
  'writable web': { getWriter: fn, abort: fn },
  'transform web': { readable: {}, writable: {} },
  'transform null': { readable: null, writable: {} },
  'transform fn': { readable: fn, writable: {} },
  'node and web': { write: fn, on: fn, pipeThrough: fn, getReader: fn, cancel: fn },
};
const names = ['isNodeStream', 'isReadableStream', 'isWritableStream', 'isTransformStream', 'isWebStream'];
const show = (v) => (typeof v === 'object' && v !== null ? 'object' : typeof v === 'function' ? 'function' : JSON.stringify(v));

function probe(label, f) {
  try {
    print(`${label} ok ${show(f())}`);
  } catch (e) {
    print(`${label} ${e.message} | ${frames(e)}`);
  }
}

function main() {
  for (const name of names) {
    const pred = utils[name];
    for (const v of [undefined, null, 0, '', 'str', 1, fn]) probe(`${name} ${typeof v} ${String(v).slice(0, 3)}`, () => pred(v));
    for (const [kind, base] of Object.entries(kinds)) {
      const reads = [];
      const p = new Proxy(base, { get(t, k, r) { reads.push(String(k)); return Reflect.get(t, k, r); } });
      probe(`${name} ${kind}`, () => `${show(pred(p))} reads ${reads.join(',')}`);
    }
  }
  const throwAt = (base, key) => new Proxy(base, {
    get(t, k, r) {
      if (k === key) throw new Error(`${String(key)}`);
      return Reflect.get(t, k, r);
    },
  });
  const cases = [
    ['isNodeStream', {}, '_readableState'],
    ['isNodeStream', {}, '_writableState'],
    ['isNodeStream', {}, 'write'],
    ['isNodeStream', { write: fn }, 'on'],
    ['isNodeStream', {}, 'pipe'],
    ['isNodeStream', { pipe: fn }, 'on'],
    ['isReadableStream', {}, '_readableState'],
    ['isReadableStream', {}, 'pipeThrough'],
    ['isReadableStream', { pipeThrough: fn }, 'getReader'],
    ['isReadableStream', { pipeThrough: fn, getReader: fn }, 'cancel'],
    ['isWritableStream', {}, 'pipe'],
    ['isWritableStream', {}, 'getWriter'],
    ['isWritableStream', { getWriter: fn }, 'abort'],
    ['isTransformStream', {}, '_writableState'],
    ['isTransformStream', {}, 'readable'],
    ['isTransformStream', { readable: {} }, 'writable'],
    ['isWebStream', {}, '_readableState'],
    ['isWebStream', {}, 'getWriter'],
    ['isWebStream', { getWriter: fn }, 'abort'],
    ['isWebStream', {}, 'readable'],
    ['isWebStream', { readable: {} }, 'writable'],
  ];
  for (const [name, base, key] of cases) {
    const pred = utils[name];
    probe(`throw ${name} ${key} plain`, () => pred(throwAt(base, key)));
    probe(`throw ${name} ${key} method`, () => utils[name](throwAt(base, key)));
  }
}
main();
