// internal/readline/interface's throws: the constructor's checks, a listener's or a stream's throw
// from inside each method, and what the methods throw themselves, each with its message and the
// frames node's lib shows between the caller and the thrower.
'use strict';
process.env.TERM = 'xterm';
const iface = globalThis.rlIface ?? require('internal/readline/interface');
const { Interface, InterfaceConstructor } = iface;
const EventEmitter = require('events');

const frames = (e) => {
  const out = [];
  for (const l of String(e && e.stack).split('\n').map((s) => s.trim()).filter((s) => s.startsWith('at '))) {
    if (l.includes('node:internal/modules/')) break;
    if (l.includes('iface_frames.js')) {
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
    if (this.fail) throw new Error('write failed');
    this.out.push(s);
    return true;
  }
}
const thrower = (msg) => () => { throw new Error(msg); };

show('historySize', () => new Interface({ input: new In(), historySize: -1 }));
show('historySize type', () => new Interface({ input: new In(), historySize: '5' }));
show('history', () => new Interface({ input: new In(), history: 'x' }));
show('tabSize', () => new Interface({ input: new In(), tabSize: 0 }));
show('tabSize type', () => new Interface({ input: new In(), tabSize: 1.5 }));
show('escapeCodeTimeout', () => new Interface({ input: new In(), escapeCodeTimeout: NaN }));
show('completer', () => new Interface({ input: new In(), completer: 'x' }));
show('completer positional', () => new Interface(new In(), null, 5));
show('signal', () => new Interface({ input: new In(), signal: {} }));
show('no input', () => new Interface());
show('input without on', () => new Interface({ input: {} }));
show('input without resume', () => new Interface({ input: new EventEmitter() }));
show('input getter', () => new Interface({ get input() { throw new Error('input getter'); } }));
show('options getter', () => new Interface({ input: new In(), get historySize() { throw new Error('historySize getter'); } }));
show('terminal no keypress host', () => new Interface({ input: { on() { throw new Error('on'); } }, terminal: true }));
show('ctor call', () => InterfaceConstructor.call({}, new In()));
show('ctor call setPrompt', () => {
  const o = { setPrompt() { throw new Error('setPrompt'); } };
  InterfaceConstructor.call(o, new In());
});
show('ctor no new', () => InterfaceConstructor(new In()));
show('ctor raw mode', () => {
  const input = new In();
  input.setRawMode = thrower('setRawMode');
  return new Interface({ input, output: new Out(), terminal: true });
});
show('ctor output on', () => {
  const output = new Out();
  output.on = thrower('output.on');
  return new Interface({ input: new In(), output, terminal: true });
});

const make = (terminal) => {
  const input = new In();
  const output = new Out();
  const rl = new Interface({ input, output, terminal });
  return { rl, input, output };
};

{
  const { rl } = make(false);
  rl.on('line', thrower('line listener'));
  show('normalWrite line', () => rl.write('a\n'));
  show('ondata line', () => rl.input.emit('data', 'b\n'));
}
{
  const { rl } = make(true);
  rl.on('line', thrower('line listener'));
  show('ttyWrite return', () => rl.write('x', { name: 'return' }));
  show('ttyWrite newline', () => rl.write('y\nz'));
  show('keypress line', () => rl.input.emit('keypress', '\r', { name: 'return', sequence: '\r' }));
  show('ontermend', () => {
    rl.line = 'q';
    rl.input.emit('end');
  });
}
{
  const { rl, output } = make(true);
  output.fail = true;
  show('insert at end', () => rl.write('a'));
  output.fail = false;
  rl.write('ab');
  rl.cursor = 0;
  output.fail = true;
  show('insert refresh', () => rl.write('c'));
  show('prompt', () => rl.prompt());
  show('move cursor', () => rl.write(null, { name: 'right' }));
  show('delete left', () => rl.write(null, { name: 'backspace' }));
  show('clear line', () => rl.clearLine());
  show('ctrl l', () => rl.write(null, { ctrl: true, name: 'l' }));
  show('resize', () => output.emit('resize'));
  output.fail = false;
  rl.history = ['h1'];
  rl.line = '';
  output.fail = true;
  show('history prev', () => rl.write(null, { name: 'up' }));
  show('undo', () => rl.write(null, { sequence: '\x1f' }));
  output.fail = false;
}
{
  const { rl } = make(true);
  const { kWriteToOutput, kGetDisplayPos, kTabCompleter, kQuestion, kInsertString } = iface;
  show('writeToOutput type', () => rl[kWriteToOutput](5));
  show('displayPos type', () => rl[kGetDisplayPos](5));
  rl.setPrompt(5);
  rl.line = 7;
  show('cursorPos numbers', () => rl.getCursorPos());
  rl.setPrompt('> ');
  rl.line = '';
  show('tabCompleter undefined', () => rl[kTabCompleter](true, undefined));
  show('tabCompleter null', () => rl[kTabCompleter](true, null));
  show('tabCompleter no length', () => rl[kTabCompleter](true, [5, 'x']));
  show('insert number', () => rl[kInsertString](5));
  rl.on('history', thrower('history listener'));
  rl.line = 'h';
  show('history listener', () => rl.write(null, { name: 'return' }));
  rl.removeAllListeners('history');
  rl.on('SIGINT', thrower('SIGINT listener'));
  show('SIGINT listener', () => rl.write(null, { ctrl: true, name: 'c' }));
  rl.removeAllListeners('SIGINT');
  rl.on('pause', thrower('pause listener'));
  show('pause listener', () => rl.pause());
  rl.removeAllListeners('pause');
  rl.on('resume', thrower('resume listener'));
  show('resume listener', () => rl.resume());
  rl.removeAllListeners('resume');
  rl.on('close', thrower('close listener'));
  show('close listener', () => rl.close());
  show('question closed', () => rl[kQuestion]('q', () => {}));
}
{
  const { rl, input } = make(true);
  input.pause = thrower('input.pause');
  show('pause input', () => rl.pause());
  show('close input', () => rl.close());
  input.setRawMode = thrower('setRawMode');
  delete input.pause;
  show('close raw', () => rl.close());
  const { rl: rl2, input: input2 } = make(true);
  rl2.pause();
  input2.resume = thrower('input.resume');
  show('write resumes', () => rl2.write('x'));
}
{
  const { rl } = make(false);
  rl.on('error', thrower('error listener'));
  show('error listener', () => rl.input.emit('error', new Error('in')));
  rl.removeAllListeners('error');
  show('error unhandled', () => rl.input.emit('error', new Error('unhandled')));
}
{
  const input = new In();
  const rl = new Interface({ input, output: new Out(), completer: (l) => undefined, terminal: true });
  process.once('unhandledRejection', (e) => {
    print('tab rejection', e.name, JSON.stringify(e.message), frames(e));
    const rl2 = new Interface({ input: new In(), output: new Out(), completer: () => [[1, 2], 'x'], terminal: true });
    process.once('unhandledRejection', (e2) => print('tab rejection 2', e2.name, JSON.stringify(e2.message), frames(e2)));
    rl2.write(null, { name: 'tab' });
  });
  rl.write(null, { name: 'tab' });
}
