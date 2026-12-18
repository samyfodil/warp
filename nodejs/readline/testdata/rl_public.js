// readline and readline/promises, the public modules over internal/readline/interface: their
// exports and shapes, the legacy Interface (called without new, the callback completer, the dumb
// terminal, the underscore aliases and the accessors that redirect the internal symbols to them),
// question with and without a signal, promisified and in readline/promises, and the frames of
// what they throw.
'use strict';
process.env.TERM = 'xterm';
const readline = require('readline');
const rlp = require('readline/promises');
const util = require('util');
const EventEmitter = require('events');
const internal = globalThis.rlInternals ?? {
  iface: require('internal/readline/interface'),
  callbacks: require('internal/readline/callbacks'),
  keypress: require('internal/readline/emitKeypressEvents'),
  promises: require('internal/readline/promises'),
};
const { iface, callbacks } = internal;

const keyName = (k) => (typeof k === 'symbol' ? `[${k.description}]` : k);
const desc = (o, k) => {
  const d = Object.getOwnPropertyDescriptor(o, k);
  if (!d) return 'none';
  const flags = `${d.enumerable ? 'e' : '-'}${d.configurable ? 'c' : '-'}${'value' in d ? (d.writable ? 'w' : '-') : ''}`;
  if ('value' in d) {
    const v = d.value;
    if (typeof v === 'function') return `fn ${JSON.stringify(v.name)}/${v.length} ${flags}${'prototype' in v ? ' proto' : ''}`;
    return `${typeof v} ${flags}`;
  }
  return `accessor get=${d.get && JSON.stringify(d.get.name)}/${d.get && d.get.length} set=${d.set && JSON.stringify(d.set.name)}/${d.set && d.set.length} ${flags}`;
};
const frames = (e) => {
  const out = [];
  for (const l of String(e && e.stack).split('\n').map((s) => s.trim()).filter((s) => s.startsWith('at '))) {
    if (l.includes('node:internal/modules/')) break;
    if (l.includes('rl_public.js')) {
      if (out.length) break;
      continue;
    }
    out.push(l.slice(3));
  }
  return out.join(' | ');
};
const show = (label, f) => {
  try {
    const v = f();
    print(label, 'ok', typeof v);
  } catch (e) {
    print(label, e && e.name, e && e.code, JSON.stringify(e && e.message), frames(e));
  }
};

class In extends EventEmitter {
  pause() { return this; }
  resume() { return this; }
}
class Out extends EventEmitter {
  constructor() {
    super();
    this.columns = 80;
    this.out = [];
  }
  write(s) {
    this.out.push(s);
    return true;
  }
  take() {
    const s = JSON.stringify(this.out.join(''));
    this.out = [];
    return s;
  }
}
const term = (opts) => {
  const input = new In();
  const output = new Out();
  const rl = readline.createInterface({ input, output, terminal: true, ...opts });
  return { input, output, rl };
};
const plain = (opts) => {
  const input = new In();
  const output = new Out();
  const rl = readline.createInterface({ input, output, terminal: false, ...opts });
  return { input, output, rl };
};

// shapes
print('readline exports', Object.keys(readline).join());
print('same helpers', readline.cursorTo === callbacks.cursorTo, readline.moveCursor === callbacks.moveCursor,
  readline.clearLine === callbacks.clearLine, readline.clearScreenDown === callbacks.clearScreenDown,
  readline.emitKeypressEvents === internal.keypress, readline.promises === rlp);
const { Interface } = readline;
print('Interface', typeof Interface, Interface.name, Interface.length, Reflect.ownKeys(Interface).map(keyName).join(),
  desc(Interface, 'prototype'), Object.getPrototypeOf(Interface) === iface.Interface,
  Object.getPrototypeOf(Interface.prototype) === iface.Interface.prototype);
