// internal/errors, node's lib/internal/errors.js: every export's shape, every code's classes (the
// NodeError E makes, its HideStackFramesError and the other bases' classes) and the messages and
// errors each makes from a set of argument lists, the exception factories, and the helpers. Under
// node it runs with --expose-internals; warp's test hands it the module.
const e = globalThis.internalErrors ?? require('internal/errors');
const util = require('util');
Error.stackTraceLimit = 50;
const head = (x) => (x !== null && typeof x === 'object' ? String(x.stack).split('\n')[0] : `thrown ${typeof x} ${String(x)}`);
const str = (x) => {
  if (typeof x === 'function') return 'fn:' + x.name;
  if (typeof x === 'symbol') return x.toString();
  if (x !== null && typeof x === 'object') return Array.isArray(x) ? `[${x.map(str).join(',')}]` : 'object';
  return typeof x === 'string' ? JSON.stringify(x) : String(x);
};
const desc = (o, k) => {
  const d = Object.getOwnPropertyDescriptor(o, k);
  return Object.keys(d).map((x) => `${x}=${str(d[x])}`).join(',');
};
const members = (o) => Reflect.ownKeys(o).map((k) => `${String(k)}{${desc(o, k)}}`).join(' ');
const fnInfo = (f) => `${typeof f} '${f.name}' ${f.length}`;
// compact is o's own keys, each with its kind (a getter, a setter, a function by name, or a value)
// and its writable, enumerable and configurable flags.
const compact = (o) => Reflect.ownKeys(o).map((k) => {
  const d = Object.getOwnPropertyDescriptor(o, k);
  const kind = 'value' in d ? (typeof d.value === 'function' ? `fn:${d.value.name}` : typeof d.value) : `${d.get ? 'get:' + d.get.name : ''}${d.set ? 'set:' + d.set.name : ''}`;
  const flags = `${d.writable ? 'w' : ''}${d.enumerable ? 'e' : ''}${d.configurable ? 'c' : ''}`;
  return `${String(k).replace(/^Symbol\((.*)\)$/, '@$1')}=${kind}/${flags}`;
}).join(' ');
// inspected is util.inspect(x) without the stack's frames, which say where the fixture ran.
const inspected = (x) => util.inspect(x, { depth: 1 }).split('\n').filter((l) => !/^\s+at /.test(l)).join(' / ');
const show = (label, f) => {
  try {
    const r = f();
    print(label, 'ok', typeof r === 'string' ? JSON.stringify(r) : inspected(r));
  } catch (x) {
    print(label, 'throws', head(x), '|', x && x.code);
  }
};
// made prints an error's header, class, own keys and their values.
const made = (label, x) => {
  if (x === null || typeof x !== 'object') {
    print(label, 'not an object', str(x));
    return;
  }
  const own = Reflect.ownKeys(x).filter((k) => k !== 'stack').map((k) => {
    const d = Object.getOwnPropertyDescriptor(x, k);
    const v = k === 'message' ? '' : 'value' in d ? str(d.value) : `get:${typeof d.get}/set:${typeof d.set}`;
    return `${String(k)}=${v}${d.enumerable ? '' : '(hidden)'}`;
  });
  print(label, head(x), '|', x.constructor && x.constructor.name, Object.getPrototypeOf(x) && Object.getPrototypeOf(x).constructor.name,
    '|', own.join(' '), '|', Object.keys(x).join(','));
};

function exportsShape() {
  print('keys', Object.keys(e).join(' '));
  for (const k of Object.keys(e)) {
    const f = e[k];
    if (typeof f !== 'function') {
      print(k, typeof f, k === 'codes' ? '' : str(f), desc(e, k));
      continue;
    }
    print(k, fnInfo(f), '|', members(f));
    if (f.prototype) {
      print('  prototype', members(f.prototype));
      const parent = Object.getPrototypeOf(f.prototype);
      print('  extends', parent && parent.constructor && parent.constructor.name, Object.getPrototypeOf(f) === Function.prototype ? 'Function' : Object.getPrototypeOf(f).name);
    }
  }
  print('codes', Object.getPrototypeOf(e.codes) === Object.prototype, Object.keys(e.codes).length);
  print('kIsNodeError', String(e.kIsNodeError), 'kEnhanceStackBeforeInspector', String(e.kEnhanceStackBeforeInspector));
  print('fatalExceptionStackEnhancers', members(e.fatalExceptionStackEnhancers));
}

