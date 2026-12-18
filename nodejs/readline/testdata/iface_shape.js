// internal/readline/interface's shapes: what it exports, InterfaceConstructor and the Interface
// class, the prototype's methods and accessor, and the own properties an instance gets, in order,
// for a terminal and for plain streams.
'use strict';
const iface = globalThis.rlIface ?? require('internal/readline/interface');
const EventEmitter = require('events');
const { PassThrough } = require('stream');

const keyName = (k) => (typeof k === 'symbol' ? `[${k.description}]` : k);
const desc = (o, k) => {
  const d = Object.getOwnPropertyDescriptor(o, k);
  if (!d) return 'none';
  const flags = `${d.enumerable ? 'e' : '-'}${d.configurable ? 'c' : '-'}${'value' in d ? (d.writable ? 'w' : '-') : ''}`;
  if ('value' in d) {
    const v = d.value;
    if (typeof v === 'function') {
      return `fn ${JSON.stringify(v.name)}/${v.length} ${flags}${'prototype' in v ? ' proto' : ''}${v.prototype && Object.getOwnPropertyNames(v.prototype).join() !== 'constructor' ? ' ' + Object.getOwnPropertyNames(v.prototype) : ''}`;
    }
    return `${typeof v} ${flags}`;
  }
  return `accessor get=${d.get && JSON.stringify(d.get.name)}/${d.get && d.get.length} set=${d.set && d.set.name} ${flags}`;
};
const value = (v) => {
  if (typeof v === 'string') return JSON.stringify(v);
  if (typeof v === 'symbol') return v.toString();
  if (typeof v === 'function') return `fn ${v.name}`;
  if (Array.isArray(v)) return `[${v.map(value)}]`;
  if (v && typeof v === 'object') return v.constructor ? `${v.constructor.name}{}` : 'object';
  return String(v);
};

print('exports', Object.keys(iface).join());
for (const [k, v] of Object.entries(iface)) {
  if (typeof v === 'symbol') print('symbol', k, v.description, Symbol.keyFor(v));
}
const { Interface, InterfaceConstructor } = iface;
for (const [name, f] of [['Interface', Interface], ['InterfaceConstructor', InterfaceConstructor]]) {
  print(name, typeof f, f.name, f.length, Reflect.ownKeys(f).map(keyName).join(), desc(f, 'prototype'));
  print(name, 'proto is', Object.getPrototypeOf(f) === EventEmitter ? 'EventEmitter' : Object.getPrototypeOf(f) === InterfaceConstructor ? 'InterfaceConstructor' : Object.getPrototypeOf(f).name);
  const p = f.prototype;
  print(name, 'prototype proto', Object.getPrototypeOf(p) === EventEmitter.prototype ? 'EventEmitter.prototype' : Object.getPrototypeOf(p) === InterfaceConstructor.prototype ? 'InterfaceConstructor.prototype' : 'other');
  for (const k of Reflect.ownKeys(p)) print(' ', keyName(k), desc(p, k));
}
print('dispose is close', Interface.prototype[Symbol.dispose] === Interface.prototype.close);
print('inspect', require('util').inspect(Interface), require('util').inspect(InterfaceConstructor));
print('class string starts', String(Interface).slice(0, 15));

const tryIt = (label, f) => {
  try {
    const v = f();
    print(label, 'ok', value(v));
  } catch (e) {
    print(label, e.name, e.code, JSON.stringify(e.message));
  }
};
tryIt('Interface()', () => Interface(new PassThrough()));
tryIt('InterfaceConstructor()', () => InterfaceConstructor(new PassThrough()));
tryIt('InterfaceConstructor.call({})', () => {
  const o = {};
  InterfaceConstructor.call(o, { input: new PassThrough(), output: null });
  return Reflect.ownKeys(o).map(keyName).join();
});
tryIt('new InterfaceConstructor', () => {
  const o = new InterfaceConstructor(new PassThrough());
  return `${Object.getPrototypeOf(o) === InterfaceConstructor.prototype} ${o instanceof EventEmitter} ${typeof o.close}`;
});

const own = (rl) => {
  for (const k of Reflect.ownKeys(rl)) print(' ', keyName(k), value(rl[k]), desc(rl, k));
};
const plain = new Interface({ input: new PassThrough(), output: new PassThrough(), prompt: 'p> ' });
print('plain instance', Object.getPrototypeOf(plain) === Interface.prototype, plain.constructor === Interface);
own(plain);
const out = new PassThrough();
out.isTTY = true;
out.columns = 40;
const tty = new Interface(new PassThrough(), out, undefined, undefined);
print('tty instance', tty.terminal, tty.columns);
own(tty);
const signal = new AbortController().signal;
const withAll = new Interface({
  input: new PassThrough(),
  output: null,
  completer: (l) => [[], l],
  terminal: true,
  history: ['a', 'b'],
  historySize: 5,
  removeHistoryDuplicates: 1,
  prompt: '$ ',
  crlfDelay: 50,
  escapeCodeTimeout: 20,
  tabSize: 4,
  signal,
});
print('all options', withAll.crlfDelay, withAll.escapeCodeTimeout, withAll.tabSize, withAll.removeHistoryDuplicates, withAll.historySize, withAll.getPrompt(), withAll.columns, withAll.cursor, withAll.historyIndex);
own(withAll);
print('crlfDelay', ...[0, 1, 99, 100, 101, Infinity, -5, '200', null].map((d) => new Interface({ input: new PassThrough(), crlfDelay: d }).crlfDelay));
print('terminal from isTTY', ...[{ isTTY: 1 }, { isTTY: 0 }, {}, null].map((o) => {
  const w = new PassThrough();
  if (o) Object.assign(w, o);
  return new Interface({ input: new PassThrough(), output: o === null ? null : w }).terminal;
}));
for (const rl of [plain, tty, withAll]) rl.close();
