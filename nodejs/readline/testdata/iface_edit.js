// internal/readline/interface's Interface as a terminal line editor and over plain streams: each
// key's edit of line and cursor and the escapes it writes, the kill ring, undo and redo, history and
// its substring search, tab completion, question, prompt, pause / resume / close, the keypress and
// data listeners, the signal, and the line splitting of chunks.
'use strict';
process.env.TERM = 'xterm';
const iface = globalThis.rlIface ?? require('internal/readline/interface');
const { Interface } = iface;
const EventEmitter = require('events');
const { getEventListeners } = require('events');

class In extends EventEmitter {
  constructor() {
    super();
    this.log = [];
    this.isRaw = false;
  }
  pause() { this.log.push('pause'); return this; }
  resume() { this.log.push('resume'); return this; }
  setRawMode(m) { this.log.push(`raw ${m}`); this.isRaw = m; return this; }
  take() { const s = this.log.join(','); this.log.length = 0; return s; }
}
class Out extends EventEmitter {
  constructor(cols) {
    super();
    this.columns = cols;
    this.isTTY = true;
    this.out = [];
  }
  write(s) { this.out.push(s); return true; }
  take() { const s = this.out.join(''); this.out.length = 0; return JSON.stringify(s); }
}
const tick = () => new Promise((resolve) => setImmediate(resolve));
const names = (em, ev) => em.listeners(ev).map((f) => f.name || '<anon>').join('+');

function term(opts = {}) {
  const input = new In();
  const output = new Out(opts.cols ?? 80);
  const rl = new Interface({ input, output, terminal: true, prompt: '> ', ...opts.extra });
  const events = [];
  for (const ev of ['line', 'history', 'pause', 'resume', 'close', 'SIGCONT']) {
    rl.on(ev, (v) => events.push(ev === 'history' ? `history[${v}]` : v === undefined ? ev : `${ev}=${JSON.stringify(v)}`));
  }
  const st = (label) => {
    print(label, JSON.stringify(rl.line), rl.cursor, output.take(), events.join(' '));
    events.length = 0;
  };
  const key = (label, s, k) => {
    rl.write(s, k);
    st(label);
  };
  return { rl, input, output, st, key, events };
}