// The argument lists each code is made with: whatever a code's message takes, one of them is close.
const argLists = [
  [],
  ['x'],
  ['x', 'y'],
  ['x', 'y', 'z'],
  ['name', 'string', 42],
  ['name', ['string', 'Buffer', 'null'], { a: 1 }],
  [5, 'range', 1234567],
  [{ code: 'ENOENT', errno: -2, syscall: 'open' }],
];

function classes() {
  for (const code of Object.keys(e.codes)) {
    const C = e.codes[code];
    const base = Object.getPrototypeOf(C);
    const extra = Reflect.ownKeys(C).filter((k) => !['length', 'name', 'prototype'].includes(k));
    print(code, fnInfo(C), 'base', base.name, '|', extra.map(String).join(','), '|', compact(C.prototype), '|', compact(C));
    for (const k of extra) {
      const O = C[k];
      print('  ', String(k), fnInfo(O), 'base', Object.getPrototypeOf(O).name, Object.getPrototypeOf(O) === C, '|', compact(O.prototype));
    }
  }
}

// messages makes each code from every argument list: the first error made is printed in full, the
// others by their message, and a throw for the wrong number of arguments by the number wanted.
function messages() {
  for (const code of Object.keys(e.codes)) {
    const C = e.codes[code];
    const out = [];
    const wants = {};
    let shown = false;
    argLists.forEach((args, i) => {
      let x;
      try {
        x = new C(...args);
      } catch (t) {
        const m = /provided arguments length \(\d+\) does not match the required ones \((\d+)\)/.exec(t && t.message);
        if (m) (wants[m[1]] ??= []).push(i); else out.push(`${i}:throws ${head(t).slice(0, 120)} ${t && t.code}`);
        return;
      }
      if (!shown) {
        shown = true;
        made(`${code} ${i}`, x);
        out.push(`${i}:shown`);
        return;
      }
      out.push(`${i}:${JSON.stringify(x.message)}`);
    });
    print(code, ...Object.keys(wants).map((n) => `wants${n}:${wants[n].join(',')}`), out.join(' '));
  }
}

function nodeErrors() {
  const C = e.codes.ERR_INVALID_ARG_TYPE;
  const x = new C('a', 'string', 1);
  print('instanceof', x instanceof C, x instanceof TypeError, x instanceof Error, x.constructor === TypeError);
  print('kIsNodeError', e.kIsNodeError in x, x[e.kIsNodeError], Object.prototype.hasOwnProperty.call(x, 'code'));
  print('ownKeys', Reflect.ownKeys(x).map(String).join(','));
  print('toString', x.toString(), C.prototype.toString.call({ name: 'N', message: 'm' }));
  print('stack', head(x), x.name, x.code);
  const H = C.HideStackFramesError;
  const h = new H('a', 'string', 1);
  print('hide', h instanceof C, h.constructor === C, Reflect.ownKeys(h).map(String).join(','), String(h.stack).split('\n').length, head(h));
  const lim = Error.stackTraceLimit;
  Object.defineProperty(Error, 'stackTraceLimit', { value: 3, writable: false, configurable: true });
  const h2 = new H('a', 'string', 1);
  print('hide unwritable limit', String(h2.stack).split('\n').length, Error.stackTraceLimit);
  Object.defineProperty(Error, 'stackTraceLimit', { value: lim, writable: true, configurable: true, enumerable: true });
  class Sub extends C {}
  const s = new Sub('a', 'string', 1);
  print('subclass', s instanceof Sub, s.constructor === TypeError, head(s), s.code);
  x.message = 'changed';
  x.name = 'Renamed';
  print('changed', x.toString(), head(x));
  print('frames', (function maker() { return String(new C('a', 'string', 1).stack).split('\n')[1].trim().split(' ')[1]; })());
  print('e.E', fnInfo(e.E));
}

