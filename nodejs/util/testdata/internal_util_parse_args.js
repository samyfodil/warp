// internal/util/parse_args/{utils,parse_args}, node's lib/internal/util/parse_args/*.js: the exports'
// shapes, parseArgs over every option kind and token, its errors and their frames. Under node it
// runs with --expose-internals; warp's test hands it the modules.
const utils = globalThis.internalParseArgsUtils ?? require('internal/util/parse_args/utils');
const main = globalThis.internalParseArgs ?? require('internal/util/parse_args/parse_args');
const { parseArgs } = main;
Error.stackTraceLimit = 50;
const frames = (e) => {
  const out = [];
  for (let l of String(e && e.stack).split('\n').map((s) => s.trim())) {
    if (!l.startsWith('at ')) continue;
    l = l.slice(3);
    if (/^(show|main) /.test(l)) break;
    out.push(l.includes('node:') ? l : (/^(?:async |new )?(\S+) \(/.exec(l) || [, '<anonymous>'])[1]);
  }
  return out.join(' | ');
};
const head = (e) => String(e && e.stack).split('\n')[0];
const str = (v) => {
  if (typeof v === 'string') return JSON.stringify(v);
  if (typeof v === 'symbol') return v.toString();
  if (v && typeof v === 'object') {
    const p = Object.getPrototypeOf(v) === null ? 'null:' : '';
    return p + JSON.stringify(v, (k, x) => (x === undefined ? '#undef' : x));
  }
  return String(v);
};
const show = (label, f) => {
  try {
    print(label, 'ok', str(f()));
  } catch (e) {
    print(label, head(e), '|', e.code, '|', frames(e));
  }
};
const isCtor = (f) => {
  try {
    Reflect.construct(String, [], f);
    return true;
  } catch {
    return false;
  }
};
const shape = (f) => `${typeof f} ${f.name} ${f.length} own:${Reflect.ownKeys(f).map(String).join('/')} ctor:${isCtor(f)}`;

print('utils keys', Object.keys(utils).join(','));
for (const k of Object.keys(utils)) print('utils', k, shape(utils[k]));
print('main keys', Object.keys(main).join(','), shape(parseArgs));

const o = { foo: { type: 'string', short: 'f' }, bar: { type: 'boolean', short: 'b' }, baz: { type: 'string', multiple: true } };
const withProc = (argv, execArgv, f) => {
  const a = process.argv, e = process.execArgv;
  process.argv = argv;
  process.execArgv = execArgv;
  try { return f(); } finally { process.argv = a; process.execArgv = e; }
};
const A = (args, config = {}) => show(JSON.stringify(args) + ' ' + JSON.stringify(config), () => parseArgs({ args, options: o, ...config }));
A([]);
A(['--foo', 'x', '--bar']);
A(['--foo=x', '-b']);
A(['-f', 'x', '-bf', 'y']);
A(['-bfx']);
A(['-fx']);
A(['--baz', 'a', '--baz=b', '--baz', 'c']);
A(['--foo', '--bar']);
A(['--foo', '-x'], { strict: false });
A(['--', '--foo', 'x']);
A(['-']);
A(['x'], { allowPositionals: true });
A(['x']);
A(['--unknown']);
A(['--unknown'], { allowPositionals: true });
A(['-z']);
A(['--bar=1']);
A(['--foo']);
A(['-f']);
A(['--foo=-x']);
A(['--foo', '-x']);
A(['-f', '-x']);
A(['--no-bar'], { allowNegative: true });
A(['--no-bar'], { allowNegative: false });
A(['--no-foo'], { allowNegative: true });
A(['--no-nope'], { allowNegative: true });
A(['--bar', '--no-bar'], { allowNegative: true, tokens: true });
A(['--foo', 'x', '-b', '--', 'p', '-q'], { tokens: true, allowPositionals: true });
A(['-bf', 'v', '--baz=z', 'pos', '--', '--k'], { tokens: true, strict: false });
A(['-abc', '--x=1', '--y', '--__proto__=1', '--__proto__'], { strict: false, tokens: true });
A([1, null], { strict: false });
A([undefined], { strict: false });
A([{ length: 2, 0: '-', 1: 'x', toString() { return '-x'; } }], { strict: false });
A(['--foo=a=b'], { tokens: true });
show('defaults', () => parseArgs({ args: [], options: { a: { type: 'string', default: 'd' }, b: { type: 'boolean', default: true }, c: { type: 'string', multiple: true, default: ['x', 'y'] }, d: { type: 'boolean', multiple: true, default: [false] }, e: { type: 'string' } } }));
show('defaults override', () => parseArgs({ args: ['--a=1', '--b=2'], strict: false, options: { a: { type: 'string', default: 'd' }, b: { type: 'boolean', default: true } } }));
show('default proto', () => parseArgs({ args: [], options: { __proto__: { x: { type: 'string' } }, ['__proto__']: { type: 'string', default: 'p' } } }));
show('default bad string', () => parseArgs({ args: [], options: { a: { type: 'string', default: 1 } } }));
show('default bad bool', () => parseArgs({ args: [], options: { a: { type: 'boolean', default: 'x' } } }));
show('default bad str array', () => parseArgs({ args: [], options: { a: { type: 'string', multiple: true, default: 'x' } } }));
show('default bad str array el', () => parseArgs({ args: [], options: { a: { type: 'string', multiple: true, default: [1] } } }));
show('default bad bool array', () => parseArgs({ args: [], options: { a: { type: 'boolean', multiple: true, default: [1] } } }));
show('default bad bool array 2', () => parseArgs({ args: [], options: { a: { type: 'boolean', multiple: true, default: true } } }));
show('no config', () => withProc(['node', 's'], [], () => parseArgs()));
show('config null', () => withProc(['node', 's'], [], () => parseArgs(null)));
show('config number', () => withProc(['node', 's'], [], () => parseArgs(5)));
show('config str', () => withProc(['node', 's'], [], () => parseArgs('x')));
show('args not array', () => parseArgs({ args: 'x' }));
show('strict not bool', () => parseArgs({ args: [], strict: 1 }));
show('allowPositionals not bool', () => parseArgs({ args: [], allowPositionals: 1 }));
show('tokens not bool', () => parseArgs({ args: [], tokens: 1 }));
show('allowNegative not bool', () => parseArgs({ args: [], allowNegative: 1 }));
show('options not object', () => parseArgs({ args: [], options: 1 }));
show('options null', () => parseArgs({ args: [], options: null }));
show('options array', () => parseArgs({ args: [], options: [] }));
show('option not object', () => parseArgs({ args: [], options: { a: 1 } }));
show('option no type', () => parseArgs({ args: [], options: { a: {} } }));
show('option bad type', () => parseArgs({ args: [], options: { a: { type: 'number' } } }));
show('short not string', () => parseArgs({ args: [], options: { a: { type: 'string', short: 1 } } }));
show('short long', () => parseArgs({ args: [], options: { a: { type: 'string', short: 'ab' } } }));
show('short empty', () => parseArgs({ args: [], options: { a: { type: 'string', short: '' } } }));
show('multiple not bool', () => parseArgs({ args: [], options: { a: { type: 'string', multiple: 1 } } }));
show('inherited fields ignored', () => parseArgs({ args: ['--a'], options: { a: Object.create({ type: 'string' }) } }));
show('inherited config', () => withProc(['node', 's'], [], () => parseArgs(Object.create({ args: ['--x'] }))));
show('proto option inherited', () => parseArgs({ args: ['--toString'], options: {} }));
show('multiple bool', () => parseArgs({ args: ['--a', '--a'], options: { a: { type: 'boolean', multiple: true } } }));
show('positional tokens', () => parseArgs({ args: ['a', 'b'], strict: false, tokens: true }));

const log = [];
const spy = (label, v) => ({ get [label]() { log.push(label); return v; } });
show('getter order', () => {
  const cfg = {
    get args() { log.push('args'); return ['--a=1']; },
    get strict() { log.push('strict'); return true; },
    get allowPositionals() { log.push('allowPositionals'); return false; },
    get tokens() { log.push('tokens'); return false; },
    get allowNegative() { log.push('allowNegative'); return false; },
    get options() { log.push('options'); return { a: { get type() { log.push('type'); return 'string'; }, get short() { log.push('short'); return 'a'; }, get multiple() { log.push('multiple'); return false; }, get default() { log.push('default'); return 'x'; } } }; },
  };
  const r = parseArgs(cfg);
  return log.join(',') + ' ' + str(r);
});
for (const k of ['args', 'strict', 'allowPositionals', 'tokens', 'allowNegative', 'options']) {
  show('throwing ' + k, () => parseArgs({ get [k]() { throw new Error('boom ' + k); } }));
}
show('throwing type', () => parseArgs({ args: [], options: { a: { get type() { throw new Error('boom type'); } } } }));
show('throwing default', () => parseArgs({ args: [], options: { a: { type: 'string', get default() { throw new Error('boom default'); } } } }));
show('throwing short', () => parseArgs({ args: [], options: { a: { type: 'string', get short() { throw new Error('boom short'); } } } }));
show('throwing multiple', () => parseArgs({ args: [], options: { a: { type: 'string', get multiple() { throw new Error('boom multiple'); } } } }));
show('throwing option', () => parseArgs({ args: ['--a'], options: { get a() { throw new Error('boom a'); } } }));
show('throwing arg toString', () => parseArgs({ args: [{ length: 2, toString() { throw new Error('boom arg'); } }], strict: false }));
show('throwing arg length', () => parseArgs({ args: [{ get length() { throw new Error('boom len'); } }], strict: false }));

const trap = (name) => new Proxy({ a: { type: 'string' } }, { [name](...a) { throw new Error('trap ' + name); } });
for (const t of ['ownKeys', 'getOwnPropertyDescriptor', 'get', 'has']) {
  show('proxy options ' + t, () => parseArgs({ args: ['--a=1', '-b'], options: trap(t), strict: false }));
}
show('proxy config', () => parseArgs(new Proxy({ args: ['--a'], strict: false }, { getOwnPropertyDescriptor(t, k) { log.push('gopd ' + String(k)); return Reflect.getOwnPropertyDescriptor(t, k); }, get(t, k) { log.push('get ' + String(k)); return t[k]; } })) && log.join(','));
show('proxy args', () => parseArgs({ args: new Proxy(['--a'], { get(t, k) { throw new Error('args ' + String(k)); } }), strict: false }));
show('proxy option config', () => parseArgs({ args: ['--a=1'], options: { a: new Proxy({ type: 'string' }, { getOwnPropertyDescriptor() { throw new Error('gopd'); } }) } }));

show('argv default', () => withProc(['node', 'script', '-a', 'x'], [], () => parseArgs({ strict: false })));
for (const flag of ['-e', '--eval', '-p', '--print']) {
  show('argv ' + flag, () => withProc(['node', '-a', 'x'], [flag, 'code'], () => parseArgs({ strict: false })));
}
show('argv other flag', () => withProc(['node', 'script', '-a'], ['--no-warnings'], () => parseArgs({ strict: false })));
show('argv missing', () => withProc(['node', 'script', '-a'], undefined, () => parseArgs({ strict: false })));
show('argv not array', () => withProc('x', [], () => parseArgs({ strict: false })));
show('argv args null', () => withProc(['node', 's', 'q'], [], () => parseArgs({ args: null, strict: false })));

const U = (name, ...a) => show('utils.' + name + ' ' + a.map((x) => (x && typeof x === 'object' ? JSON.stringify(Object.keys(x)) : str(x))).join(' '), () => utils[name](...a));
const opt = { foo: { short: 'f', type: 'string' }, bar: { short: 'b', type: 'boolean' } };
for (const arg of ['a', '-a', '-ab', '--foo', '--foo=bar', '--', '-', '', '---', '-fx', '-bf', '--=x', '--a=']) {
  for (const n of ['isLoneShortOption', 'isLoneLongOption', 'isLongOptionAndValue']) U(n, arg);
  for (const n of ['isShortOptionGroup', 'isShortOptionAndValue']) U(n, arg, opt);
}
for (const v of [undefined, null, '', '-', '-v', 'v', '--foo', 5]) { U('isOptionValue', v); U('isOptionLikeValue', v); }
for (const s of ['f', 'b', 'x']) U('findLongOptionForShort', s, opt);
U('findLongOptionForShort', 'f', null);
U('findLongOptionForShort', 'f', 1);
U('findLongOptionForShort', 'f', { a: 1 });
U('findLongOptionForShort', 'f', { a: null });
U('findLongOptionForShort', 'f', { a: { short: 'f' } });
U('isShortOptionAndValue', '-fx', null);
U('isLoneShortOption', null);
U('isLoneShortOption', undefined);
U('isLoneLongOption', null);
U('isLongOptionAndValue', undefined);
U('isShortOptionGroup', null, {});
U('isShortOptionGroup', '-ab', null);
U('isShortOptionGroup', '-ab', { a: { short: 'a', type: 'string' } });
U('useDefaultValueOption', 'a', { default: 1 }, {});
U('useDefaultValueOption', 'a', { default: 1 }, { a: 2 });
U('useDefaultValueOption', 'a', {}, {});
U('useDefaultValueOption', 'a', null, {});
U('useDefaultValueOption', 'a', { default: 1 }, null);
U('objectGetOwn', { a: 1 }, 'a');
U('objectGetOwn', { a: 1 }, 'b');
U('objectGetOwn', Object.create({ a: 1 }), 'a');
U('objectGetOwn', null, 'a');
U('objectGetOwn', undefined, 'a');
U('objectGetOwn', 'str', 'length');
U('objectGetOwn', 5, 'a');
U('objectGetOwn', { get a() { throw new Error('g'); } }, 'a');
U('optionsGetOwn', { a: { type: 'x' } }, 'a', 'type');
U('optionsGetOwn', { a: { type: 'x' } }, 'b', 'type');
U('optionsGetOwn', { a: null }, 'a', 'type');
U('optionsGetOwn', { a: 1 }, 'a', 'type');
U('optionsGetOwn', null, 'a', 'type');
U('optionsGetOwn', { get a() { throw new Error('g'); } }, 'a', 'type');

// review fixes
show('hole after terminator', () => parseArgs({ args: ['--', 'a', , 'b'], allowPositionals: true }));
show('hole in args', () => parseArgs({ args: ['--foo', , '--bar'], strict: false }));
const big = (n, s) => ({ length: n, toString() { return s; } });
show('bigint length group', () => parseArgs({ args: [big(3n, '--foo')], strict: false }));
show('bigint length short group', () => parseArgs({ args: [big(3n, '-ab')], strict: false }));
show('bigint length lone short', () => parseArgs({ args: [big(2n, '-a')], strict: false }));
show('bigint length 4n', () => parseArgs({ args: [big(4n, '-abc'), 'x'], options: { c: { type: 'string' } }, strict: false }));
show('isOptionLikeValue 2n', () => utils.isOptionLikeValue({ length: 2n }));
show('isOptionLikeValue 1n', () => utils.isOptionLikeValue({ length: 1n }));
show('isLoneLongOption 3n', () => utils.isLoneLongOption(big(3n, '--x')));
show('isLongOptionAndValue 3n', () => utils.isLongOptionAndValue(big(3n, '--x=1')));
show('isShortOptionGroup 3n', () => utils.isShortOptionGroup(big(3n, '-ab'), {}));
show('isShortOptionGroup 2n', () => utils.isShortOptionGroup(big(2n, '-a'), {}));
show('isShortOptionAndValue 3n', () => utils.isShortOptionAndValue(big(3n, '-ab'), {}));
show('bigint length minus', () => {
  const o = { a: { type: 'string', short: 'a' }, b: { type: 'boolean', short: 'b' } };
  let n = 0;
  const arg = { get length() { return n++ < 2 ? 3 : 3n; }, toString() { return '-ba'; } };
  return parseArgs({ args: [arg], options: o });
});
const logProxy = (log) => new Proxy([], {
  get(t, k, r) { log.push('get ' + String(k)); return Reflect.get(t, k, r); },
  set(t, k, v, r) { log.push('set ' + String(k)); return Reflect.set(t, k, v, r); },
  has(t, k) { log.push('has ' + String(k)); return Reflect.has(t, k); },
  deleteProperty(t, k) { log.push('del ' + String(k)); return Reflect.deleteProperty(t, k); },
  defineProperty(t, k, d) { log.push('def ' + String(k)); return Reflect.defineProperty(t, k, d); },
});
for (const argv of [['--foo', 'a'], ['-ab', 'x'], ['--', 'p', 'q'], ['-f', 'v', '--foo=1']]) {
  show('species log ' + argv.join(' '), () => {
    const log = [];
    const args = [...argv];
    args.constructor = { [Symbol.species]: function () { return logProxy(log); } };
    const r = parseArgs({ args, strict: false, options: { foo: { type: 'string', short: 'f' }, a: { type: 'boolean', short: 'a' } }, tokens: true });
    return { r, log: log.join(',') };
  });
}
show('raw toString count', () => {
  let n = 0;
  const raw = { length: 2, toString() { n++; return '-f'; } };
  const r = parseArgs({ args: [raw, '-x'], options: { foo: { type: 'string', short: 'f' } } });
  return { r, n };
});
for (let k = 1; k <= 12; k++) {
  show('raw toString throws at ' + k, () => {
    let n = 0;
    const raw = { length: 2, toString() { if (++n === k) throw new Error('t' + k); return '-f'; } };
    return parseArgs({ args: [raw, '-x'], options: { foo: { type: 'string', short: 'f' } } });
  });
  show('raw long toString throws at ' + k, () => {
    let n = 0;
    const raw = { length: 5, toString() { if (++n === k) throw new Error('t' + k); return '--foo'; } };
    return parseArgs({ args: [raw, '-x'], options: { foo: { type: 'string' } } });
  });
}
show('useDefaultValueOption symbol undefined', () => utils.useDefaultValueOption(Symbol('s'), { default: 1 }, undefined));
show('useDefaultValueOption object null', () => {
  let n = 0;
  const r = utils.useDefaultValueOption({ toString() { n++; return 'k'; } }, { default: 1 }, null);
  return { r, n };
});
show('useDefaultValueOption object null throw', () => utils.useDefaultValueOption({ toString() { return 'k'; } }, { default: 1 }, null));
show('useDefaultValueOption number undefined', () => utils.useDefaultValueOption(5, { default: 1 }, undefined));
show('useDefaultValueOption string undefined', () => utils.useDefaultValueOption('k', { default: 1 }, undefined));
for (let k = 1; k <= 3; k++) {
  show('short toString throws at ' + k, () => {
    let calls = 0;
    const cfg = { type: 'boolean', get short() { return ++calls === 1 ? 'f' : { toString() { throw new Error('s'); } }; } };
    return parseArgs({ args: ['--foo=1'], options: { foo: cfg } });
  });
}
show('long toString of short throws', () => {
  let calls = 0;
  const cfg = { type: 'boolean', get short() { return ++calls === 1 ? 'f' : { toString() { throw new Error('s'); } }; } };
  return parseArgs({ args: ['--foo=1'], options: { foo: cfg } });
});
show('length valueOf throws at group <', () => {
  let n = 0;
  const len = { valueOf() { if (++n === 2) throw new Error('v'); return 3; } };
  const arg = { get length() { return len; }, toString() { return '-ab'; } };
  return parseArgs({ args: [arg], strict: false });
});
show('length valueOf throws at group -', () => {
  const o = { a: { type: 'string', short: 'a' }, b: { type: 'boolean', short: 'b' } };
  let n = 0;
  const len = { valueOf() { if (++n >= 5) throw new Error('v'); return 3; } };
  const arg = { get length() { return len; }, toString() { return '-ba'; } };
  return parseArgs({ args: [arg], options: o, strict: false });
});
show('array prototype setters', () => {
  let sets = '';
  Object.defineProperty(Array.prototype, '0', { configurable: true, set() { sets += 's'; } });
  try {
    const r = parseArgs({ args: ['-ab', 'p'], options: { a: { type: 'boolean', short: 'a' }, b: { type: 'boolean', short: 'b' } }, allowPositionals: true, tokens: true });
    return { r, sets };
  } finally {
    delete Array.prototype[0];
  }
});
