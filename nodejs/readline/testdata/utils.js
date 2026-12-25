// internal/readline/utils: CSI and its escapes, charLengthLeft, charLengthAt, commonPrefix and the
// emitKeys generator, on what readline gives them and on anything else: each operand's conversions,
// in node's order, and each throw's frames. Under node it runs with --expose-internals; warp's test
// hands it the module.
'use strict';
const utils = globalThis.rlUtils ?? require('internal/readline/utils');
const { CSI, charLengthLeft, charLengthAt, commonPrefix, emitKeys, kSubstringSearch } = utils;

// frames are a stack's frames from the first that is not this file's to the next that is, or to the
// module loader's.
const frames = (e) => {
  const out = [];
  for (const l of String(e && e.stack).split('\n').map((s) => s.trim()).filter((s) => s.startsWith('at '))) {
    if (l.includes('node:internal/modules/')) break;
    if (l.includes('utils.js')) {
      if (out.length) break;
      continue;
    }
    out.push(l.slice(3));
  }
  return out.join(' | ');
};
const str = (v) => (typeof v === 'string' ? JSON.stringify(v) : typeof v === 'symbol' ? v.toString() : typeof v === 'bigint' ? `${v}n` : `${v}`);
const show = (label, f) => {
  try {
    print(label, 'ok', str(f()));
  } catch (e) {
    print(label, e.name, e.code, JSON.stringify(e.message), frames(e));
  }
};
const log = [];
const flush = (label) => {
  print(label, log.join(' '));
  log.length = 0;
};
// loud is an object that logs its conversions.
const loud = (name, value, string = value) => ({
  valueOf() {
    log.push(`${name}.valueOf`);
    return value;
  },
  toString() {
    log.push(`${name}.toString`);
    return string;
  },
});

print('keys', Reflect.ownKeys(utils).map(String).join(','));
for (const k of ['CSI', 'charLengthLeft', 'charLengthAt', 'commonPrefix', 'emitKeys']) {
  const f = utils[k];
  print(k, typeof f, f.name, f.length, Object.prototype.hasOwnProperty.call(f, 'prototype'));
}
print('kSubstringSearch', typeof kSubstringSearch, kSubstringSearch.toString());
print('CSI keys', Reflect.ownKeys(CSI).map(String).join(','));
for (const k of ['kEscape', 'kClearToLineBeginning', 'kClearToLineEnd', 'kClearLine', 'kClearScreenDown']) {
  const d = Object.getOwnPropertyDescriptor(CSI, k);
  print('CSI', k, JSON.stringify(d.value), d.writable, d.enumerable, d.configurable);
}

// CSI
show('csi tag', () => CSI`${1};${2}H`);
show('csi none', () => CSI`J`);
show('csi array', () => CSI(['a', 'b', 'c'], 1));
show('csi extra args', () => CSI(['a'], 1, 2));
show('csi loud', () => CSI(['', 'x', ''], loud('a', 7, 'A'), loud('b', 8, 'B')));
flush('csi loud log');
show('csi array-like', () => CSI({
  get length() {
    log.push('length');
    return 2;
  },
  get 0() {
    log.push('0');
    return 'p';
  },
  get 1() {
    log.push('1');
    return 'q';
  },
}, 'r'));
flush('csi array-like log');
show('csi string', () => CSI('xyz', '-'));
show('csi undefined', () => CSI());
show('csi null', () => CSI(null));
show('csi symbol piece', () => CSI([Symbol('s')]));
show('csi symbol arg', () => CSI(['a', 'b'], Symbol('t')));
show('csi throwing arg', () => CSI(['a', 'b'], { valueOf() { throw new RangeError('arg'); } }));
show('csi this', () => CSI.call({ x: 1 }, ['k']));
show('csi new', () => new CSI(['n']));
show('csi length object', () => CSI({ length: loud('n', 2), 0: 'a', 1: 'c' }, 'b'));
flush('csi length object log');
show('csi throwing length', () => CSI({ length: { valueOf() { throw new RangeError('n'); } } }));
show('csi throwing piece', () => CSI({ length: 1, get 0() { throw new RangeError('g'); } }));
show('csi bigint length', () => CSI({ length: 2n, 0: 'x', 1: 'y' }, 'z'));
show('csi args', () => CSI(['a', 'b', 'c'], undefined, null));

