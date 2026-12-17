// internal/streams/utils' state predicates: the export order and lengths, what each answers for
// each kind of stream-like value, the reads it makes in order (into the stream and its states), and
// the frames of a throw from each read it can make, called plainly and as a method.
// Under node it runs with --expose-internals; warp's test hands it the module.
const utils = globalThis.streamUtils ?? require('internal/streams/utils');
Error.stackTraceLimit = 50;
const frames = (e) => {
  const out = [];
  for (let l of String(e && e.stack).split('\n').map((s) => s.trim())) {
    if (!l.startsWith('at ')) continue;
    l = l.slice(3);
    if (/^(probe|main|run) /.test(l)) break;
    out.push(l.includes('node:') ? l : (/^(?:async |new )?(\S+(?: \[as \S+\])?) \(/.exec(l) || [, '<anonymous>'])[1]);
  }
  return out.join(' | ');
};
const show = (v) => (typeof v === 'object' && v !== null ? 'object' : typeof v === 'function' ? 'function' : typeof v === 'symbol' ? 'symbol' : JSON.stringify(v));

print(Object.keys(utils).join(','));
print(Object.keys(utils).filter((k) => typeof utils[k] === 'function').map((k) => `${k}:${utils[k].length}`).join(','));

const fn = () => {};
const kIsDestroyed = Symbol.for('nodejs.stream.destroyed');
const kIsErrored = Symbol.for('nodejs.stream.errored');
const kIsReadable = Symbol.for('nodejs.stream.readable');
const kIsWritable = Symbol.for('nodejs.stream.writable');
const kIsDisturbed = Symbol.for('nodejs.stream.disturbed');
const rstate = (o) => ({ readable: true, ended: false, endEmitted: false, errored: null, errorEmitted: false,
  destroyed: false, closed: false, autoDestroy: true, emitClose: true, length: 0, ...o });
const wstate = (o) => ({ writable: true, ended: false, finished: false, errored: null, errorEmitted: false,
  destroyed: false, closed: false, autoDestroy: true, emitClose: true, length: 0, ...o });
const readable = (o, s) => ({ pipe: fn, on: fn, pause: fn, resume: fn, readable: true, destroyed: false,
  readableEnded: false, _readableState: rstate(s), ...o });
const writable = (o, s) => ({ write: fn, on: fn, writable: true, destroyed: false, writableEnded: false,
  writableFinished: false, _writableState: wstate(s), ...o });
const duplex = (o, rs, ws) => ({ ...readable({}, rs), ...writable({}, ws), ...o });
const kinds = {
  'empty': {},
  'pipe on': { pipe: fn, on: fn },
  'write on': { write: fn, on: fn },
  'readable': readable(),
  'readable ended': readable({ readableEnded: true }, { ended: true }),
  'readable state ended': readable({}, { ended: true, endEmitted: true }),
  'readable ended empty': readable({}, { ended: true, length: 0 }),
  'readable errored': readable({ readableErrored: new Error('re') }, { errored: new Error('rse'), errorEmitted: true }),
  'readable destroyed': readable({ destroyed: true }, { destroyed: true, closed: true }),
  'readable no state': { pipe: fn, on: fn, readable: true },
  'readable odd': readable({ readable: 1, readableDidRead: true }, { ended: 'yes', endEmitted: 0, errored: undefined }),
  'writable': writable(),
  'writable ended': writable({ writableEnded: true }, { ended: true }),
  'writable finished': writable({ writableFinished: true }, { ended: true, finished: true }),
  'writable state finished': writable({}, { ended: true, finished: false, length: 0 }),
  'writable errored': writable({ writableErrored: new Error('we') }, { errored: new Error('wse'), errorEmitted: false }),
  'writable not writable': writable({ writable: false }, { writable: false, closed: false }),
  'duplex': duplex(),
  'duplex half': duplex({}, { readable: false }, { writable: false }),
  'duplex closed': duplex({ closed: true }, { closed: true }, { closed: false }),
  'duplex errored late': duplex({}, { errorEmitted: undefined, errored: undefined }, { errorEmitted: null, errored: new Error('late') }),
  'symbols': readable({ [kIsDestroyed]: true, [kIsErrored]: 0, [kIsReadable]: 'r', [kIsWritable]: null, [kIsDisturbed]: 'd' }),
  'symbols writable': writable({ [kIsWritable]: 'w', [kIsErrored]: undefined }),
  'outgoing': { write: fn, on: fn, _closed: false, _defaultKeepAlive: true, _removedConnection: false, _removedContLen: false, _sent100: false },
  'outgoing closed': { write: fn, on: fn, _closed: true, _defaultKeepAlive: true, _removedConnection: false, _removedContLen: false },
  'server request': readable({ _consuming: false, _dumped: false, req: { upgradeOrConnect: undefined } }),
  'server request upgrade': { _consuming: true, _dumped: false, req: { upgradeOrConnect: true } },
  'iterables': { [Symbol.iterator]: fn, [Symbol.asyncIterator]: 1 },
};
const nested = { _readableState: 'rs.', _writableState: 'ws.', req: 'req.' };
// view is o behind a proxy that logs each read to log, its states behind ones of their own, and throws
// at the read numbered throwAt.
function view(o, prefix, log, throwAt) {
  return new Proxy(o, {
    get(t, k, r) {
      const name = prefix + String(k);
      log.push(name);
      if (log.length - 1 === throwAt) throw new Error(name);
      const v = Reflect.get(t, k, r);
      return typeof k === 'string' && nested[k] && typeof v === 'object' && v !== null ? view(v, nested[k], log, throwAt) : v;
    },
  });
}
const preds = [
  ['isReadableNodeStream', []], ['isReadableNodeStream', [true]], ['isWritableNodeStream', []],
  ['isDuplexNodeStream', []], ['isIterable', []], ['isIterable', [true]], ['isIterable', [false]],
  ['isDestroyed', []], ['isWritableEnded', []], ['isWritableFinished', []], ['isWritableFinished', [false]],
  ['isReadableEnded', []], ['isReadableFinished', []], ['isReadableFinished', [false]], ['isReadable', []],
  ['isWritable', []], ['isFinished', []], ['isFinished', [{ readable: false }]], ['isFinished', [{ writable: false }]],
  ['isWritableErrored', []], ['isReadableErrored', []], ['isClosed', []], ['isServerRequest', []],
  ['isServerResponse', []], ['willEmitClose', []], ['isDisturbed', []], ['isErrored', []],
];

function probe(label, f) {
  try {
    print(`${label} ok ${f()}`);
  } catch (e) {
    print(`${label} ${e.message} | ${frames(e)}`);
  }
}

function main() {
  for (const [name, rest] of preds) {
    const pred = utils[name];
    const label = `${name}(${rest.map((a) => JSON.stringify(a)).join(',')})`;
    for (const v of [undefined, null, 0, '', 'str', 1, fn]) probe(`${label} ${typeof v} ${String(v).slice(0, 3)}`, () => show(pred(v, ...rest)));
    const thrown = new Set();
    let method = true;
    for (const [kind, base] of Object.entries(kinds)) {
      const reads = [];
      probe(`${label} ${kind}`, () => `${show(pred(view(base, '', reads, -1), ...rest))} reads ${reads.join(',')}`);
      for (let i = 0; i < reads.length; i++) {
        const path = reads.slice(0, i + 1).join(',');
        if (thrown.has(path)) continue;
        thrown.add(path);
        probe(`${label} throw ${path}`, () => show(pred(view(base, '', [], i), ...rest)));
        if (method) {
          method = false;
          probe(`${label} method throw ${path}`, () => show(utils[name](view(base, '', [], i), ...rest)));
        }
      }
    }
  }
  const optsThrow = new Proxy({}, { get(t, k) { throw new Error(`opts.${String(k)}`); } });
  probe('isFinished opts throw', () => show(utils.isFinished(kinds.readable, optsThrow)));
  probe('isFinished opts throw writable', () => show(utils.isFinished(kinds['readable ended'], { get readable() { return false; }, get writable() { throw new Error('opts.writable'); } })));
}
main();