for (const k of Reflect.ownKeys(Interface.prototype)) print('proto', keyName(k), desc(Interface.prototype, k));
const q = Interface.prototype.question;
print('question custom', Reflect.ownKeys(q).map(keyName).join(), desc(q, util.promisify.custom));
for (const k of ['_setRawMode', '_onLine', '_writeToOutput', '_addHistory', '_refreshLine', '_normalWrite',
  '_insertString', '_wordLeft', '_wordRight', '_deleteLeft', '_deleteRight', '_deleteWordLeft', '_deleteWordRight',
  '_deleteLineLeft', '_deleteLineRight', '_line', '_historyNext', '_historyPrev', '_getDisplayPos', '_moveCursor',
  '_ttyWrite']) {
  const sym = Object.getOwnPropertySymbols(iface.Interface.prototype).find((s) => s.description === k);
  print('alias', k, Interface.prototype[k] === iface.Interface.prototype[sym]);
}
print('alias _getCursorPos', Interface.prototype._getCursorPos === iface.Interface.prototype.getCursorPos);
print('promises exports', Object.keys(rlp).join(), rlp.Readline === internal.promises.Readline);
const PI = rlp.Interface;
print('promises Interface', typeof PI, PI.name, PI.length, Reflect.ownKeys(PI).map(keyName).join(), desc(PI, 'prototype'),
  Object.getPrototypeOf(PI) === iface.Interface);
for (const k of Reflect.ownKeys(PI.prototype)) print('promises proto', keyName(k), desc(PI.prototype, k));
print('createInterface', readline.createInterface.name, readline.createInterface.length, rlp.createInterface.name,
  rlp.createInterface.length);

// construction
{
  const input = new In();
  const rl = Interface({ input, terminal: false });
  print('called', rl instanceof Interface, rl.terminal, Object.getPrototypeOf(rl) === Interface.prototype);
  const rl2 = Interface(input);
  print('called positional', rl2 instanceof Interface, rl2.input === input);
  rl.close();
  rl2.close();
}
{
  const one = (v) => [['ab'], v];
  const two = (v, cb) => cb(null, [['ab'], v]);
  const a = plain({ completer: one }).rl;
  print('completer 1', a.completer === one, a.completer.name, a.completer.length);
  const b = plain({ completer: two }).rl;
  print('completer 2', b.completer === two);
  const c = new Interface(new In(), new Out(), one, false);
  print('completer positional', c.completer === one, c.completer.name, c.completer.length);
  const opts = { input: new In(), completer: one, terminal: false };
  const d = new Interface(opts);
  print('completer options replaced', opts.completer === one, opts.completer.name, opts.completer.length, d.completer === opts.completer);
  a.close(); b.close(); c.close(); d.close();
}
show('new Interface historySize', () => new Interface({ input: new In(), historySize: -1 }));
show('Interface() historySize', () => Interface({ input: new In(), historySize: -1 }));
show('createInterface historySize', () => readline.createInterface({ input: new In(), historySize: -1 }));
show('promises historySize', () => rlp.createInterface({ input: new In(), historySize: -1 }));
show('Interface no input', () => readline.createInterface());

// accessors
{
  const { rl } = plain({ prompt: '$ ' });
  print('_prompt', JSON.stringify(rl._prompt));
  rl._prompt = '# ';
  print('_prompt set', JSON.stringify(rl.getPrompt()));
  print('_decoder', rl._decoder && rl._decoder.constructor.name);
  const dec = rl._decoder;
  rl._decoder = null;
  print('_decoder set', rl._decoder);
  rl._decoder = dec;
  print('_line_buffer', rl._line_buffer);
  rl.input.emit('data', 'part');
  print('_line_buffer after', JSON.stringify(rl._line_buffer));
  rl._line_buffer = 'x';
  print('_sawReturnAt', rl._sawReturnAt, '_sawKeyPress', rl._sawKeyPress, '_previousKey', rl._previousKey,
    '_oldPrompt', rl._oldPrompt, '_questionCallback', rl._questionCallback);
  rl._sawKeyPress = true;
  rl._oldPrompt = 'o';
  rl._questionCallback = null;
  print('own after sets', Object.keys(rl).filter((k) => k.startsWith('_') && k !== '_events' && k !== '_eventsCount' && k !== '_maxListeners').join() || 'none');
  rl.close();
}