// charLengthLeft / charLengthAt
for (const [s, i] of [['abc', 0], ['abc', -1], ['abc', 1], ['abc', 3], ['a\u{1F600}', 3], ['a\u{1F600}', 2], ['\u{1F600}', 2],
  ['\u{1F600}', 1], ['\u{1F600}b', 3], ['\ud83d', 1], ['\ude00', 1], ['', 5], ['x', 1.5], ['ab', '2'], ['ab', NaN], ['ab', Infinity]]) {
  show(`charLengthLeft ${JSON.stringify(s)} ${str(i)}`, () => charLengthLeft(s, i));
  show(`charLengthAt ${JSON.stringify(s)} ${str(i)}`, () => charLengthAt(s, i));
}
show('charLengthLeft loud i', () => charLengthLeft('a\u{1F600}', loud('i', 3)));
flush('charLengthLeft loud i log');
show('charLengthAt loud i', () => charLengthAt('a\u{1F600}', loud('i', 1)));
flush('charLengthAt loud i log');
show('charLengthLeft loud str', () => charLengthLeft(loud('s', 'x', '\u{1F600}'), 2));
flush('charLengthLeft loud str log');
show('charLengthAt loud str', () => charLengthAt(loud('s', 'x', '\u{1F600}'), 0));
flush('charLengthAt loud str log');
show('charLengthAt object length', () => charLengthAt({
  get length() {
    log.push('length');
    return 9;
  },
  toString() {
    log.push('toString');
    return '\u{1F600}';
  },
}, 0));
flush('charLengthAt object length log');
show('charLengthLeft null', () => charLengthLeft(null, 1));
show('charLengthLeft undefined 2', () => charLengthLeft(undefined, 2));
show('charLengthAt null', () => charLengthAt(null, 0));
show('charLengthAt undefined', () => charLengthAt());
show('charLengthAt number', () => charLengthAt(12345, 1));
show('charLengthLeft bigint', () => charLengthLeft('abc', 2n));
show('charLengthLeft bigint 1', () => charLengthLeft('abc', 1n));
show('charLengthAt bigint', () => charLengthAt('abc', 1n));
show('charLengthLeft symbol', () => charLengthLeft('abc', Symbol('i')));
show('charLengthAt symbol', () => charLengthAt('abc', Symbol('i')));
show('charLengthAt symbol str', () => charLengthAt(Symbol('s'), 0));
show('charLengthLeft symbol str', () => charLengthLeft(Symbol('s'), 1));

// commonPrefix
for (const a of [[], ['abc'], ['abc', 'abd', 'ab'], ['b', 'a'], ['same', 'same'], ['', 'x'], ['x\u{1F600}a', 'x\u{1F600}b'],
  ['\u{1F600}', '\u{1F601}'], ['B', 'a', 'A'], [12, 13], [10, 9], [undefined, 'u'], [null, 'nul'], ['only']]) {
  show(`commonPrefix ${JSON.stringify(a)}`, () => commonPrefix(a));
}
show('commonPrefix array-like', () => commonPrefix({ length: 2, 0: 'hello', 1: 'help' }));
show('commonPrefix sparse', () => commonPrefix([, 'a', 'ab']));
show('commonPrefix loud', () => commonPrefix([loud('x', 'k', 'kay'), loud('y', 'k', 'kat')]));
flush('commonPrefix loud log');
show('commonPrefix getters', () => commonPrefix(new Proxy(['ab', 'ac'], {
  get(t, k) {
    if (typeof k === 'string') log.push(`get ${k}`);
    return t[k];
  },
})));
flush('commonPrefix getters log');
show('commonPrefix null', () => commonPrefix(null));
show('commonPrefix undefined', () => commonPrefix());
show('commonPrefix string', () => commonPrefix('zyx'));
show('commonPrefix symbol', () => commonPrefix([Symbol('a'), 'b']));
show('commonPrefix one symbol', () => commonPrefix([Symbol('one')]));
show('commonPrefix length symbol', () => commonPrefix({ length: Symbol('n') }));