(async () => {
  {
    const { rl, input, output, st, key } = term();
    print('listeners in', names(input, 'error'), names(input, 'data'), names(input, 'keypress'), names(input, 'end'), names(input, 'newListener'));
    print('listeners out', names(output, 'resize'), 'raw', input.take(), rl.isRaw, rl.paused, rl.closed);
    rl.prompt();
    st('prompt');
    key('type', 'hello');
    key('ctrl a', null, { ctrl: true, name: 'a' });
    key('insert X', 'X');
    key('ctrl e', null, { ctrl: true, name: 'e' });
    key('ctrl b', null, { ctrl: true, name: 'b' });
    key('ctrl f', null, { ctrl: true, name: 'f' });
    key('left', undefined, { name: 'left' });
    key('right', undefined, { name: 'right' });
    key('home', undefined, { name: 'home' });
    key('end', undefined, { name: 'end' });
    key('backspace', undefined, { name: 'backspace' });
    key('ctrl h', undefined, { ctrl: true, name: 'h' });
    key('home', undefined, { name: 'home' });
    key('delete', undefined, { name: 'delete' });
    key('ctrl d', undefined, { ctrl: true, name: 'd' });
    key('end', undefined, { name: 'end' });
    key('ctrl d at end', undefined, { ctrl: true, name: 'd' });
    key('ctrl u', undefined, { ctrl: true, name: 'u' });
    key('words', 'foo bar.baz  qux');
    key('meta b', undefined, { meta: true, name: 'b' });
    key('meta b', undefined, { meta: true, name: 'b' });
    key('ctrl left', undefined, { ctrl: true, name: 'left' });
    key('meta f', undefined, { meta: true, name: 'f' });
    key('ctrl right', undefined, { ctrl: true, name: 'right' });
    key('ctrl w', undefined, { ctrl: true, name: 'w' });
    key('meta backspace', undefined, { meta: true, name: 'backspace' });
    key('ctrl backspace', undefined, { ctrl: true, name: 'backspace' });
    key('home', undefined, { name: 'home' });
    key('ctrl delete', undefined, { ctrl: true, name: 'delete' });
    key('meta d', undefined, { meta: true, name: 'd' });
    key('meta delete', undefined, { meta: true, name: 'delete' });
    key('undo', undefined, { sequence: '\x1f' });
    key('undo', undefined, { sequence: '\x1f' });
    key('redo', undefined, { sequence: '\x1e' });
    key('redo', undefined, { sequence: '\x1e' });
    key('redo none', undefined, { sequence: '\x1e' });
    key('ctrl u', undefined, { ctrl: true, name: 'u' });
    key('kill words', 'one two three');
    key('ctrl a', null, { ctrl: true, name: 'a' });
    key('meta f', undefined, { meta: true, name: 'f' });
    key('ctrl k', undefined, { ctrl: true, name: 'k' });
    key('ctrl u', undefined, { ctrl: true, name: 'u' });
    key('ctrl y', undefined, { ctrl: true, name: 'y' });
    key('meta y', undefined, { meta: true, name: 'y' });
    key('meta y', undefined, { meta: true, name: 'y' });
    key('meta y', undefined, { meta: true, name: 'y' });
    key('x', 'x');
    key('meta y after x', undefined, { meta: true, name: 'y' });
    key('ctrl shift backspace', undefined, { ctrl: true, shift: true, name: 'backspace' });
    key('ctrl shift delete', undefined, { ctrl: true, shift: true, name: 'delete' });
    key('escape', 'zz', { name: 'escape' });
    key('ctrl l', undefined, { ctrl: true, name: 'l' });
    key('ctrl unknown', 'q', { ctrl: true, name: 'q' });
    key('meta unknown', 'q', { meta: true, name: 'q' });
    rl.close();
    st('closed');
    print('after close', input.take(), rl.closed, rl.paused, names(input, 'keypress'), names(input, 'end'), names(input, 'error'), names(output, 'resize'));
    rl.close();
    st('closed twice');
  }

  {
    const { rl, st, key } = term({ extra: { history: ['seen', 'abc', 'abd', 'x'], historySize: 4, removeHistoryDuplicates: true, crlfDelay: Infinity } });
    key('type', 'abd');
    key('return', '\r', { name: 'return' });
    print('history', rl.history.join('|'), rl.historyIndex);
    key('enter ignored', '\n', { name: 'enter' });
    key('type', 'new');
    rl[iface.kSawReturnAt] = 0;
    key('enter', '\n', { name: 'enter' });
    print('history', rl.history.join('|'), rl.historyIndex);
    key('blank', '   ', {});
    key('return', '\r', { name: 'return' });
    print('history', rl.history.join('|'));
    key('ab', 'ab');
    key('up', undefined, { name: 'up' });
    key('up', undefined, { name: 'up' });
    key('up', undefined, { name: 'up' });
    key('down', undefined, { name: 'down' });
    key('down', undefined, { name: 'down' });
    key('down', undefined, { name: 'down' });
    key('ctrl p', undefined, { ctrl: true, name: 'p' });
    key('ctrl p', undefined, { ctrl: true, name: 'p' });
    key('ctrl n', undefined, { ctrl: true, name: 'n' });
    key('shift up', undefined, { name: 'up', shift: true });
    key('multi', 'one\ntwo\r\nthree');
    print('history', rl.history.join('|'));
    rl.on('history', (h) => h.shift());
    key('secret', 'pw\r');
    print('history', rl.history.join('|'));
    rl.historySize = 0;
    key('no history', 'zz\r');
    print('history', rl.history.join('|'));
    rl.close();
  }

  {
    const calls = [];
    const completer = (line) => {
      calls.push(line);
      if (line === 'boom') throw 'boom';
      if (line === 'rej') return Promise.reject(new RangeError('rej', { cause: 'c' }).message);
      if (line === 'none') return [[], line];
      if (line === 'grp') return [['ga', 'gb', '', 'gc'], 'g'];
      if (line.startsWith('p')) return Promise.resolve([['pear', 'peach', 'plum'].filter((c) => c.startsWith(line)), line]);
      return [['apple', 'apricot', 'avocado', 'banana'].filter((c) => c.startsWith(line)), line];
    };
    const { rl, input, st, key } = term({ cols: 30, extra: { completer } });
    const tab = async (label) => {
      rl.write(undefined, { name: 'tab' });
      print(label, 'paused', rl.paused, input.take());
      await tick();
      st(label);
    };
    rl.write('a');
    await tab('tab a');
    await tab('tab a again');
    key('p', 'p');
    await tab('tab ap');
    key('clear', undefined, { ctrl: true, name: 'u' });
    rl.write('pe');
    await tab('tab pe');
    await tab('tab pe again');
    key('clear', undefined, { ctrl: true, name: 'u' });
    rl.write('ban');
    await tab('tab ban');
    key('clear', undefined, { ctrl: true, name: 'u' });
    rl.write('boom');
    await tab('tab boom');
    key('clear', undefined, { ctrl: true, name: 'u' });
    rl.write('rej');
    await tab('tab rej');
    key('clear', undefined, { ctrl: true, name: 'u' });
    rl.write('none');
    await tab('tab none');
    key('clear', undefined, { ctrl: true, name: 'u' });
    rl.write('grp');
    await tab('tab grp');
    await tab('tab grp again');
    rl.isCompletionEnabled = false;
    key('tab disabled', '\t', { name: 'tab' });
    print('completer saw', calls.join('|'));
    const { kTabCompleter } = iface;
    rl[kTabCompleter](true, [['x1', 'x2', 'xyz'], 'x']);
    st('kTabCompleter direct');
    rl[kTabCompleter](false, { 0: ['q'], 1: '' });
    st('kTabCompleter object');
    rl.close();
  }

  {
    const { rl, input, st, key } = term();
    rl.on('SIGINT', () => print('SIGINT'));
    rl.on('SIGTSTP', () => print('SIGTSTP'));
    key('ctrl c listener', undefined, { ctrl: true, name: 'c' });
    if (process.platform !== 'win32') key('ctrl z listener', undefined, { ctrl: true, name: 'z' });
    rl.removeAllListeners('SIGINT');
    const { kQuestionReject } = iface;
    rl[kQuestionReject] = (e) => print('rejected', e.name, e.code, e.message);
    key('ctrl c', undefined, { ctrl: true, name: 'c' });
    print('closed', rl.closed, input.take());
    const t2 = term();
    t2.rl[kQuestionReject] = (e) => print('rejected', e.name, e.code, e.message);
    t2.key('ctrl d empty', undefined, { ctrl: true, name: 'd' });
    print('closed', t2.rl.closed);
  }

  {
    const { rl, st, key, output } = term({ cols: 10 });
    rl.setPrompt('>>> ');
    print('prompt', rl.getPrompt(), rl.columns);
    key('wide', '\u65e5\u672c\u8a9eabc');
    print('pos', JSON.stringify(rl.getCursorPos()), rl.prevRows);
    key('emoji', '\u{1F600}\u{1F600}');
    print('pos', JSON.stringify(rl.getCursorPos()), rl.prevRows);
    key('left over emoji', undefined, { name: 'left' });
    key('backspace emoji', undefined, { name: 'backspace' });
    key('ctrl a', undefined, { ctrl: true, name: 'a' });
    key('delete wide', undefined, { name: 'delete' });
    rl.setPrompt('a\tb\n\x1b[31mc> ');
    rl.prompt();
    st('prompt with tab, newline, color');
    print('pos', JSON.stringify(rl.getCursorPos()), rl.prevRows);
    rl.prompt(true);
    st('prompt preserve');
    output.columns = 0;
    print('columns 0', rl.columns, JSON.stringify(rl.getCursorPos()));
    output.emit('resize');
    st('resize');
    const { kGetDisplayPos } = iface;
    for (const s of ['', 'abc', '\t', 'a\tb', '\n', 'ab\ncd', '\u65e5', '\u0301e', 'x'.repeat(25), '\x1b[2Jz']) {
      output.columns = 10;
      print('displayPos', JSON.stringify(s), JSON.stringify(rl[kGetDisplayPos](s)));
    }
    rl.tabSize = 3;
    print('tabSize 3', JSON.stringify(rl[kGetDisplayPos]('a\tb\tc')));
    rl.close();
  }

  {
    const { rl, st, key, events } = term();
    const { kQuestion, kQuestionCancel, kOnLine } = iface;
    rl[kQuestion]('name? ', (a) => print('answer', JSON.stringify(a), rl.getPrompt()));
    st('question');
    rl[kQuestion]('again? ', (a) => print('never', a));
    st('question pending');
    key('answer', 'Ada\r', {});
    rl[kQuestion]('cancel? ', (a) => print('never', a));
    key('typed', 'zz');
    rl[kQuestionCancel]();
    st('cancelled');
    rl[kOnLine]('direct');
    st('kOnLine');
    rl.pause();
    print('paused', rl.paused, rl.pause(), rl.resume() === rl, rl.resume());
    st('pause resume');
    rl.pause();
    key('write resumes', 'q');
    rl.pause();
    rl.prompt();
    st('prompt resumes');
    process.env.TERM = 'dumb';
    rl.prompt();
    st('dumb prompt');
    process.env.TERM = 'xterm';
    rl[Symbol.dispose]();
    print('disposed', rl.closed, events.join(' '));
    try {
      rl[kQuestion]('late? ', () => {});
    } catch (e) {
      print('late question', e.name, e.code, e.message);
    }
  }

  {
    const input = new In();
    const output = new Out(80);
    const rl = new Interface({ input, output, terminal: true });
    const lines = [];
    rl.on('error', (e) => print('error event', e.message));
    rl.on('line', (l) => lines.push(JSON.stringify(l)));
    input.emit('data', Buffer.from('hi\x1b[D!'));
    print('keys', JSON.stringify(rl.line), rl.cursor, output.take(), rl[iface.kSawKeyPress], rl.isCompletionEnabled);
    input.emit('data', Buffer.from('\r'));
    input.emit('keypress', '\ud83d', { sequence: '\ud83d' });
    print('surrogate', JSON.stringify(rl.line), output.take(), lines.join(','));
    input.emit('data', Buffer.from('tail'));
    input.emit('error', new Error('in'));
    input.emit('end');
    print('end', lines.join(','), rl.closed, output.take());
  }

  {
    const input = new In();
    const rl = new Interface({ input, output: null, terminal: false, crlfDelay: 50 });
    const lines = [];
    rl.on('line', (l) => lines.push(JSON.stringify(l)));
    rl.on('error', (e) => print('error event', e.message));
    print('plain listeners', names(input, 'data'), names(input, 'end'), names(input, 'error'), names(input, 'keypress'), input.take());
    const emoji = Buffer.from('\u{1F600}');
    for (const chunk of [Buffer.from('ab'), Buffer.from('c\r'), Buffer.from('\nd'), emoji.subarray(0, 2), emoji.subarray(2), Buffer.from('\r'), Buffer.from('e\n\nf\rg'), 'str\n']) {
      input.emit('data', chunk);
    }
    print('lines', lines.join(','), JSON.stringify(rl[iface.kLine_buffer]));
    rl.write(undefined);
    rl.write('h');
    input.emit('error', new Error('boom'));
    input.emit('end');
    print('ended', lines.join(','), rl.closed, names(input, 'data'), names(input, 'end'), names(input, 'error'), input.take());
  }

  {
    const input = new In();
    const rl = new Interface({ input });
    setImmediate(() => {
      input.emit('data', 'one\ntwo\n');
      input.emit('data', 'three');
      input.emit('end');
    });
    const it = rl[Symbol.asyncIterator]();
    print('iterator', it === rl[Symbol.asyncIterator](), typeof it.next, Object.prototype.toString.call(it));
    const got = [];
    for await (const l of it) got.push(l);
    print('iterated', got.join('|'));
  }

  {
    const ac = new AbortController();
    const input = new In();
    const rl = new Interface({ input, signal: ac.signal });
    rl.on('close', () => print('close on abort'));
    print('abort listeners', getEventListeners(ac.signal, 'abort').length);
    ac.abort();
    print('aborted', rl.closed, getEventListeners(ac.signal, 'abort').length);
    const ac2 = new AbortController();
    const rl2 = new Interface({ input: new In(), signal: ac2.signal });
    rl2.close();
    print('closed first', getEventListeners(ac2.signal, 'abort').length);
    const rl3 = new Interface({ input: new In(), signal: AbortSignal.abort() });
    print('pre-aborted', rl3.closed);
    await tick();
    print('pre-aborted later', rl3.closed);
  }
})().catch((e) => print('FAILED', e && e.stack));