// the symbol accessors call the underscore methods, which can be replaced
{
  const { rl, input, output } = term();
  output.take();
  const calls = [];
  rl._refreshLine = function() { calls.push('refresh'); };
  rl._insertString = function(c) { calls.push(`insert ${c}`); };
  rl._writeToOutput = function(s) { calls.push(`write ${JSON.stringify(s)}`); };
  input.emit('keypress', 'a', { sequence: 'a', name: 'a' });
  rl.line = 'abc';
  rl.cursor = 3;
  input.emit('keypress', '\x7f', { sequence: '\x7f', name: 'backspace' });
  print('replaced', calls.join(', '), JSON.stringify(rl.line));
  rl._ttyWrite = function(s, key) { calls.length = 0; calls.push(`tty ${s} ${key && key.name}`); };
  input.emit('keypress', 'b', { sequence: 'b', name: 'b' });
  print('replaced tty', calls.join(', '));
  rl.close();
}

// the legacy _tabComplete takes a callback completer
{
  const { rl, input, output } = term({ completer: (line, cb) => cb(null, [['alpha', 'alpine'], line]) });
  input.emit('keypress', 'a', { sequence: 'a', name: 'a' });
  input.emit('keypress', '\t', { sequence: '\t', name: 'tab' });
  print('tab legacy', JSON.stringify(rl.line), rl.cursor);
  input.emit('keypress', '\t', { sequence: '\t', name: 'tab' });
  print('tab legacy list', output.take().includes('alpha'));
  rl.close();
}
{
  const { rl, input, output } = term({ completer: (line, cb) => cb(new Error('nope')) });
  input.emit('keypress', 'a', { sequence: 'a', name: 'a' });
  output.take();
  input.emit('keypress', '\t', { sequence: '\t', name: 'tab' });
  print('tab legacy error', JSON.stringify(output.out.join('').split('\n')[0]));
  output.out = [];
  rl.close();
}
{
  const { rl, input } = term({ completer: (line) => [['xyz'], line] });
  input.emit('keypress', 'x', { sequence: 'x', name: 'x' });
  input.emit('keypress', '\t', { sequence: '\t', name: 'tab' });
  print('tab sync completer', JSON.stringify(rl.line));
  rl.close();
}
{
  const { rl } = term({ completer: (line, cb) => cb(null, [['q'], line]) });
  const paused = [];
  rl.on('pause', () => paused.push('pause'));
  rl.on('resume', () => paused.push('resume'));
  rl._tabComplete(true);
  print('_tabComplete direct', paused.join(), JSON.stringify(rl.line));
  rl.close();
}