// emitKeys
const keyText = (k) => (k && typeof k === 'object' ? `{${Reflect.ownKeys(k).map((p) => `${String(p)}=${str(k[p])}`).join(',')}}` : str(k));
const emitted = [];
const stream = {
  emit(...a) {
    emitted.push(`${a.length}:${str(a[0])}:${str(a[1])}:${keyText(a[2])}`);
    return true;
  },
};
const res = (r) => `${Reflect.ownKeys(r).join(',')}=${str(r.value)}/${r.done}`;
const feed = (label, g, chars) => {
  for (const c of chars) {
    try {
      const r = g.next(c);
      if (r.done) emitted.push(`done ${res(r)}`);
    } catch (e) {
      emitted.push(`threw ${e.name} ${JSON.stringify(e.message)} ${frames(e)}`);
    }
  }
  print(label, emitted.join(' ; '));
  emitted.length = 0;
};

let g = emitKeys(stream);
print('generator', typeof g, Object.prototype.toString.call(g), Object.getPrototypeOf(g) === emitKeys.prototype,
  g[Symbol.iterator]() === g, typeof g.next, typeof g.return, typeof g.throw, Reflect.ownKeys(g).length);
print('first next', res(g.next('ignored')));
const chars = (s) => [...s];
feed('plain', g, chars('aZ5 .~é\u{1F600}'));
feed('controls', g, chars('\r\n\t\b\x7f\x01\x1a\x00\x1f'));
feed('escape alone', g, ['\x1b', '']);
feed('escape escape', g, ['\x1b', '\x1b', '']);
feed('meta letters', g, chars('\x1bb\x1bB\x1b5\x1b \x1b\r\x1b\n\x1b\t\x1b\x7f\x1b.\x1b\x01'));
for (const seq of ['[A', '[B', '[C', '[D', '[E', '[F', '[H', 'OA', 'OB', 'OC', 'OD', 'OE', 'OF', 'OH', 'OP', 'OQ', 'OR', 'OS',
  '[P', '[Q', '[R', '[S', '[11~', '[12~', '[13~', '[14~', '[15~', '[17~', '[18~', '[19~', '[20~', '[21~', '[23~', '[24~',
  '[200~', '[201~', '[[A', '[[B', '[[C', '[[D', '[[E', '[[5~', '[[6~', '[1~', '[2~', '[3~', '[4~', '[5~', '[6~', '[7~', '[8~',
  '[a', '[b', '[c', '[d', '[e', '[2$', '[3$', '[5$', '[6$', '[7$', '[8$', 'Oa', 'Ob', 'Oc', 'Od', 'Oe', '[2^', '[3^', '[5^',
  '[6^', '[7^', '[8^', '[Z', '[1;5C', '[1;2A', '[1;3D', '[5H', '[24;5~', '[3;3~', '[1;9A', 'O5P', 'O2A', '[9z', '[123~',
  '[1;', '[12;a', '[;5A', '[999', '[[1;5A', 'Oz', '[', '[1234~']) {
  feed(`seq ${JSON.stringify(seq)}`, g, chars(`\x1b${seq}`));
}
feed('double escape seq', g, chars('\x1b\x1b[A\x1b\x1bOP'));
feed('timeouts', g, ['\x1b', '[', '1', '', '\x1b', 'O', '', '\x1b', '[', '1', ';', '']);
feed('surrogate halves', g, ['\ud83d', '\ude00', 'x']);
feed('long chars', g, ['ab', '\x1b[A', '', '\x1bab']);