function factories() {
  const uv = e.UVException;
  made('UVException', new uv({ errno: -2, syscall: 'open', path: '/a', dest: '/b', message: 'msg' }));
  made('UVException nopath', new uv({ errno: -13, syscall: 'read' }));
  made('UVException unknown', new uv({ errno: -99999, syscall: 'x' }));
  made('UVExceptionWithHostPort', new e.UVExceptionWithHostPort(-111, 'connect', '127.0.0.1', 80));
  made('UVExceptionWithHostPort noport', new e.UVExceptionWithHostPort(-111, 'connect', '::1'));
  made('ErrnoException', new e.ErrnoException(-2, 'open', 'orig'));
  made('ErrnoException noorig', new e.ErrnoException(-98, 'bind'));
  made('ExceptionWithHostPort', new e.ExceptionWithHostPort(-98, 'listen', '0.0.0.0', 8080, 'more'));
  made('ExceptionWithHostPort noport', new e.ExceptionWithHostPort(-98, 'listen', '0.0.0.0'));
  made('DNSException', new e.DNSException('ENOTFOUND', 'getaddrinfo', 'nohost.invalid'));
  made('DNSException number', new e.DNSException(-3008, 'getaddrinfo', 'h'));
  made('DNSException nohost', new e.DNSException('ETIMEOUT', 'queryA'));
  made('ConnResetException', new e.ConnResetException('socket hang up'));
  made('AbortError', new e.AbortError());
  made('AbortError opts', new e.AbortError('stop', { cause: 'why' }));
  show('AbortError bad opts', () => new e.AbortError('m', 1));
  made('NodeAggregateError', new e.NodeAggregateError([new Error('a'), new Error('b')], 'all'));
  made('aggregateTwoErrors', e.aggregateTwoErrors(new Error('inner'), new Error('outer')));
  made('aggregateTwoErrors same', (() => { const x = new Error('one'); return e.aggregateTwoErrors(x, x); })());
  made('aggregateTwoErrors no inner', e.aggregateTwoErrors(null, new Error('outer')));
  made('aggregateTwoErrors no outer', e.aggregateTwoErrors(new Error('inner'), undefined));
  made('aggregateTwoErrors agg', e.aggregateTwoErrors(new Error('inner'), new AggregateError([new Error('o1')], 'outer')));
  made('genericNodeError', e.genericNodeError('gen', { code: 'C', extra: 1 }));
  made('SystemError', new e.codes.ERR_SYSTEM_ERROR({ code: 'ESOME', message: 'went wrong', syscall: 'call', path: '/p', dest: '/d', errno: 5, info: 1 }));
  const se = new e.codes.ERR_TTY_INIT_FAILED({ code: 'EBADF', message: 'bad fd', syscall: 'uv_tty_init', errno: -9 });
  made('SystemError tty', se);
  print('SystemError accessors', se.errno, se.syscall, se.path, se.info && typeof se.info);
  se.errno = 7;
  se.syscall = 's2';
  print('SystemError set', se.errno, se.syscall, se.info.errno, se.info.syscall);
  const sp = new e.codes.ERR_SYSTEM_ERROR({ code: 'E', message: 'm', syscall: 's', path: '/x', dest: '/y' });
  print('SystemError path', sp.path, sp.dest, Buffer.isBuffer(sp.info.path));
  sp.path = 'p2';
  print('SystemError path set', sp.path, Buffer.isBuffer(sp.info.path));
  print('SystemError inspect', inspected(sp));
  print('SystemError toString', sp.toString(), Object.keys(sp).join(','));
}