// the dumb terminal
{
  process.env.TERM = 'dumb';
  const { rl, input, output } = term();
  process.env.TERM = 'xterm';
  print('dumb own _ttyWrite', desc(rl, '_ttyWrite'), rl._ttyWrite.name);
  const lines = [];
  rl.on('line', (l) => lines.push(l));
  output.take();
  input.emit('keypress', 'h', { sequence: 'h', name: 'h' });
  rl.write('ey');
  print('dumb typed', JSON.stringify(rl.line), rl.cursor, output.take());
  input.emit('keypress', '\x1b', { sequence: '\x1b', name: 'escape' });
  input.emit('keypress', '\x7f', { sequence: '\x7f', name: 'backspace' });
  print('dumb ignored', JSON.stringify(rl.line), output.take());
  input.emit('keypress', '\r', { sequence: '\r', name: 'return' });
  input.emit('keypress', '\n', { sequence: '\n', name: 'enter' });
  print('dumb return enter', JSON.stringify(lines), JSON.stringify(rl.line), output.take());
  input.emit('keypress', '\n', { sequence: '\n', name: 'enter' });
  print('dumb enter', JSON.stringify(lines));
  let sig = 0;
  rl.on('SIGINT', () => sig++);
  input.emit('keypress', '\x03', { sequence: '\x03', name: 'c', ctrl: true });
  print('dumb ctrl+c', sig, rl.closed);
  rl._ttyWrite(undefined, undefined);
  rl._ttyWrite('zz');
  print('dumb no key', JSON.stringify(rl.line));
  input.emit('keypress', '\x04', { sequence: '\x04', name: 'd', ctrl: true });
  print('dumb ctrl+d', rl.closed);
}
{
  process.env.TERM = 'dumb';
  const { rl, input } = term();
  process.env.TERM = 'xterm';
  input.emit('keypress', '\x03', { sequence: '\x03', name: 'c', ctrl: true });
  print('dumb ctrl+c close', rl.closed);
}
{
  process.env.TERM = 'dumb';
  const { rl } = plain();
  process.env.TERM = 'xterm';
  print('dumb plain own _ttyWrite', desc(rl, '_ttyWrite'));
  rl.close();
}
show('dumb no line', () => {
  process.env.TERM = 'dumb';
  const { rl } = term();
  process.env.TERM = 'xterm';
  rl.line = undefined;
  rl._ttyWrite(Symbol('s'));
  rl.cursor = 1n;
  rl._ttyWrite('q');
});
show('dumb symbol line', () => {
  process.env.TERM = 'dumb';
  const { rl } = term();
  process.env.TERM = 'xterm';
  rl.line = Symbol('l');
  rl._ttyWrite('q');
});

const tick = () => new Promise((r) => setImmediate(r));