// emitKeys on values that are no characters, each on a fresh generator. once(name, n, v) converts to v
// (both hints) n times, then throws.
const once = (name, n = 1, v = '5') => {
  let left = n;
  const conv = (hint) => () => {
    log.push(`${name}.${hint}`);
    if (left-- <= 0) throw new RangeError(`${name} ${hint}`);
    return v;
  };
  return { valueOf: conv('valueOf'), toString: conv('toString') };
};
const fresh = () => {
  const k = emitKeys(stream);
  k.next();
  return k;
};
for (const [label, vals] of [
  ['numbers', [1, 0, 26, 27, 1.5, -1, 'after']],
  ['true', [true, 'after']],
  ['false', [false, 'after']],
  ['null', [null, 'after']],
  ['undefined', [undefined, 'after']],
  ['loud', [loud('o', 'x', 'Y'), 'after']],
  ['loud ctrl', [loud('c', '\x01', '\x02'), 'after']],
  ['loud low', [loud('l', '\x01', 'q'), 'after']],
  ['loud escape', ['\x1b', loud('e', '[', 'O'), 'A', 'after']],
  ['loud bracket', ['\x1b', '[', loud('b', '[', 'O'), 'A', 'after']],
  ['loud digits', ['\x1b', '[', loud('d', '5', '7'), '~', 'after']],
  ['loud semicolon', ['\x1b', '[', '1', loud('s', ';', ';'), '5', 'A', 'after']],
  ['loud modifier digit', ['\x1b', '[', '1', ';', loud('m', '5', '6'), 'A', 'after']],
  ['loud O modifier', ['\x1b', 'O', loud('m', '3', '4'), 'A', 'after']],
  ['loud O letter', ['\x1b', 'O', loud('n', 'P', 'Q'), 'after']],
  ['loud escaped letter', ['\x1b', loud('x', 'b', 'c'), 'after']],
  ['loud escaped empty', ['\x1b', loud('y', '', ''), 'after']],
  ['array', [['a'], ['\x1b'], [], 'after']],
  ['object', [{}, 'after']],
  ['symbol', [Symbol('k'), 'after']],
  ['symbol escaped', ['\x1b', Symbol('e'), 'after']],
  ['symbol O', ['\x1b', 'O', Symbol('o'), 'after']],
  ['symbol bracket', ['\x1b', '[', Symbol('b'), 'after']],
  ['symbol modifier', ['\x1b', '[', '1', ';', Symbol('m'), 'after']],
  ['symbol escape escape', ['\x1b', '\x1b', Symbol('ee'), 'after']],
  ['symbol O letter', ['\x1b', 'O', '5', Symbol('ol'), 'after']],
  ['symbol second bracket', ['\x1b', '[', '[', Symbol('sb'), 'after']],
  ['symbol digit 1', ['\x1b', '[', '1', Symbol('d1'), 'after']],
  ['symbol digit 2', ['\x1b', '[', '1', '2', Symbol('d2'), 'after']],
  ['symbol digit 3', ['\x1b', '[', '1', '2', '3', Symbol('d3'), 'after']],
  ['symbol last', ['\x1b', '[', '1', ';', '5', Symbol('z'), 'after']],
  ['second throw O', ['\x1b', 'O', once('o2'), 'after']],
  ['second throw O upper', ['\x1b', 'O', once('o3', 2), 'after']],
  ['second throw O code', ['\x1b', 'O', once('o4', 3, 'P'), 'after']],
  ['second throw bracket', ['\x1b', '[', once('b2'), 'after']],
  ['second throw bracket upper', ['\x1b', '[', once('b3', 2), 'after']],
  ['second throw digit', ['\x1b', '[', '1', once('d2'), 'after']],
  ['second throw digit upper', ['\x1b', '[', '1', once('d3', 2), 'after']],
  ['second throw digit 3', ['\x1b', '[', '1', '2', once('d4'), 'after']],
  ['second throw digit 3 upper', ['\x1b', '[', '1', '2', once('d5', 2), 'after']],
  ['second throw semicolon', ['\x1b', '[', '1', ';', once('s2'), 'after']],
  ['second throw semicolon upper', ['\x1b', '[', '1', ';', once('s3', 2), 'after']],
  ['second throw ctrl', [once('c2'), 'after']],
  ['second throw charCode', [once('c3', 2, '\x01'), 'after']],
  ['second throw lower', [once('l2', 3, 'a'), 'after']],
  ['second throw upper test', [once('u2', 4, 'a'), 'after']],
  ['second throw escaped exec', ['\x1b', once('e2', 2, 'a'), 'after']],
  ['length getter', [{ get length() { throw new RangeError('len'); }, valueOf() { return '~'; }, toString() { return '~'; } }, 'after']],
  ['escaped length getter', ['\x1b', { get length() { throw new RangeError('elen'); }, valueOf() { return '~~'; }, toString() { return '~~'; } }, 'after']],
  ['bigint O', ['\x1b', 'O', 5n, 'after']],
  ['bigint', [5n, 'after']],
  ['bigint bracket', ['\x1b', '[', 5n, '~', 'after']],
  ['throwing valueOf', [{ valueOf() { throw new RangeError('vo'); } }, 'after']],
  ['throwing toString', [{ valueOf() { return 'q'; }, toString() { throw new RangeError('ts'); } }, 'after']],
  ['escaped number', ['\x1b', 5, 'after']],
  ['escaped null', ['\x1b', null, 'after']],
  ['escaped undefined', ['\x1b', undefined, 'after']],
  ['O number', ['\x1b', 'O', 3, 'A', 'after']],
  ['bracket numbers', ['\x1b', '[', 2, 4, '~', 'after']],
]) {
  feed(label, fresh(), vals);
  flush(`${label} log`);
}