function helpers() {
  for (const v of [undefined, null, true, 1, -0, 1n, 'short', 'x'.repeat(40), Symbol('s'), function named() {}, () => {},
    class K {}, {}, [], new Map(), Object.create(null), new (class Foo {})(), { constructor: 'x' }, new Error('e'), NaN, Infinity]) {
    show(`determineSpecificType ${typeof v}`, () => e.determineSpecificType(v));
  }
  for (const [a, t] of [[[], undefined], [['a'], undefined], [['a', 'b'], undefined], [['a', 'b', 'c'], undefined], [['a', 'b', 'c'], 'or'], [['a', 'b'], 'or']]) {
    show(`formatList ${a.length} ${t}`, () => (t === undefined ? e.formatList(a) : e.formatList(a, t)));
  }
  show('getMessage', () => e.getMessage('ERR_INVALID_ARG_TYPE', ['a', 'string', 1], {}));
  show('getMessage str', () => e.getMessage('ERR_METHOD_NOT_IMPLEMENTED', ['m'], {}));
  show('uvErrmapGet', () => e.uvErrmapGet(-2));
  show('uvErrmapGet none', () => e.uvErrmapGet(-424242));
  show('isErrorStackTraceLimitWritable', () => e.isErrorStackTraceLimitWritable());
  show('isStackOverflowError', () => e.isStackOverflowError(new Error('x')));
  show('isStackOverflowError real', () => { try { (function f() { f(); })(); } catch (x) { return e.isStackOverflowError(x); } });
  show('inspectWithNoCustomRetry', () => e.inspectWithNoCustomRetry({ a: 1, [util.inspect.custom]() { throw new Error('no'); } }));
  show('inspectWithNoCustomRetry ok', () => e.inspectWithNoCustomRetry({ a: [1, 2] }, { compact: true }));
  const w = e.hideStackFrames(function inner(a) { if (a) throw new Error('in'); return this; });
  print('hideStackFrames', fnInfo(w), members(w), typeof w.withoutStackTrace, w.withoutStackTrace.name);
  show('hideStackFrames call', () => w.call('t', 0));
  show('hideStackFrames throws', () => w(1));
  const arrow = new Error('a');
  e.setArrowMessage(arrow, 'arrow text');
  print('setArrowMessage', Reflect.ownKeys(arrow).map(String).join(','));
  const hidden = new Error('h');
  show('hideInternalStackFrames', () => e.hideInternalStackFrames(hidden));
  show('defaultPrepareStackTrace', () => e.defaultPrepareStackTrace(new Error('d'), []));
  show('defaultPrepareStackTrace frames', () => e.defaultPrepareStackTrace(new TypeError('d'), ['f (a.js:1:2)', 'g (b.js:3:4)']));
  show('defaultPrepareStackTrace node', () => e.defaultPrepareStackTrace(new e.codes.ERR_INVALID_ARG_TYPE('a', 'string', 1), ['f (a.js:1:2)']));
  show('ErrorPrepareStackTrace', () => e.ErrorPrepareStackTrace(new RangeError('r'), ['h (c.js:5:6)']));
  show('overrideStackTrace', () => typeof e.overrideStackTrace.get);
  show('fatal before', () => { const s = e.fatalExceptionStackEnhancers.beforeInspector(new Error('b')); return [typeof s, String(s).split('\n')[0]]; });
  show('fatal after', () => e.fatalExceptionStackEnhancers.afterInspector(new Error('a')).split('\n')[0]);
  show('E new code', () => {
    e.E('ERR_FIXTURE_ONLY', 'fixture %s', TypeError, RangeError);
    const F = e.codes.ERR_FIXTURE_ONLY;
    return [F.name, Object.keys(F).join(','), new F('m').message, new F.RangeError('m').name];
  });
}