(async () => {
  // question
  {
    const { rl, input, output } = plain();
    output.take();
    rl.question('one? ', (a) => print('answer one', JSON.stringify(a)));
    print('asked', output.take());
    input.emit('data', 'first\n');
    rl.question('two? ', null, (a) => print('answer two', JSON.stringify(a)));
    input.emit('data', 'second\n');
    rl.question('three? ', 'opts');
    print('no callback', output.take(), rl._questionCallback);
    const ac = new AbortController();
    rl.question('four? ', { signal: ac.signal }, (a) => print('answer four', a));
    print('with signal', output.take(), typeof rl._questionCallback);
    ac.abort();
    print('aborted', rl._questionCallback, output.take());
    rl.question('five? ', { signal: AbortSignal.abort() }, () => print('never'));
    print('pre-aborted', output.take(), rl._questionCallback);
    const ac2 = new AbortController();
    rl.question('six? ', { signal: ac2.signal });
    print('signal no callback', output.take(), typeof rl._questionCallback);
    ac2.abort();
    const ac3 = new AbortController();
    rl.question('seven? ', { signal: ac3.signal }, (a) => { print('answer seven', a); return 'r'; });
    input.emit('data', 'ans\n');
    ac3.abort();
    print('after answer abort', output.take());
    show('question bad signal', () => rl.question('x? ', { signal: 'nope' }, () => {}));
    show('question on closed', () => { rl.close(); rl.question('y? ', () => {}); });
  }

  // promisified question
  {
    const { rl, input } = plain();
    const ask = util.promisify(rl.question).bind(rl);
    const p = ask('p? ');
    input.emit('data', 'yes\n');
    print('promisified', await p);
    const p2 = rl.question[util.promisify.custom].call(rl, 'p2? ', null);
    input.emit('data', 'two\n');
    print('custom null options', await p2);
    try {
      await rl.question[util.promisify.custom].call(rl, 'p3? ', { signal: AbortSignal.abort('why') });
    } catch (e) {
      print('custom pre-aborted', e.name, e.code, e.message, e.cause);
    }
    const ac = new AbortController();
    const p4 = ask('p4? ', { signal: ac.signal });
    ac.abort('later');
    try {
      await p4;
    } catch (e) {
      print('custom aborted', e.name, e.cause, typeof rl._questionCallback);
    }
    input.emit('data', 'late\n');
    await tick();
    try {
      await ask('p5? ', { signal: 5 });
    } catch (e) {
      print('custom bad signal', e.name, e.code, frames(e));
    }
    rl.close();
    try {
      await ask('p6? ');
    } catch (e) {
      print('custom closed', e.code, frames(e));
    }
  }

  // readline/promises
  {
    const input = new In();
    const output = new Out();
    const rl = rlp.createInterface({ input, output, terminal: false });
    print('promises instance', rl instanceof rlp.Interface, rl instanceof readline.Interface, rl instanceof iface.Interface);
    const p = rl.question('pq? ');
    print('promises asked', output.take());
    input.emit('data', 'pa\n');
    print('promises answer', await p);
    try {
      await rl.question('x? ', { signal: AbortSignal.abort('pre') });
    } catch (e) {
      print('promises pre-aborted', e.name, e.code, e.cause, frames(e));
    }
    const ac = new AbortController();
    const p2 = rl.question('y? ', { signal: ac.signal });
    ac.abort('mid');
    try {
      await p2;
    } catch (e) {
      print('promises aborted', e.name, e.cause, rl._questionCallback, output.take());
    }
    try {
      await rl.question('z? ', { signal: {} });
    } catch (e) {
      print('promises bad signal', e.name, e.code, frames(e));
    }
    const p3 = rl.question('n? ', null);
    input.emit('data', 'nn\n');
    print('promises null options', await p3);
    const ac2 = new AbortController();
    const p4 = rl.question('m? ', { signal: ac2.signal });
    input.emit('data', 'mm\n');
    print('promises answered then abort', await p4);
    ac2.abort();
    rl.close();
    try {
      await rl.question('closed? ');
    } catch (e) {
      print('promises closed', e.code, frames(e));
    }
  }
  {
    const input = new In();
    const output = new Out();
    output.isTTY = true;
    const rl = new rlp.Interface({ input, output, terminal: true });
    const p = rl.question('t? ');
    input.emit('keypress', '\x03', { sequence: '\x03', name: 'c', ctrl: true });
    try {
      await p;
    } catch (e) {
      print('promises ctrl+c', e.name, e.message, rl.closed);
    }
  }
  {
    const input = new In();
    const rl = new rlp.Interface(input);
    print('promises positional', rl.input === input, rl.terminal);
    rl.close();
  }

  // abort listeners are arrows: their frames show the signal that calls them
  {
    const seen = [];
    const h = (e) => seen.push(frames(e).split(' | ')[0]);
    process.on('uncaughtException', h);
    const kQuestionCancel = Object.getOwnPropertySymbols(iface.Interface.prototype)
      .find((s) => s.description === 'kQuestionCancel');
    const ac = new AbortController();
    const { rl } = plain({ signal: ac.signal });
    rl.close = function close() { throw new Error('close'); };
    ac.abort();
    const q = plain().rl;
    const ac2 = new AbortController();
    q.question('x? ', { signal: ac2.signal }, () => {});
    q[kQuestionCancel] = function cancel() { throw new Error('cancel'); };
    ac2.abort();
    const p = rlp.createInterface({ input: new In(), output: new Out(), terminal: false });
    const ac3 = new AbortController();
    p.question('y? ', { signal: ac3.signal }).catch(() => {});
    p[kQuestionCancel] = function cancel() { throw new Error('pcancel'); };
    ac3.abort();
    await tick();
    await tick();
    process.off('uncaughtException', h);
    print('abort listeners', seen.join(' / '));
  }
  print('done');
})();