// the generator protocol
g = emitKeys(stream);
print('return at start', res(g.return(7)), res(g.next('a')));
g = emitKeys(stream);
try {
  g.throw(new Error('start'));
} catch (e) {
  print('throw at start', e.message, res(g.next('a')));
}
g = emitKeys(stream);
g.next();
g.next('\x1b');
print('return at yield', res(g.return('r')), res(g.next('a')), emitted.length);
g = emitKeys(stream);
g.next();
g.next('\x1b');
try {
  g.throw(new TypeError('mid'));
} catch (e) {
  print('throw at yield', e.message, res(g.next('a')));
}
g = emitKeys(stream);
print('return undefined', res(g.return()));
print('done next', res(g.next()), res(g.return(3)));
try {
  g.throw(new Error('after done'));
} catch (e) {
  print('throw after done', e.message);
}
g = emitKeys(stream);
g.next();
for (const [label, f] of [
  ['next foreign', () => g.next.call({}, 'a')],
  ['return foreign', () => g.return.call([], 'a')],
  ['throw foreign', () => g.throw.call(1, 'a')],
  ['next undefined', () => g.next.call(undefined)],
]) show(label, f);
const reentrant = emitKeys({
  emit(ev, s) {
    try {
      reentrant.next('x');
    } catch (e) {
      print('reentrant', e.name, JSON.stringify(e.message), frames(e));
    }
    try {
      reentrant.return(1);
    } catch (e) {
      print('reentrant return', e.name, JSON.stringify(e.message));
    }
    try {
      reentrant.throw(new Error('t'));
    } catch (e) {
      print('reentrant throw', e.name, JSON.stringify(e.message));
    }
  },
});
reentrant.next();
print('reentrant after', res(reentrant.next('q')), res(reentrant.next('r')));
const throwing = emitKeys({
  emit() {
    throw new Error('listener');
  },
});
throwing.next();
show('emit throws', () => throwing.next('a'));
print('after emit throws', res(throwing.next('b')));
const noEmit = emitKeys({});
noEmit.next();
show('no emit', () => noEmit.next('a'));
show('null stream', () => {
  const n = emitKeys(null);
  n.next();
  return n.next('a');
});
show('stream getter', () => {
  const s = emitKeys({
    get emit() {
      log.push('get emit');
      return (...a) => log.push(`emit ${a.length}`);
    },
  });
  s.next();
  s.next('\x1b');
  s.next('[');
  return s.next('A').done;
});
flush('stream getter log');
show('emit this', () => {
  const s = {
    emit() {
      log.push(`this ${this === s}`);
    },
  };
  const k = emitKeys(s);
  k.next();
  return k.next('z').done;
});
flush('emit this log');
show('emitKeys new', () => new emitKeys(stream));
show('emitKeys extra args', () => {
  const k = emitKeys(stream, 1, 2);
  k.next();
  k.next('m');
  return emitted.splice(0).join();
});
show('for of', () => {
  const k = emitKeys(stream);
  let n = 0;
  for (const v of k) {
    if (++n > 3) break;
  }
  return `${n} ${res(k.next('a'))}`;
});
show('spread first', () => {
  const k = emitKeys(stream);
  const [first] = k;
  return `${str(first)} ${res(k.next())}`;
});
