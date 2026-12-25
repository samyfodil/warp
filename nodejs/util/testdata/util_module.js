// node's util module, lib/util.js: its exports and their shapes, each function of its own over
// valid and invalid arguments, the order of what it reads, its deprecation warnings, and the frames
// of what is thrown through it. Under node it runs with --expose-internals; warp's test hands it the
// internal modules the exports are compared with.
const util = require('util');
const internals = globalThis.internals ?? {
  inspect: require('internal/util/inspect'),
  debuglog: require('internal/util/debuglog'),
  internalUtil: require('internal/util'),
  types: require('internal/util/types'),
};
Error.stackTraceLimit = 50;
delete process.env.FORCE_COLOR;
delete process.env.NO_COLOR;
delete process.env.NODE_DISABLE_COLORS;
const frames = (e) => {
  const out = [];
  for (let l of String(e && e.stack).split('\n').map((s) => s.trim())) {
    if (!l.startsWith('at ')) continue;
    l = l.slice(3);
    if (/^(show|main|section) /.test(l)) break;
    out.push(l.includes('node:') ? l : (/^(?:async |new )?(\S+(?: \[as \S+\])?) \(/.exec(l) || [, '<anonymous>'])[1]);
  }
  return out.join(' | ');
};
const head = (e) => (e instanceof Error ? `${e.name}${e.code ? ` [${e.code}]` : ''}: ${e.message}` : `thrown ${String(e)}`);
const str = (v) => {
  if (typeof v === 'string') return JSON.stringify(v);
  if (typeof v === 'symbol') return v.toString();
  if (typeof v === 'function') return `[function ${v.name}]`;
  if (Array.isArray(v)) return `[${v.map(str).join(',')}]`;
  if (v && typeof v === 'object') {
    const p = Object.getPrototypeOf(v);
    const tag = p === null ? 'null' : p === Object.prototype ? '' : (p.constructor && p.constructor.name) + ' ';
    return `${tag}{${Reflect.ownKeys(v).map((k) => `${String(k)}:${str(v[k])}`).join(',')}}`;
  }
  return String(v);
};
const show = (label, f) => {
  try {
    print(label, 'ok', str(f()));
  } catch (e) {
    print(label, head(e), '|', frames(e));
  }
};
const desc = (o, k) => {
  const d = Object.getOwnPropertyDescriptor(o, k);
  if (!d) return 'none';
  const v = (x) => (typeof x === 'function' ? 'fn:' + x.name : x && typeof x === 'object' ? 'object' : str(x));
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
  const p = Object.getOwnPropertyDescriptor(f, 'prototype');
  const proto = p ? ` proto:${desc(f, 'prototype').replace(/value=[^,]*,/, '')} ${Reflect.ownKeys(p.value).map(String).join('/')}` : '';
  return `${f.name} ${f.length} own:${Reflect.ownKeys(f).map(String).join('/')} ctor:${isCtor(f)} fproto:${Object.getPrototypeOf(f) === Function.prototype}${proto}`;
};
const logged = (name) => new Proxy({}, {
  get(t, k) {
    if (typeof k === 'string') print(`  ${name} get`, k);
    return undefined;
  },
  has(t, k) {
    print(`  ${name} has`, String(k));
    return false;
  },
});
process.on('warning', (w) => print('warning', w.name, w.code, w.message));

function section(name, f) {
  print(`-- ${name}`);
  f();
}

function exportsShape() {
  const keys = Reflect.ownKeys(util).map(String);
  print('keys', keys.join(','));
  for (const k of keys) {
    const d = Object.getOwnPropertyDescriptor(util, k);
    const v = d.value;
    print('export', k, desc(util, k), typeof v === 'function' ? shape(v) : typeof d.get === 'function' ? `getter ${shape(d.get)}` : '');
  }
  print('identity', [
    util.debug === util.debuglog, util.debuglog === internals.debuglog.debuglog,
    util.format === internals.inspect.format, util.formatWithOptions === internals.inspect.formatWithOptions,
    util.inspect === internals.inspect.inspect,
    util.stripVTControlCharacters === internals.inspect.stripVTControlCharacters,
    util.deprecate === internals.internalUtil.deprecate, util.promisify === internals.internalUtil.promisify,
    util.getSystemErrorMap === internals.internalUtil.getSystemErrorMap, util.types === internals.types,
    util.types === require('util/types'), util.aborted === util.aborted,
  ].join(','));
  print('getter results', typeof util.transferableAbortSignal, typeof util.transferableAbortController, typeof util.aborted);
  for (const k of ['parseArgs', 'TextDecoder', 'TextEncoder', 'MIMEType', 'MIMEParams', 'diff']) {
    const before = desc(util, k);
    const v = util[k];
    print('lazy', k, before, '=>', desc(util, k), typeof v);
  }
  print('TextDecoder is global', util.TextDecoder === TextDecoder, util.TextEncoder === TextEncoder);
}

function styleText() {
  show('red', () => util.styleText('red', 'x', { validateStream: false }));
  show('array', () => util.styleText(['bold', 'underline', 'red'], 'x', { validateStream: false }));
  show('empty array', () => util.styleText([], 'x', { validateStream: false }));
  show('stdout not tty', () => util.styleText('red', 'x'));
  show('no options', () => util.styleText('blue', 'y'));
  show('options undefined', () => util.styleText('blue', 'y', undefined));
  show('options null', () => util.styleText('blue', 'y', null));
  show('options number', () => util.styleText('blue', 'y', 1));
  show('tty stream', () => util.styleText('green', 'z', {
    stream: Object.assign(new (require('stream').Writable)(), { isTTY: true, getColorDepth() { return 8; } }),
  }));
  show('tty stream depth 1', () => util.styleText('green', 'z', {
    stream: Object.assign(new (require('stream').Writable)(), { isTTY: true, getColorDepth() { return 1; } }),
  }));
  show('web stream', () => util.styleText('green', 'z', { stream: new WritableStream() }));
  show('bad stream', () => util.styleText('red', 'x', { stream: {} }));
  show('null stream', () => util.styleText('red', 'x', { stream: null }));
  show('bad format', () => util.styleText('nope', 'x', { validateStream: false }));
  show('bad format in array', () => util.styleText(['red', 'nope'], 'x', { validateStream: false }));
  show('format number', () => util.styleText(5, 'x', { validateStream: false }));
  show('format symbol', () => util.styleText(Symbol('s'), 'x', { validateStream: false }));
  show('format object key', () => util.styleText([{ toString() { print('  key toString'); return 'red'; } }], 'x', { validateStream: false }));
  show('text number', () => util.styleText('red', 5));
  show('text missing', () => util.styleText('red'));
  show('validateStream string', () => util.styleText('red', 'x', { validateStream: 'yes' }));
  show('options getters', () => util.styleText('red', 'x', {
    get validateStream() { print('  get validateStream'); return false; },
    get stream() { print('  get stream'); return undefined; },
  }));
  show('options getter throws', () => util.styleText('red', 'x', { get validateStream() { throw new Error('vs'); } }));
  show('order text before validateStream', () => util.styleText('nope', 5, { validateStream: 'x' }));
  show('FORCE_COLOR', () => {
    process.env.FORCE_COLOR = '1';
    try {
      return util.styleText('red', 'x');
    } finally {
      delete process.env.FORCE_COLOR;
    }
  });
  util.inspect.colors.zzcustom = [7, 27];
  show('custom color', () => util.styleText('zzcustom', 'x', { validateStream: false }));
  util.inspect.colors.zzbad = 5;
  show('color not array', () => util.styleText('zzbad', 'x', { validateStream: false }));
  util.inspect.colors.zzsym = [Symbol('open'), 1];
  show('color symbol', () => util.styleText('zzsym', 'x', { validateStream: false }));
  util.inspect.colors.zzundef = undefined;
  show('color undefined', () => util.styleText('zzundef', 'x', { validateStream: false }));
  delete util.inspect.colors.zzcustom;
  delete util.inspect.colors.zzbad;
  delete util.inspect.colors.zzsym;
  delete util.inspect.colors.zzundef;
  show('stream getter', () => util.styleText('red', 'x', { stream: { get pipe() { throw new Error('pipe'); }, on() {} } }));
  show('new styleText', () => typeof new util.styleText('red', 'x', { validateStream: false }));
}

function inherits() {
  function A() {}
  A.prototype.hi = function hi() { return 'hi'; };
  function B() {}
  show('inherits', () => util.inherits(B, A));
  print('super_', desc(B, 'super_'), Object.getPrototypeOf(B.prototype) === A.prototype, new B().hi());
  show('ctor null', () => util.inherits(null, A));
  show('ctor undefined', () => util.inherits(undefined, A));
  show('super null', () => util.inherits(B, null));
  show('super no prototype', () => util.inherits(B, () => {}));
  show('super prototype null', () => util.inherits(function C() {}, { prototype: null }));
  show('ctor arrow', () => util.inherits(() => {}, A));
  show('ctor object', () => {
    const o = { prototype: {} };
    util.inherits(o, A);
    return Object.getPrototypeOf(o.prototype) === A.prototype && o.super_ === A;
  });
  show('ctor string', () => util.inherits('s', A));
  show('ctor frozen', () => util.inherits(Object.freeze(function F() {}), A));
  show('super getter', () => util.inherits(function G() {}, {
    get prototype() { print('  get super prototype'); return {}; },
  }));
  show('ctor getter', () => util.inherits({ get prototype() { print('  get ctor prototype'); return {}; } }, A));
  show('super getter undefined', () => util.inherits(function H() {}, {
    get prototype() { print('  get super prototype'); return undefined; },
  }));
  show('super getter throws', () => util.inherits(function I() {}, { get prototype() { throw new Error('sp'); } }));
  show('cycle', () => util.inherits(A, B));
}

function extend() {
  show('_extend', () => util._extend({ a: 1 }, { b: 2, c: 3 }));
  show('_extend order', () => util._extend({}, {
    get x() { print('  get x'); return 1; },
    get y() { print('  get y'); return 2; },
  }));
  show('_extend source null', () => util._extend({ a: 1 }, null));
  show('_extend source string', () => util._extend({ a: 1 }, 'str'));
  show('_extend source function', () => util._extend({ a: 1 }, Object.assign(() => {}, { f: 1 })));
  show('_extend target null', () => util._extend(null, { a: 1 }));
  show('_extend target frozen', () => util._extend(Object.freeze({}), { a: 1 }));
  show('_extend getter throws', () => util._extend({}, { get a() { throw new Error('ga'); } }));
  print('_extend name', util._extend.name, util._extend.length);
}

function callbackify() {
  async function af(a, b) { return a + b; }
  const cf = util.callbackify(af);
  print('callbackified', shape(cf), desc(cf, 'name'), desc(cf, 'length'));
  const weird = function w() {};
  Object.defineProperty(weird, 'name', { value: 5 });
  Object.defineProperty(weird, 'length', { value: 'x', writable: true });
  const cw = util.callbackify(weird);
  print('weird', desc(cw, 'name'), desc(cw, 'length'));
  const extra = function e() {};
  extra.custom = 1;
  print('extra own', Reflect.ownKeys(util.callbackify(extra)).map(String).join('/'));
  show('callbackify no length', () => {
    const f = function nolen() {};
    delete f.length;
    return util.callbackify(f);
  });
  show('callbackify no name', () => {
    const f = function noname() {};
    delete f.name;
    return util.callbackify(f);
  });
  show('callbackify anonymous', () => util.callbackify(async () => {}).name);
  show('callbackify not function', () => util.callbackify(5));
  show('no callback', () => cf(1, 2));
  show('callback not function', () => cf(1, 2, 3));
  show('returns non-promise', () => util.callbackify(function plain() { return 1; })(() => {}));
  show('returns undefined', () => util.callbackify(function plain() {})(() => {}));
  show('throws sync', () => util.callbackify(function thrower() { throw new Error('sync'); })(() => {}));
  show('new callbackified', () => new cf(() => {}));
  return new Promise((done) => {
    let n = 0;
    const end = () => { if (++n === 6) done(); };
    cf(1, 2, function cb(err, v) { print('cb resolve', err, v, this === undefined); end(); });
    const recv = { tag: 'recv', m: util.callbackify(async function m() { return this.tag; }) };
    recv.m(function cb(err, v) { print('cb this', err, v, this === recv); end(); });
    util.callbackify(async () => { throw new Error('boom'); })((err) => { print('cb reject', head(err)); end(); });
    util.callbackify(async () => { throw null; })((err) => {
      print('cb falsy', head(err), err.reason, frames(err));
      end();
    });
    util.callbackify(async () => { throw 0; })((err) => { print('cb zero', head(err), err.reason); end(); });
    util.callbackify(() => ({ then(f, r) { print('  thenable then', typeof f, typeof r); f('t'); } }))((err, v) => {
      print('cb thenable', err, v);
      end();
    });
  });
}

function systemErrors() {
  show('name -2', () => util.getSystemErrorName(-2));
  show('message -2', () => util.getSystemErrorMessage(-2));
  show('name unknown', () => util.getSystemErrorName(-99999));
  show('message unknown', () => util.getSystemErrorMessage(-99999));
  show('name 0', () => util.getSystemErrorName(0));
  show('name 1', () => util.getSystemErrorName(1));
  show('name -1.5', () => util.getSystemErrorName(-1.5));
  show('name -Infinity', () => util.getSystemErrorName(-Infinity));
  show('name NaN', () => util.getSystemErrorName(NaN));
  show('name string', () => util.getSystemErrorName('-2'));
  show('message string', () => util.getSystemErrorMessage('-2'));
  show('message 2', () => util.getSystemErrorMessage(2));
  show('map', () => util.getSystemErrorMap().get(-2));
}

function errno() {
  show('_errnoException', () => {
    const e = util._errnoException(-2, 'open', 'file.txt');
    return `${head(e)} ${e.errno} ${e.syscall} ${e.path} stack:${JSON.stringify(frames(e))}`;
  });
  show('_exceptionWithHostPort', () => {
    const e = util._exceptionWithHostPort(-111, 'connect', '127.0.0.1', 80, 'extra');
    return `${head(e)} ${e.errno} ${e.syscall} ${e.address} ${e.port} stack:${JSON.stringify(frames(e))}`;
  });
  show('limit restored', () => Error.stackTraceLimit);
  Object.defineProperty(Error, 'stackTraceLimit', { value: 50, writable: false, configurable: true });
  show('_errnoException limit not writable', () => {
    const e = util._errnoException(-2, 'open');
    return `${head(e)} stack:${JSON.stringify(frames(e))}`;
  });
  Object.defineProperty(Error, 'stackTraceLimit', { value: 50, writable: true, configurable: true, enumerable: true });
}

function parseEnv() {
  show('parseEnv', () => util.parseEnv('A=1\nB="two words"\n# comment\nexport C=3\nD=\'x\'\nE\nF=a#b\nG="multi\nline"\n'));
  show('parseEnv empty', () => util.parseEnv(''));
  show('parseEnv number', () => util.parseEnv(5));
  show('parseEnv object', () => util.parseEnv({ toString() { return 'A=1'; } }));
}

function callSites() {
  const here = () => util.getCallSites(2).map((s) => `${s.functionName}@${s.lineNumber}:${s.column}:${s.columnNumber}:${typeof s.scriptId}:${s.scriptName.endsWith('util_module.js')}`);
  show('getCallSites', here);
  show('getCallSites keys', () => Reflect.ownKeys(util.getCallSites(1)[0]).join(','));
  show('getCallSites object', () => util.getCallSites({ sourceMap: false }).length > 1);
  show('getCallSites none', () => util.getCallSites().length > 1);
  show('getCallSites 0', () => util.getCallSites(0));
  show('getCallSites 201', () => util.getCallSites(201));
  show('getCallSites string', () => util.getCallSites('2'));
  show('getCallSites null options', () => util.getCallSites(2, null));
  show('getCallSites bad sourceMap', () => util.getCallSites(2, { sourceMap: 1 }));
  show('getCallSites object bad sourceMap', () => util.getCallSites({ sourceMap: 'x' }));
  show('getCallSites array', () => util.getCallSites([]));
  show('getCallSites options getter', () => util.getCallSites(1, { get sourceMap() { print('  get sourceMap'); return undefined; } }).length);
  show('getCallSites sourceMap', () => here().length === 2 && util.getCallSites(1, { sourceMap: true })[0].functionName);
  show('getCallSite deprecated', () => util.getCallSite(1).length);
}

function misc() {
  show('isDeepStrictEqual', () => [util.isDeepStrictEqual({ a: [1] }, { a: [1] }), util.isDeepStrictEqual(1, '1')].join());
  show('isDeepStrictEqual getter throws', () => {
    const o = () => ({ get a() { throw new Error('getter'); } });
    return util.isDeepStrictEqual(o(), o());
  });
  show('isDeepStrictEqual on this', () => util.isDeepStrictEqual.call({}, [{ a: 1 }], [{ a: 1 }]));
  show('toUSVString', () => util.toUSVString('a\ud800b\udc00'));
  show('toUSVString number', () => util.toUSVString(12));
  show('toUSVString object', () => util.toUSVString({ toString() { print('  toString'); return 'o'; } }));
  show('toUSVString symbol', () => util.toUSVString(Symbol('s')));
  show('toUSVString this', () => util.toUSVString.call(null, 'x'));
  show('new toUSVString', () => new util.toUSVString('x'));
  show('new isDeepStrictEqual', () => new util.isDeepStrictEqual(1, 1));
  show('isArray', () => [util.isArray([]), util.isArray({})].join());
  show('monkeypatch', () => {
    const saved = util.inspect;
    util.inspect = () => 'patched';
    try {
      return util.styleText('red', 'x', { validateStream: false });
    } finally {
      util.inspect = saved;
    }
  });
}

async function run() {
  section('exports', exportsShape);
  section('styleText', styleText);
  section('inherits', inherits);
  section('extend', extend);
  print('-- callbackify');
  await callbackify();
  section('system errors', systemErrors);
  section('errno', errno);
  section('parseEnv', parseEnv);
  section('call sites', callSites);
  section('misc', misc);
  await new Promise((r) => setImmediate(r));
  section('again', () => {
    util._extend({}, { a: 1 });
    util.isArray([]);
    util.getCallSite(1);
  });
  await new Promise((r) => setImmediate(r));
}
run();