// frames is the stack of e from its first frame up to the fixture's own: node's internal frames by
// name and position, the fixture's functions by name.
const frames = (x) => {
  const out = [];
  for (let l of String(x && x.stack).split('\n').map((s) => s.trim())) {
    if (!l.startsWith('at ')) continue;
    l = l.slice(3).replace(/^(?:Function|Error)\.ErrorPrepareStackTrace /, 'ErrorPrepareStackTrace ');
    if (/node:internal\/(timers|process\/task_queues|modules)/.test(l)) break;
    if (!l.includes('node:') && /^(probe|main|run|Object\.<anonymous>) /.test(l)) break;
    out.push(l.includes('node:') ? l : (/^(?:async |new )?(\S+) \(/.exec(l) || [, '<anonymous>'])[1]);
  }
  return out.join(' | ');
};
// conv is a value whose conversions and inspection print the frames they run in.
const conv = (label, s) => ({
  toString() { print(`${label} toString`, frames(new Error())); return s; },
  valueOf() { print(`${label} valueOf`, frames(new Error())); return s; },
  [util.inspect.custom]() { print(`${label} inspect`, frames(new Error())); return s; },
});
// getters is an object whose named properties print the frames they are read in.
const getters = (label, values) => {
  const o = {};
  for (const k of Object.keys(values)) {
    Object.defineProperty(o, k, { enumerable: true, configurable: true, get() { print(`${label} get ${k}`, frames(new Error())); return values[k]; } });
  }
  return o;
};
const probe = (label, f) => {
  try {
    const r = f();
    if (Array.isArray(r)) print(label, 'ok', JSON.stringify(r));
    else print(label, 'ok', r !== null && typeof r === 'object' ? head(r) : String(r), '|', r && typeof r === 'object' ? frames(r) : '');
  } catch (x) {
    print(label, 'throws', head(x), '|', x && x.code, '|', frames(x));
  }
};

function framesOf() {
  const c = e.codes;
  probe('format %s', () => new c.ERR_ASSERTION(conv('s', 'str')));
  probe('format two', () => new c.ERR_AMBIGUOUS_ARGUMENT(conv('a', 'A'), conv('b', 'B')));
  probe('format %d', () => new c.ERR_INVALID_FD_TYPE(conv('d', 'D')));
  probe('fn template', () => new c.ERR_INVALID_ADDRESS_FAMILY(conv('t', 'IPv9'), conv('h', 'host'), conv('p', 'port')));
  probe('fn this', () => new c.ERR_ACCESS_DENIED(conv('m', 'msg'), 'perm', 'res'));
  probe('fn arrow', () => new c.ERR_INVALID_CHAR(conv('n', 'name'), conv('f', 'field')));
  probe('fn length', () => new c.ERR_INVALID_ADDRESS_FAMILY(1));
  probe('arg type specific', () => new c.ERR_INVALID_ARG_TYPE('a', 'string', { get constructor() { print('constructor get', frames(new Error())); return { name: 'Ctor' }; } }));
  probe('arg type inspect', () => new c.ERR_INVALID_ARG_TYPE('a', 'string', Object.assign(Object.create(null), { [util.inspect.custom]() { print('nullproto inspect', frames(new Error())); return 'x'; } })));
  probe('arg type bad name', () => new c.ERR_INVALID_ARG_TYPE(1, 'string', 1));
  probe('arg type bad expected', () => new c.ERR_INVALID_ARG_TYPE('a', [1], 1));
  probe('arg type object', () => new c.ERR_INVALID_ARG_TYPE('a', 'object', 1));
  probe('arg value inspect', () => new c.ERR_INVALID_ARG_VALUE('a', conv('v', 'V')));
  probe('arg value range', () => new c.ERR_INVALID_ARG_VALUE.RangeError('a', 1, conv('r', 'is bad')));
  probe('out of range', () => new c.ERR_OUT_OF_RANGE(conv('n', 'num'), conv('r', '>= 0'), 5));
  probe('hide', () => new c.ERR_INVALID_ARG_TYPE.HideStackFramesError('a', 'string', conv('x', 'X')));
  probe('hide frames', () => { const x = new c.ERR_INVALID_ARG_TYPE.HideStackFramesError('a', 'string', 1); return [x.stack.split('\n').length]; });
  probe('system', () => new c.ERR_SYSTEM_ERROR(getters('ctx', { code: 'E', message: 'm', syscall: 's', path: '/p', dest: '/d', errno: 1 })));
  probe('system plain', () => new c.ERR_TTY_INIT_FAILED({ code: 'E', message: 'm', syscall: 's' }));
  probe('uv', () => new e.UVException(getters('uv', { errno: -2, message: '', syscall: 'open', path: conv('p', '/p'), dest: conv('d', '/d'), extra: 1 })));
  probe('uv host port', () => new e.UVExceptionWithHostPort(-111, conv('s', 'connect'), conv('a', '1.2.3.4'), conv('p', 80)));
  probe('errno', () => new e.ErrnoException(-2, conv('s', 'open'), conv('o', 'orig')));
  probe('errno bad', () => new e.ErrnoException('x', 'open'));
  probe('errno positive', () => new e.ErrnoException(2, 'open'));
  probe('host port', () => new e.ExceptionWithHostPort(-98, conv('s', 'listen'), conv('a', 'addr'), 8, conv('x', 'more')));
  probe('dns', () => new e.DNSException(-3008, conv('s', 'getaddrinfo'), conv('h', 'host')));
  probe('dns code', () => new e.DNSException(conv('c', 'ECODE'), 'q'));
  probe('dns nodata', () => new e.DNSException(-3007, 'q'));
  probe('conn reset', () => new e.ConnResetException(conv('m', 'gone')));
  probe('abort', () => new e.AbortError(conv('m', 'stop'), getters('opts', { cause: 'c' })));
  probe('abort bad', () => new e.AbortError('m', 'str'));
  probe('aggregate', () => e.aggregateTwoErrors(new Error('in'), getters('outer', { errors: undefined, message: 'om', code: 'OC' })));
  probe('aggregate list', () => { const o = new AggregateError([], 'x'); return e.aggregateTwoErrors(new Error('in'), o).errors.length; });
  probe('node aggregate', () => new e.NodeAggregateError([getters('first', { code: 'FC' })], conv('m', 'agg')));
  probe('generic', () => e.genericNodeError(conv('m', 'gen'), getters('props', { a: 1, b: 2 })));
  probe('generic frames', () => e.genericNodeError('gen', {}));
  probe('hideStackFrames', () => e.hideStackFrames(function user(x) { print('user fn', frames(new Error())); throw new Error('u'); })(1));
  probe('hideStackFrames limit 0', () => { const l = Error.stackTraceLimit; Error.stackTraceLimit = 0; try { return e.hideStackFrames(function u2() { throw new TypeError('v'); })(); } finally { Error.stackTraceLimit = l; } });
  probe('determine', () => e.determineSpecificType({ get constructor() { print('determine ctor', frames(new Error())); return { get name() { print('determine name', frames(new Error())); return 'N'; } }; } }));
  probe('isStackOverflowError', () => e.isStackOverflowError({ get name() { print('so name', frames(new Error())); return 'RangeError'; }, message: 'Maximum call stack size exceeded' }));
  probe('beforeInspector', () => e.fatalExceptionStackEnhancers.beforeInspector({ get stack() { return 'S'; }, [e.kEnhanceStackBeforeInspector]() { print('enhance', frames(new Error())); return 'E'; } }));
  probe('getMessage fn', () => e.getMessage('ERR_INVALID_CHAR', [conv('g', 'G')], {}));
  probe('getMessage short', () => e.getMessage('ERR_INVALID_ADDRESS_FAMILY', [1], {}));
  probe('getMessage template', () => e.getMessage('ERR_ASSERTION', [conv('t', 'T')], {}));
  probe('getMessage bad', () => e.getMessage('ERR_ASSERTION', [], {}));
  probe('throwing toString', () => new c.ERR_ASSERTION({ toString() { throw new RangeError('from toString'); } }));
  probe('prepareStackTrace', () => {
    const orig = Error.prepareStackTrace;
    Error.prepareStackTrace = (err, trace) => { print('prepare', frames(new Error()), trace.length > 0, typeof trace[0]); return 'prepared'; };
    try { return new Error('p').stack; } finally { Error.prepareStackTrace = orig; }
  });
  probe('prepareStackTraceCallback', () => e.prepareStackTraceCallback(globalThis, new Error('q'), ['f (a.js:1:2)']));
  probe('prepareStackTraceCallback global', () => e.prepareStackTraceCallback({ Error: { prepareStackTrace(err, t) { print('global prepare', frames(new Error())); return 'g'; } } }, new Error('q'), []));
  probe('overrideStackTrace', () => { const x = new Error('o'); e.overrideStackTrace.set(x, (err, t) => { print('override', frames(new Error()), Array.isArray(t)); return 'overridden'; }); return x.stack; });
  probe('setInternalPrepareStackTrace', () => {
    e.setInternalPrepareStackTrace((err, t) => `internal ${err.message} ${t.length}`);
    try { return e.prepareStackTraceCallback(globalThis, new Error('i'), ['a', 'b']); } finally { e.setInternalPrepareStackTrace(e.defaultPrepareStackTrace); }
  });
  probe('hideInternalStackFrames', () => { const x = new Error('hidden'); e.hideInternalStackFrames(x); return [x.stack.split('\n')[0], frames(x)]; });
  probe('E user', () => {
    class Mine extends Error {}
    e.E('ERR_FIXTURE_FN', function(a) { print('E fn', frames(new Error()), this instanceof Mine); return `fn ${a}`; }, Mine, TypeError);
    const F = e.codes.ERR_FIXTURE_FN;
    return [new F('x').message, new F.TypeError('y').message, Object.getPrototypeOf(F) === Mine];
  });
  probe('E system', () => {
    e.E('ERR_FIXTURE_SYS', 'fixture sys', e.SystemError);
    return new e.codes.ERR_FIXTURE_SYS({ code: 'C', message: 'm', syscall: 's' });
  });
  probe('E hide', () => {
    e.E('ERR_FIXTURE_HIDE', 'hide %s', RangeError, TypeError, e.codes.ERR_INVALID_ARG_TYPE.HideStackFramesError);
    return Object.keys(e.codes.ERR_FIXTURE_HIDE).join(',');
  });
  probe('inspect class', () => util.inspect(c.ERR_INVALID_ARG_TYPE));
  probe('inspect class plain', () => util.inspect(c.ERR_FS_FILE_TOO_LARGE));
  probe('inspect error', () => util.inspect(new c.ERR_INVALID_ARG_TYPE('a', 'string', 1)).split('\n')[0]);
  probe('call without new', () => c.ERR_INVALID_ARG_TYPE('a', 'string', 1));
  probe('system call without new', () => c.ERR_SYSTEM_ERROR({}));
}

exportsShape();
classes();
nodeErrors();
factories();
helpers();
framesOf();
messages();
