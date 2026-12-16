// internal/validators, node's lib/internal/validators.js: every export's shape, what each accepts and
// returns, what each throws with its frames (hideStackFrames' wrapper takes the stack again from its
// caller; withoutStackTrace and the unwrapped exports leave their HideStackFramesError none), and the
// frames user code run inside one sees. Under node it runs with --expose-internals; warp's test hands
// it the module.
const v = globalThis.internalValidators ?? require('internal/validators');
const util = require('util');
Error.stackTraceLimit = 50;
// A frame whose receiver is a function is named "Function.m" by node 23's V8 and by the function's
// debug name by V8 14, as warp's engine does; frames prints such a method without its receiver.
const frames = (e) => {
  const out = [];
  for (let l of String(e && e.stack).split('\n').map((s) => s.trim())) {
    if (!l.startsWith('at ')) continue;
    l = l.slice(3);
    if (/node:internal\/(timers|process\/task_queues|modules)/.test(l)) break;
    if (!l.includes('node:') && /^(show|main|run|Object\.<anonymous>) /.test(l)) break;
    l = l.replace(/^(?:Function|wrappedFn)\.withoutStackTrace /, 'withoutStackTrace ');
    out.push(l.includes('node:') ? l : (/^(?:async |new )?(\S+) \(/.exec(l) || [, '<anonymous>'])[1]);
  }
  return out.join(' | ');
};
const head = (e) => (e !== null && typeof e === 'object' ? String(e.stack).split('\n')[0] : `thrown ${typeof e} ${String(e)}`);
const show = (label, f) => {
  try {
    const r = f();
    print(label, 'ok', util.inspect(r));
  } catch (e) {
    print(label, head(e), '|', e && e.code, '|', e && e.constructor && e.constructor.name, '|', frames(e));
  }
};
const desc = (o, k) => {
  const d = Object.getOwnPropertyDescriptor(o, k);
  const s = (x) => (typeof x === 'function' ? 'fn:' + x.name : x !== null && typeof x === 'object' ? 'object' : String(x));
  return Object.keys(d).map((x) => `${x}=${s(d[x])}`).join(',');
};
const members = (o) => Reflect.ownKeys(o).map((k) => `${String(k)}{${desc(o, k)}}`).join(' ');
const fnInfo = (f) => `${typeof f} '${f.name}' ${f.length}`;

function plain(f, ...args) { return f(...args); }
function method(name, ...args) { return v[name](...args); }
function bare(name, ...args) { const inner = v[name].withoutStackTrace; return inner(...args); }
// conv is an object whose conversions print the frames they run in, valueOf giving n.
const conv = (label, n) => ({
  valueOf() { print(`${label} valueOf`, frames(new Error())); return n; },
  toString() { print(`${label} toString`, frames(new Error())); return String(n); },
});

function shapes() {
  print('keys', Object.keys(v).join(' '));
  print('module', members(v).length > 0, Object.getPrototypeOf(v) === Object.prototype);
  for (const k of Object.keys(v)) {
    const f = v[k];
    if (typeof f !== 'function') {
      print(k, typeof f, f, desc(v, k));
      continue;
    }
    print(k, fnInfo(f), '|', members(f));
    if (f.prototype) print('  prototype', members(f.prototype), Object.getPrototypeOf(f.prototype) === Object.prototype);
    const inner = f.withoutStackTrace;
    if (inner) print('  inner', fnInfo(inner), '|', members(inner), '|', inner.prototype, util.types.isAsyncFunction(inner));
  }
  print('shared wrapper', v.validateString === v.validateNumber, v.validateString.withoutStackTrace === v.validateNumber.withoutStackTrace);
  print('new wrapper', (() => { try { return typeof new v.validateString('s', 'n'); } catch (e) { return e.message; } })());
  print('new inner', (() => { try { return typeof new v.validateString.withoutStackTrace('s', 'n'); } catch (e) { return e.message; } })());
  print('new isInt32', (() => { try { return typeof new v.isInt32(1); } catch (e) { return e.message; } })());
}

function calls() {
  const sig = AbortSignal.abort();
  const table = [
    ['isInt32', 1], ['isInt32', 2 ** 31], ['isInt32', -1], ['isInt32', 1.5], ['isInt32', '1'], ['isInt32', -0],
    ['isUint32', -1], ['isUint32', 2 ** 32 - 1], ['isUint32', 2 ** 32], ['isUint32', '1'],
    ['parseFileMode', '644', 'mode'], ['parseFileMode', '0o644', 'mode'], ['parseFileMode', undefined, 'mode', 0o777],
    ['parseFileMode', null, 'mode', 0o600], ['parseFileMode', -1, 'mode'], ['parseFileMode', 'x', 'mode'],
    ['parseFileMode', 1.5, 'mode'], ['parseFileMode', '777', 'mode', 5], ['parseFileMode', 2 ** 32, 'mode'],
    ['parseFileMode', {}, 'mode'], ['parseFileMode', undefined, 'mode'],
    ['validateArray', [], 'a'], ['validateArray', 'x', 'a'], ['validateArray', [1], 'a', 2],
    ['validateArray', { length: 5 }, 'a'], ['validateArray', [1, 2], 'a', 2],
    ['validateStringArray', ['a', 'b'], 's'], ['validateStringArray', ['a', 1], 's'], ['validateStringArray', 'x', 's'],
    ['validateBooleanArray', [true, false], 'b'], ['validateBooleanArray', [true, 0], 'b'], ['validateBooleanArray', {}, 'b'],
    ['validateAbortSignalArray', [], 'sigs'], ['validateAbortSignalArray', [sig], 'sigs'], ['validateAbortSignalArray', [null], 'sigs'],
    ['validateAbortSignalArray', [sig, {}], 'sigs'], ['validateAbortSignalArray', 'x', 'sigs'], ['validateAbortSignalArray', [undefined], 'sigs'],
    ['validateBoolean', true, 'b'], ['validateBoolean', 1, 'b'],
    ['validateBuffer', Buffer.alloc(1)], ['validateBuffer', new DataView(new ArrayBuffer(1))], ['validateBuffer', 'x'],
    ['validateBuffer', 'x', 'buf'], ['validateBuffer', new ArrayBuffer(1), 'buf'],
    ['validateDictionary', null, 'd'], ['validateDictionary', undefined, 'd'], ['validateDictionary', () => {}, 'd'],
    ['validateDictionary', 1, 'd'], ['validateDictionary', 'x', 'd'],
    ['validateEncoding', 'ab', 'hex'], ['validateEncoding', 'abc', 'hex'], ['validateEncoding', 'abc', 'utf8'],
    ['validateEncoding', 'abc', 'HEX'], ['validateEncoding', { length: 3 }, 'hex'], ['validateEncoding', 'abc', undefined],
    ['validateEncoding', 'abc', 'nope'],
    ['validateFunction', () => {}, 'f'], ['validateFunction', 1, 'f'], ['validateFunction', class {}, 'f'],
    ['validateInt32', 1, 'i'], ['validateInt32', 2 ** 31, 'i'], ['validateInt32', 1.5, 'i'], ['validateInt32', '1', 'i'],
    ['validateInt32', 0, 'i', 1], ['validateInt32', 5, 'i', 1, 4], ['validateInt32', -0, 'i'],
    ['validateInteger', 1, 'n'], ['validateInteger', 2 ** 53, 'n'], ['validateInteger', NaN, 'n'],
    ['validateInteger', Infinity, 'n'], ['validateInteger', 5, 'n', 0, 4], ['validateInteger', 10n, 'n'],
    ['validateNumber', 1, 'n'], ['validateNumber', '1', 'n'], ['validateNumber', NaN, 'n'], ['validateNumber', NaN, 'n', 0],
    ['validateNumber', 5, 'n', 0, 4], ['validateNumber', 5, 'n', undefined, 4], ['validateNumber', -1, 'n', 0],
    ['validateNumber', 5, 'n', null, null], ['validateNumber', NaN, 'n', undefined, 1], ['validateNumber', 0.5, 'n', 1, 2.5],
    ['validateObject', {}, 'o'], ['validateObject', null, 'o'], ['validateObject', [], 'o'], ['validateObject', () => {}, 'o'],
    ['validateObject', null, 'o', v.kValidateObjectAllowNullable], ['validateObject', [], 'o', v.kValidateObjectAllowArray],
    ['validateObject', () => {}, 'o', v.kValidateObjectAllowFunction], ['validateObject', 1, 'o', v.kValidateObjectAllowObjectsAndNull],
    ['validateObject', null, 'o', v.kValidateObjectAllowArray], ['validateObject', 'x', 'o', v.kValidateObjectAllowObjects],
    ['validateObject', [], 'o', 8],
    ['validateOneOf', 'a', 'x', ['a', 'b']], ['validateOneOf', 'c', 'x', ['a', 1, null, undefined]], ['validateOneOf', NaN, 'x', [NaN]],
    ['validateOneOf', 1, 'x', []],
    ['validatePlainFunction', () => {}, 'f'], ['validatePlainFunction', async () => {}, 'f'],
    ['validatePlainFunction', async function* g() {}, 'f'], ['validatePlainFunction', function* g() {}, 'f'],
    ['validatePort', 80], ['validatePort', '80'], ['validatePort', ' '], ['validatePort', 65536], ['validatePort', 0, 'p', false],
    ['validatePort', -1], ['validatePort', '0x10'], ['validatePort', 1.5], ['validatePort', null], ['validatePort', 0],
    ['validatePort', '  443  '], ['validatePort', 65535.0, 'Port'], ['validatePort', '', 'p'], ['validatePort', '1e3'],
    ['validateSignalName', 'SIGINT'], ['validateSignalName', 'sigint'], ['validateSignalName', 'NOPE'], ['validateSignalName', 1, 'sig'],
    ['validateSignalName', 1],
    ['validateString', 's', 's'], ['validateString', 1, 's'], ['validateString', Symbol('x'), 's'], ['validateString', {}, 's'],
    ['validateString', new (class Foo {})(), 's'], ['validateString', null, 's'], ['validateString', 1n, 's'],
    ['validateString', 'x'.repeat(40) * 1, 's'], ['validateString', () => {}, 's'],
    ['validateUint32', 1, 'u'], ['validateUint32', -1, 'u'], ['validateUint32', 0, 'u', true], ['validateUint32', 2 ** 32, 'u'],
    ['validateUint32', '1', 'u'], ['validateUint32', 1.5, 'u'],
    ['validateUndefined', undefined, 'u'], ['validateUndefined', null, 'u'],
    ['validateUnion', 'a', 'u', ['a', 'b']], ['validateUnion', 'c', 'u', ['a', 'b']],
    ['validateAbortSignal', undefined, 's'], ['validateAbortSignal', sig, 's'], ['validateAbortSignal', { aborted: false }, 's'],
    ['validateAbortSignal', null, 's'], ['validateAbortSignal', {}, 's'], ['validateAbortSignal', 1, 's'],
    ['validateLinkHeaderValue', '</a>; rel=preload'], ['validateLinkHeaderValue', ['</a>; rel=preload', '</b>']],
    ['validateLinkHeaderValue', []], ['validateLinkHeaderValue', 'bad'], ['validateLinkHeaderValue', ['</a>', 'bad']],
    ['validateLinkHeaderValue', 5], ['validateLinkHeaderValue', undefined], ['validateLinkHeaderValue', ['</a>', undefined]],
    ['validateLinkHeaderValue', '<a>; rel="x"'], ['validateLinkHeaderValue', '<a>; rel="x'],
    ['validateInternalField', { k: 1 }, 'k', 'C'], ['validateInternalField', {}, 'k', 'C'], ['validateInternalField', null, 'k', 'C'],
    ['validateInternalField', Object.create({ k: 1 }), 'k', 'C'], ['validateInternalField', () => {}, 'k', 'C'],
    ['validateFiniteNumber', undefined, 'f'], ['validateFiniteNumber', 1, 'f'], ['validateFiniteNumber', NaN, 'f'],
    ['validateFiniteNumber', Infinity, 'f'], ['validateFiniteNumber', '1', 'f'], ['validateFiniteNumber', null, 'f'],
    ['checkRangesOrGetDefault', undefined, 'c', 0, 10, 5], ['checkRangesOrGetDefault', 3, 'c', 0, 10, 5],
    ['checkRangesOrGetDefault', 11, 'c', 0, 10, 5], ['checkRangesOrGetDefault', -Infinity, 'c', 0, 10, 5],
    ['checkRangesOrGetDefault', 'x', 'c', 0, 10, 5], ['checkRangesOrGetDefault', NaN, 'c', 0, 10, 5],
  ];
  for (const [name, ...args] of table) {
    const label = `${name}(${args.map((a) => (typeof a === 'string' ? JSON.stringify(a) : typeof a === 'function' ? 'fn' : util.inspect(a, { breakLength: Infinity }))).join(', ')})`;
    show(label, () => plain(v[name], ...args));
  }
}

function modes() {
  show('method validateString', () => method('validateString', 1, 's'));
  show('method validateUnion', () => method('validateUnion', 'c', 'u', ['a']));
  show('method parseFileMode', () => method('parseFileMode', -1, 'mode'));
  show('method validateAbortSignalArray', () => method('validateAbortSignalArray', [{}], 'sigs'));
  show('bare validateString', () => bare('validateString', 1, 's'));
  show('bare validateStringArray', () => bare('validateStringArray', 'x', 's'));
  show('bare validateLinkHeaderValue', () => bare('validateLinkHeaderValue', 5));
  show('bare validatePort', () => bare('validatePort', '80'));
  show('bare checkRangesOrGetDefault', () => bare('checkRangesOrGetDefault', 11, 'c', 0, 10, 5));
  show('called with this', () => v.validateString.call({}, 1, 's'));
  const { validateNumber } = v;
  show('destructured', () => validateNumber('x', 'n'));
  Error.stackTraceLimit = 0;
  show('limit 0', () => plain(v.validateString, 1, 's'));
  Error.stackTraceLimit = 2;
  show('limit 2', () => plain(v.validateString, 1, 's'));
  const saved = Object.getOwnPropertyDescriptor(Error, 'stackTraceLimit');
  delete Error.stackTraceLimit;
  show('limit deleted', () => plain(v.validateString, 1, 's'));
  print('limit after', util.inspect(Object.getOwnPropertyDescriptor(Error, 'stackTraceLimit')));
  Object.defineProperty(Error, 'stackTraceLimit', { value: 50, writable: false, configurable: true });
  show('limit read-only', () => plain(v.validateString, 1, 's'));
  Object.defineProperty(Error, 'stackTraceLimit', saved);
  Error.stackTraceLimit = 50;
}

function inside() {
  const arrayTrap = new Proxy([], {
    get(t, k, r) {
      if (k === 'length') print('length trap', frames(new Error()));
      return Reflect.get(t, k, r);
    },
  });
  show('proxy array plain', () => plain(v.validateArray, arrayTrap, 'a'));
  show('proxy array method', () => method('validateArray', arrayTrap, 'a', 1));
  show('proxy array bare', () => bare('validateArray', arrayTrap, 'a'));
  const elem = ['x'];
  Object.defineProperty(elem, 0, { get() { print('element getter', frames(new Error())); return 'x'; } });
  show('accessor element', () => plain(v.validateStringArray, elem, 's'));
  const ctorGetter = { get constructor() { print('constructor getter', frames(new Error())); return Object; } };
  show('message getter', () => plain(v.validateString, ctorGetter, 's'));
  show('message getter bare', () => bare('validateString', ctorGetter, 's'));
  const hasTrap = new Proxy({}, { has(t, k) { print('has trap', String(k), frames(new Error())); return k === 'aborted'; } });
  show('has trap', () => plain(v.validateAbortSignal, hasTrap, 's'));
  const gopdTrap = new Proxy({}, { getOwnPropertyDescriptor(t, k) { print('gopd trap', String(k), frames(new Error())); return undefined; } });
  show('gopd trap', () => plain(v.validateInternalField, gopdTrap, 'k', 'C'));
  const data = { get length() { print('data length', frames(new Error())); return 3; } };
  const enc = { length: 3, toString() { print('encoding toString', frames(new Error())); return 'hex'; } };
  show('encoding objects', () => plain(v.validateEncoding, data, enc));
  const link = { toString() { print('link toString', frames(new Error())); return '</a>'; } };
  show('link object', () => plain(v.validateLinkHeaderValue, [link]));
  const port = { valueOf() { print('port valueOf'); return 1; } };
  show('port object', () => plain(v.validatePort, port));
  const bounds = { toString() { print('bound toString', frames(new Error())); return '3'; }, valueOf() { return 3; } };
  show('number bound', () => plain(v.validateNumber, 5, 'n', 0, bounds));
  show('integer bound', () => plain(v.validateInteger, 5, 'n', bounds));
  show('oneOf element', () => plain(v.validateOneOf, 'z', 'x', [{ toString() { print('oneOf toString', frames(new Error())); return 'q'; } }]));
  show('union element', () => plain(v.validateUnion, 'z', 'x', [{ toString() { print('union toString', frames(new Error())); return 'q'; } }]));
  const sigs = new Proxy([], { get(t, k, r) { if (k === 'length') print('signals length', frames(new Error())); return Reflect.get(t, k, r); } });
  show('abort signal array', () => plain(v.validateAbortSignalArray, sigs, 'sigs'));
}

function conversions() {
  show('integer bounds', () => plain(v.validateInteger, 5, 'n', conv('imin', 0), conv('imax', 4)));
  show('integer bounds method', () => method('validateInteger', -1, 'n', conv('imin', 0), conv('imax', 4)));
  show('int32 bounds', () => plain(v.validateInt32, 5, 'n', conv('i32min', 0), conv('i32max', 4)));
  show('number bounds', () => plain(v.validateNumber, 5, 'n', conv('nmin', 0), conv('nmax', 4)));
  show('number low', () => plain(v.validateNumber, -1, 'n', conv('nlow', 0)));
  show('number NaN', () => plain(v.validateNumber, NaN, 'n', conv('nnan', 0)));
  show('ranges', () => plain(v.checkRangesOrGetDefault, 11, 'c', conv('lower', 0), conv('upper', 10), 5));
  show('ranges low', () => plain(v.checkRangesOrGetDefault, -1, 'c', conv('lower2', 0), conv('upper2', 10), 5));
  show('array min', () => plain(v.validateArray, [1], 'a', conv('minLength', 2)));
  show('string array name', () => plain(v.validateStringArray, ['a', 1], conv('sname', 0)));
  show('boolean array name', () => plain(v.validateBooleanArray, [1], conv('bname', 0)));
  show('signal array name', () => plain(v.validateAbortSignalArray, [{}], conv('aname', 0)));
  show('signal array null name', () => plain(v.validateAbortSignalArray, [null], conv('anull', 0)));
  show('object options', () => plain(v.validateObject, 1, 'o', conv('options', 0)));
  show('object options set', () => plain(v.validateObject, null, 'o', conv('options7', 7)));
  show('field key', () => plain(v.validateInternalField, {}, conv('key', 0), 'C'));
  show('field key ok', () => plain(v.validateInternalField, { 0: 1 }, conv('key0', 0), 'C'));
  show('field proxy', () => plain(v.validateInternalField, new Proxy({}, {
    getOwnPropertyDescriptor(t, k) { print('field gopd', frames(new Error())); return { value: 1, configurable: true }; },
  }), 'k', 'C'));
  const tp = { [Symbol.toPrimitive](hint) { print('toPrimitive', hint, frames(new Error())); return 3; } };
  show('toPrimitive hint', () => plain(v.validateInteger, 5, 'n', 0, tp));
  show('toPrimitive length', () => plain(v.validateArray, new Proxy([], { get(t, k) { return k === 'length' ? tp : undefined; } }), 'a', 4));
  show('string length', () => plain(v.validateArray, new Proxy([], { get(t, k) { return k === 'length' ? '10' : undefined; } }), 'a', '9'));
  show('bigint bound', () => plain(v.validateNumber, 5, 'n', 1n, 4n));
  show('bigint length', () => plain(v.validateArray, new Proxy([], { get(t, k) { return k === 'length' ? 1n : undefined; } }), 'a', 2));
  show('symbol bound', () => plain(v.validateNumber, 5, 'n', Symbol('s')));
  show('date bound', () => plain(v.validateNumber, 5, 'n', new Date(10)));
  const signals = new Proxy([null], { get(t, k, r) { if (k === '0') print('signal element', frames(new Error())); return Reflect.get(t, k, r); } });
  show('signal element', () => plain(v.validateAbortSignalArray, signals, 'sigs'));
  const hints = new Proxy(['</a>'], { get(t, k, r) { if (k !== 'constructor') print('hints', String(k), frames(new Error())); return Reflect.get(t, k, r); } });
  show('hints proxy', () => plain(v.validateLinkHeaderValue, hints));
  const enc4 = { get length() { print('enc length', frames(new Error())); return 4; }, toString() { print('enc4 toString', frames(new Error())); return 'UTF8'; } };
  show('encoding 4', () => plain(v.validateEncoding, 'abc', enc4));
  for (const [n, s] of [[5, 'ASCII'], [6, 'Latin1'], [7, 'UTF16LE'], [8, 'UTF-16LE'], [9, 'BASE64URL']]) {
    const e = { length: n, toString() { print(`enc${n} toString`, frames(new Error())); return s; } };
    show(`encoding ${n}`, () => plain(v.validateEncoding, 'abc', e));
  }
  show('encoding method', () => method('validateEncoding', 'abc', { length: 3, toString() { print('encm toString', frames(new Error())); return 'hex'; } }));
  show('encoding bare', () => bare('validateEncoding', 'abc', { length: 3, toString() { print('encb toString', frames(new Error())); return 'hex'; } }));
  show('encoding symbol', () => plain(v.validateEncoding, 'abc', Symbol('e')));
  show('encoding throws', () => plain(v.validateEncoding, 'abc', { length: 3, toString() { throw new Error('enc'); } }));
  show('length throws', () => plain(v.validateEncoding, { get length() { throw new Error('len'); } }, 'hex'));
  show('data null', () => plain(v.validateEncoding, null, 'hex'));
  const lengthOf = (label, n, el) => new Proxy([], { get(t, k) { return k === 'length' ? conv(label, n) : k === 'constructor' ? Array : el(k); } });
  show('string array loop', () => plain(v.validateStringArray, lengthOf('sl', 1, () => 'x'), 's'));
  show('boolean array loop', () => plain(v.validateBooleanArray, lengthOf('bl', 1, () => true), 'b'));
  show('signal array loop', () => plain(v.validateAbortSignalArray, lengthOf('al', 1, () => ({ aborted: false })), 'sigs'));
  const reads = (label, value) => new Proxy([value], { get(t, k, r) { if (k === '0') print(`${label} read`, frames(new Error())); return Reflect.get(t, k, r); } });
  show('string element reads', () => plain(v.validateStringArray, reads('se', 1), 's'));
  show('boolean element reads', () => plain(v.validateBooleanArray, reads('be', 1), 'b'));
  show('boolean element ok', () => plain(v.validateBooleanArray, reads('bf', false), 'b'));
  show('encoding length', () => plain(v.validateEncoding, { length: conv('dlen', 3) }, 'hex'));
  show('encoding length even', () => plain(v.validateEncoding, { length: conv('dlen2', 2) }, 'hex'));
  show('hints loop', () => plain(v.validateLinkHeaderValue, lengthOf('hl', 2, () => '</a>')));
  show('link symbol', () => plain(v.validateLinkHeaderValue, [Symbol('l')]));
  show('link primitive', () => plain(v.validateLinkHeaderValue, [1, '</a>']));
}

function thrownInside() {
  const throwing = (x) => new Proxy([], { get(t, k) { if (k === 'length') throw x; return undefined; } });
  show('throws error', () => plain(v.validateArray, throwing(new Error('inner')), 'a'));
  show('throws error bare', () => bare('validateArray', throwing(new Error('inner')), 'a'));
  show('throws primitive', () => plain(v.validateArray, throwing(5), 'a'));
  show('throws null', () => plain(v.validateArray, throwing(null), 'a'));
  show('throws frozen', () => plain(v.validateArray, throwing(Object.freeze(new Error('frozen'))), 'a'));
  show('throws plain object', () => plain(v.validateArray, throwing({ msg: 'o' }), 'a'));
  const { proxy, revoke } = Proxy.revocable([], {});
  revoke();
  show('revoked array', () => plain(v.validateArray, proxy, 'a'));
  show('revoked object', () => plain(v.validateObject, proxy, 'o'));
  show('revoked union', () => plain(v.validateUnion, 'x', 'u', proxy));
  Error.stackTraceLimit = 0;
  show('throws error limit 0', () => plain(v.validateArray, throwing(new Error('inner0')), 'a'));
  Error.stackTraceLimit = 50;
}

shapes();
calls();
modes();
inside();
conversions();
thrownInside();
