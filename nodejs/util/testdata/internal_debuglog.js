// internal/util/debuglog, node's lib/internal/util/debuglog.js: every export's shape, formatTime,
// NODE_DEBUG's patterns, debuglog's loggers (enabled, the callback, what they write to stderr),
// debugWithTimer and the time functions, with the warnings they emit and the node frames of what is
// thrown through them. Under node it runs with --expose-internals; warp's test hands it the module.
const dl = globalThis.internalDebuglog ?? require('internal/util/debuglog');
const util = require('util');
Error.stackTraceLimit = 50;
// The V8 of node 23 names a method call on a function "Function" (at Function.get [as enabled]);
// V8 14, whose stack traces warp's engine has, names it by the function's name (at logger.get).
const v8Name = (l) => l.replace(/^Function\.(?=get \[as enabled\] \(node:internal\/util\/debuglog:)/, 'logger.');
// What process.stderr is (a net.Socket on a pipe, a SyncWriteStream on a file) is the environment's.
const stderrType = process.stderr.constructor.name;
const frames = (e) => {
  const out = [];
  for (let l of String(e && e.stack).split('\n').map((s) => s.trim())) {
    if (!l.startsWith('at ')) continue;
    l = v8Name(l.slice(3)).replace(`${stderrType}.write`, 'stderr.write');
    if (/^(show|main|run) /.test(l) || /node:internal\/(timers|process\/task_queues|modules)/.test(l)) break;
    out.push(l.includes('node:') ? l : (/^(?:async |new )?(\S+) \(/.exec(l) || [, '<anonymous>'])[1]);
  }
  return out.join(' | ');
};
const head = (e) => String(e && e.stack).split('\n')[0];
const show = (label, f) => {
  try {
    const v = f();
    print(label, 'ok', typeof v === 'function' ? `[function ${v.name}]` : util.inspect(v));
  } catch (e) {
    print(label, head(e), '|', e && e.code, '|', frames(e));
  }
};
const desc = (o, k) => {
  const d = Object.getOwnPropertyDescriptor(o, k);
  if (!d) return 'none';
  const v = (x) => (typeof x === 'function' ? 'fn:' + x.name : x !== null && typeof x === 'object' ? 'object' : String(x));
  return Object.keys(d).map((x) => `${x}=${v(d[x])}`).join(',');
};
const isCtor = (f) => {
  try {
    Reflect.construct(String, [], f);
    return true;
  } catch {
    return false;
  }
};
const shape = (f) => {
  let s = `${typeof f} ${f.name} ${f.length} own:${Reflect.ownKeys(f).map(String).join('/')} ctor:${isCtor(f)}`;
  if (f.prototype) s += ` proto:${Reflect.ownKeys(f.prototype).map(String).join('/')}`;
  return s;
};
const tick = () => new Promise((resolve) => setImmediate(resolve));
process.on('warning', (w) => print('warning', w.name, w.code, w.message, '|', frames(w)));

const pid = String(process.pid);
const written = [];
const realWrite = process.stderr.write;
const capture = function write(s) {
  written.push(String(s).split(pid).join('PID'));
  return true;
};
process.stderr.write = capture;
const flush = (label) => print(label, JSON.stringify(written.splice(0)));
const realHrtime = process.hrtime;
const durations = [];
process.hrtime = function hrtime(prev) {
  if (prev === undefined) return [7, 700];
  print('hrtime', util.inspect(prev));
  return durations.shift() ?? [0, 1500000];
};
const realReplaceAll = String.prototype.replaceAll;
const counting = (label, v) => ({
  valueOf() {
    print(label, 'valueOf');
    return v;
  },
  toString() {
    print(label, 'toString');
    return String(v);
  },
});

async function main() {
  delete process.env.FORCE_COLOR;
  print('keys', Reflect.ownKeys(dl).map(String).join(','));
  for (const k of Reflect.ownKeys(dl)) {
    const v = dl[k];
    print('export', String(k), desc(dl, k), typeof v === 'function' ? shape(v) : util.inspect(v));
  }

  for (const ms of [0, -0, 0.0004, 0.0005, 0.5, 1, 1.0625, 1.23456, 999.9995, 999.9999, 1000, 1000.0001, 1062.5,
    1500.5, 59999.9999, 60000, 61234.5678, 599999, 3599999.9996, 3600000, 3723004.5, 172800000, 360000000000,
    -5, -1000, -61000, NaN, Infinity, -Infinity, 1e21, 5e-7, 2 ** 53, '1500', '', true, false, null]) {
    show(`formatTime ${typeof ms} ${String(ms)}`, () => dl.formatTime(ms));
  }
  for (const ms of [undefined, '12', 12n, 2000n, Symbol('s'), {}, [], [61000]]) {
    show(`formatTime ${typeof ms} ${Array.isArray(ms) ? 'array' : ''}`, () => dl.formatTime(ms));
  }
  show('formatTime counting 500', () => dl.formatTime(counting('c500', 500)));
  show('formatTime counting 2000', () => dl.formatTime(counting('c2000', 2000)));
  show('formatTime counting 61000', () => dl.formatTime(counting('c61000', 61000)));
  show('formatTime counting 3700000', () => dl.formatTime(counting('c3700000', 3700000)));
  show('formatTime throwing valueOf', () => dl.formatTime({ valueOf() { throw new Error('vo'); } }));
  const atMinute = { n: 0, valueOf() { this.n++; if (this.n === 3) throw new Error('vo3'); return 61000; } };
  show('formatTime throwing third valueOf', () => dl.formatTime(atMinute));
  Object.defineProperty(Array.prototype, 1, { configurable: true, get() { print('Array.prototype[1] get'); return 'P'; } });
  show('formatTime proto index NaN', () => dl.formatTime(Infinity));
  show('formatTime proto index big', () => dl.formatTime(1e25));
  delete Array.prototype[1];

  show('init number', () => dl.initializeDebugEnv(123));
  show('init object', () => dl.initializeDebugEnv({
    replace(re, s) {
      print('replace', re instanceof RegExp, re.source, re.flags, re.lastIndex, s, this === undefined);
      return {
        replaceAll(a, b) {
          print('replaceAll', a, b);
          return this;
        },
        toString() {
          return 'ZQOBJ';
        },
      };
    },
  }));
  show('init object enabled', () => [dl.debuglog('zqobj').enabled, dl.debuglog('zqob').enabled]);
  show('init replace not function', () => dl.initializeDebugEnv({ replace: 1 }));
  show('init replaceAll throws', () => dl.initializeDebugEnv({ replace() { return { replaceAll() { throw new Error('ra'); } }; } }));
  show('init empty', () => dl.initializeDebugEnv(''));
  show('init empty enabled', () => dl.debuglog('').enabled);
  show('init undefined', () => dl.initializeDebugEnv());
  show('init undefined enabled', () => dl.debuglog('undefined').enabled);
  show('init zero', () => dl.initializeDebugEnv(0));
  show('init patterns', () => dl.initializeDebugEnv('zqfoo,zqba*,zq.x,zqa|zqb,(zqx),[zqy]{2}^$+?\\zqz,ZQß,zqi̇'));
  for (const set of ['zqfoo', 'ZQFOO', 'zqFo', 'zqfoox', 'xzqfoo', 'zqba', 'zqbar', 'zqbaz9', 'zqb', 'zq.x', 'zqxx',
    'zqa|zqb', 'zqa', 'zqb', '(zqx)', 'zqx', '[zqy]{2}^$+?\\zqz', 'ZQSS', 'zqß', 'ZQİ', 'zqi̇', 'zqfoo,zqba']) {
    show(`enabled ${JSON.stringify(set)}`, () => dl.debuglog(set).enabled);
  }
  show('enabled star', () => {
    dl.initializeDebugEnv('zq*');
    return [dl.debuglog('zq').enabled, dl.debuglog('zqanything').enabled, dl.debuglog('azq').enabled];
  });
  show('enabled comma edge', () => {
    dl.initializeDebugEnv(',zqc,');
    return [dl.debuglog('').enabled, dl.debuglog('zqc').enabled];
  });

  dl.initializeDebugEnv('zqon,http,http2,zqtimed,zqcolor');
  {
    const log = dl.debuglog('zqoff');
    print('logger', shape(log), desc(log, 'enabled'));
    const get = Object.getOwnPropertyDescriptor(log, 'enabled').get;
    print('enabled getter', shape(get), get.call(null), get.call(log));
    print('prototype', Object.getPrototypeOf(log) === Function.prototype);
  }
  {
    let got = [];
    const log = dl.debuglog('zqoff', function cb(debug) {
      got.push(debug);
      print('cb off', shape(debug), this === undefined, arguments.length);
    });
    print('off call', log('a'), log('b', 2), log());
    print('off enabled', log.enabled, got.length, got[0]('x'));
    const log2 = dl.debuglog('zqoff', (d) => print('cb off 2', d === got[0]));
    print('off enabled first', log2.enabled);
    print('off call after enabled', log2('x'));
  }
  {
    let impl;
    const log = dl.debuglog('zqon', (d) => {
      impl = d;
      print('cb on', shape(d));
    });
    print('on enabled', log.enabled);
    print('on calls', log('one'), log('two %s', 'b'), log('three', 3, { y: [2] }), log(), log('%d%%', 5, 'extra'));
    flush('on written');
    const log2 = dl.debuglog('ZqOn', (d) => print('cb on 2', d === impl));
    log2('second logger');
    flush('on written 2');
    print('impl direct', impl('direct %j', { z: 1 }), impl.call({}, 'this'), new impl('constructed') instanceof impl);
    flush('impl written');
    show('new logger', () => new log());
    dl.initializeDebugEnv('');
    log('after reinit');
    print('after reinit enabled', log.enabled, dl.debuglog('zqon').enabled);
    flush('after reinit written');
    dl.initializeDebugEnv('zqon,http,http2,zqtimed,zqcolor');
  }
  show('set undefined', () => dl.debuglog(undefined)('x'));
  show('set undefined enabled', () => dl.debuglog(undefined).enabled);
  show('set null cb', () => dl.debuglog(null, () => print('never'))('x'));
  show('set symbol', () => dl.debuglog(Symbol('s'))('x', 'y'));
  show('set symbol three', () => dl.debuglog(Symbol('s'))('x', 'y', 'z'));
  show('set object', () => dl.debuglog(counting('setobj', 'zqon'))('via object'));
  flush('set object written');
  show('set number', () => dl.debuglog(12).enabled);
  show('set toString throws', () => dl.debuglog({ toString() { throw new Error('ts'); } }).enabled);
  show('cb throws', () => dl.debuglog('zqon', () => { throw new Error('cb'); })('cb'));
  flush('cb throws written');
  show('cb throws off', () => dl.debuglog('zqother', () => { throw new Error('cb off'); })('cb', 2));
  show('cb not function', () => dl.debuglog('zqon', 'nope')('not fn'));
  flush('cb not function written');
  show('inspect throws', () => dl.debuglog('zqon')({ [util.inspect.custom]() { throw new Error('insp'); } }));
  show('inspect throws two', () => dl.debuglog('zqon')('%o', 1, { [util.inspect.custom]() { throw new Error('insp2'); } }));
  show('toString throws %s', () => dl.debuglog('zqon')('%s', { toString() { throw new Error('ts2'); }, [Symbol.toPrimitive]: undefined }));
  process.stderr.write = function write() { throw new Error('write'); };
  show('write throws', () => dl.debuglog('zqon')('w'));
  process.stderr.write = 5;
  show('write not function', () => dl.debuglog('zqon')('w'));
  process.stderr.write = capture;
  flush('write written');
  show('http', () => dl.debuglog('http')('http %s', 'msg'));
  await tick();
  show('http again', () => dl.debuglog('HTTP')('again'));
  show('http2', () => dl.debuglog('Http2')('h2'));
  await tick();
  flush('http written');
  const realEmit = process.emitWarning;
  process.emitWarning = function emitWarning(m) { print('emitWarning stub', m.slice(0, 50), arguments.length); };
  show('http stub', () => dl.debuglog('http')('stub'));
  process.emitWarning = 7;
  show('http emitWarning not function', () => dl.debuglog('http')('nf'));
  process.emitWarning = realEmit;
  flush('http stub written');
  process.env.FORCE_COLOR = '3';
  show('color', () => dl.debuglog('zqcolor')('c %s %d %o', 'str', 42, { a: [1, 'x'] }, null));
  delete process.env.FORCE_COLOR;
  show('color after', () => dl.debuglog('zqcolor')('plain %d', 1));
  flush('color written');

  {
    const seen = [];
    const t = dl.debugWithTimer('zqtimed', function cb(start, end, log) {
      seen.push([start, end, log]);
      print('timer cb', arguments.length, this === undefined, seen.length);
    });
    print('timer object', Object.getPrototypeOf(t) === Object.prototype, Reflect.ownKeys(t).join(','), desc(t, 'startTimer'));
    for (const k of Object.keys(t)) print('timer fn', k, shape(t[k]));
    durations.push([0, 2500000], [1, 500000000], [62, 0], [3725, 4500000]);
    print('start', t.startTimer('a'));
    for (const f of seen[0]) print('timer internal', shape(f));
    print('start again', t.startTimer('a'));
    await tick();
    print('log', t.logTimer('a'));
    print('log args', t.logTimer('a', 'trace', [1, { b: 2 }]));
    print('log min', t.logTimer('a', undefined, []));
    print('end', t.endTimer('a'));
    print('end again', t.endTimer('a'));
    print('log missing', t.logTimer('zz'));
    await tick();
    print('start default', t.startTimer(), t.endTimer());
    print('start object', t.startTimer(counting('label', 'obj'), counting('trace', 'tr')), t.endTimer('obj'));
    print('cb count', seen.length, seen.every((s) => s[0] === seen[0][0]));
    flush('timer written');
    show('start symbol', () => t.startTimer(Symbol('l')));
    show('end symbol', () => t.endTimer(Symbol('l')));
    show('log symbol', () => t.logTimer(Symbol('l')));
    show('start symbol trace', () => t.startTimer('st', Symbol('t')));
    await tick();
    show('internal start', () => seen[0][0]('direct'));
    show('internal end', () => seen[0][1]('direct'));
    show('internal log', () => seen[0][2]('nope'));
    await tick();
    flush('internal written');
    durations.length = 0;
  }
  {
    let calls = 0;
    const t = dl.debugWithTimer('zqtimeroff', () => calls++);
    print('off timers', t.startTimer('a'), t.logTimer('a'), t.endTimer('a'), t.endTimer('b'), calls);
    flush('off timers written');
  }
  show('timer set undefined', () => dl.debugWithTimer(undefined, () => {}));
  show('timer set symbol', () => dl.debugWithTimer(Symbol('t'), () => {}));
  show('timer cb not function', () => dl.debugWithTimer('zqtimed', 3).startTimer('x'));
  show('timer cb throws', () => dl.debugWithTimer('zqtimed', () => { throw new Error('tcb'); }).endTimer('x'));
  show('timer http', () => {
    const t = dl.debugWithTimer('http', () => {});
    t.startTimer('h');
    t.endTimer('h');
  });
  await tick();
  flush('timer http written');

  const store = (label) => {
    const m = new Map();
    return {
      get(k) { print(label, 'get', k); return m.get(k); },
      has(k) { print(label, 'has', k); return m.has(k); },
      set(k, v) { print(label, 'set', k, util.inspect(v)); m.set(k, v); return this; },
      delete(k) { print(label, 'delete', k); return m.delete(k); },
    };
  };
  const logImpl = function logImpl(...a) { print('logImpl', a.length, JSON.stringify(a), this === undefined); };
  const s = store('s');
  show('time', () => dl.time(s, 'cat', 'impl', dl.kSkipTrace));
  show('time labels', () => dl.time(s, 'cat', 'impl', dl.kSkipTrace, 'L', 'T'));
  show('time again', () => dl.time(s, 'cat', 'impl', dl.kSkipTrace, 'L'));
  await tick();
  show('time null', () => dl.time(s, 'cat', 'impl', dl.kSkipTrace, null, null));
  show('time number', () => dl.time(s, 'cat', 'impl', 6, 7));
  String.prototype.replaceAll = function replaceAll(a, b) {
    print('replaceAll', JSON.stringify(String(this)), a, b);
    return realReplaceAll.call(this, a, b);
  };
  show('time traced', () => dl.time(s, 'cat', 'impl', dl.kNone, 'tr"a\\ce'));
  show('time traced label', () => dl.time(s, 'cat', 'impl', 0, 'x', 'q"t'));
  show('time flags object', () => dl.time(s, 'cat', 'impl', counting('flags', dl.kSkipTrace), 'fo'));
  show('timeEnd traced', () => dl.timeEnd(s, 'cat', 'impl', dl.kNone, logImpl, 'tr"a\\ce'));
  String.prototype.replaceAll = realReplaceAll;
  show('time flags bigint', () => dl.time(s, 'cat', 'impl', 4n, 'big'));
  show('time flags symbol', () => dl.time(s, 'cat', 'impl', Symbol('f'), 'sym'));
  show('timeEnd', () => dl.timeEnd(s, 'cat', 'impl', dl.kSkipTrace, logImpl, 'L', 'T'));
  show('timeLog', () => dl.timeLog(s, 'cat', 'impl', dl.kSkipTrace, logImpl, 'default', undefined, [1, 2]));
  show('timeLog no args', () => dl.timeLog(s, 'cat', 'impl', dl.kSkipTrace, logImpl));
  show('timeLog args not array', () => dl.timeLog(s, 'cat', 'impl', dl.kSkipTrace, logImpl, 'null', 'tl', 'str'));
  show('timeEnd skip all', () => dl.timeEnd(s, 'cat', 'impl', dl.kSkipLog | dl.kSkipTrace, logImpl, 'null'));
  show('timeEnd missing', () => dl.timeEnd(s, 'cat', 'impl', dl.kSkipTrace, logImpl, 'missing'));
  show('timeLog missing', () => dl.timeLog(s, 'cat', 'impl', dl.kSkipTrace, logImpl, 'missing'));
  await tick();
  show('timeEnd logImpl not function', () => dl.timeEnd(s, 'cat', 'impl', dl.kSkipTrace, 'x', 'default'));
  show('timeLog logImpl throws', () => dl.timeLog(s, 'cat', 'impl', dl.kSkipTrace, () => { throw new Error('li'); }, '7'));
  show('time undefined store', () => dl.time(undefined, 'cat', 'impl', dl.kSkipTrace, 'u'));
  show('time store no has', () => dl.time({}, 'cat', 'impl', dl.kSkipTrace, 'u'));
  show('timeEnd store no get', () => dl.timeEnd({}, 'cat', 'impl', dl.kSkipTrace, logImpl, 'u'));
  show('timeEnd store no delete', () => dl.timeEnd({ get() {} }, 'cat', 'impl', dl.kSkipLog | dl.kSkipTrace, logImpl, 'u'));
  show('time store set throws', () => dl.time({ has() { return false; }, set() { throw new Error('set'); } }, 'c', 'i', dl.kSkipTrace));
  show('time label symbol', () => dl.time(s, 'cat', 'impl', dl.kSkipTrace, Symbol('x')));
  show('time trace symbol', () => dl.time(s, 'cat', 'impl', dl.kSkipTrace, 'ok', Symbol('y')));
  show('timeLog label throws', () => dl.timeLog(s, 'cat', 'impl', 0, logImpl, { toString() { throw new Error('lbl'); } }));
  process.hrtime = 3;
  show('time hrtime not function', () => dl.time(store('h'), 'cat', 'impl', dl.kSkipTrace, 'h'));
  process.hrtime = function hrtime() { throw new Error('hr'); };
  show('time hrtime throws', () => dl.time(store('h2'), 'cat', 'impl', dl.kSkipTrace, 'h'));
  process.hrtime = function hrtime(prev) { return prev ? [1, 'x'] : [0, 0]; };
  {
    const s2 = store('s2');
    dl.time(s2, 'cat', 'impl', dl.kSkipTrace, 'odd');
    show('timeEnd odd duration', () => dl.timeEnd(s2, 'cat', 'impl', dl.kSkipTrace, logImpl, 'odd'));
  }
  process.hrtime = function hrtime(prev) { return prev ? { 0: 2, 1: 5e5 } : [0, 0]; };
  {
    const s3 = store('s3');
    dl.time(s3, 'cat', 'impl', dl.kSkipTrace, 'obj');
    show('timeEnd object duration', () => dl.timeEnd(s3, 'cat', 'impl', dl.kSkipTrace, logImpl, 'obj'));
  }
  await tick();

  process.hrtime = realHrtime;
  process.stderr.write = realWrite;
  dl.initializeDebugEnv(process.env.NODE_DEBUG);
  print('done', written.length);
}
main().catch((e) => print('main failed', head(e), frames(e)));
