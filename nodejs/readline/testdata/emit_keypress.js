// readline.emitKeypressEvents: the listeners it puts on a stream and moves as keypress listeners come
// and go, the keys it emits from chunks split anywhere, the escape key's timeout, the interface's
// flags it sets, the generator it restarts after a throw, and each throw's frames.
'use strict';
const { emitKeypressEvents } = require('readline');
const EventEmitter = require('events');

// frames are a stack's frames from the first that is not this file's to the next that is, or to the
// module loader's.
const frames = (e) => {
  const out = [];
  for (const l of String(e && e.stack).split('\n').map((s) => s.trim()).filter((s) => s.startsWith('at '))) {
    if (l.includes('node:internal/modules/')) break;
    if (l.includes('emit_keypress.js')) {
      if (out.length) break;
      continue;
    }
    out.push(l.slice(3));
  }
  return out.join(' | ');
};
const show = (label, f) => {
  try {
    print(label, 'ok', f());
  } catch (e) {
    print(label, e.name, e.code, JSON.stringify(e.message), frames(e));
  }
};
const str = (v) => (typeof v === 'string' ? JSON.stringify(v) : `${v}`);
const keyText = (k) => (k && typeof k === 'object' ? `{${Object.keys(k).map((p) => `${p}=${str(k[p])}`).join(',')}}` : str(k));
const counts = (s) => ['data', 'newListener', 'keypress'].map((e) => `${e}:${s.listenerCount(e)}`).join(' ');
const syms = (o) => Object.getOwnPropertySymbols(o).map(String).join(',');
const sym = (o, desc) => Object.getOwnPropertySymbols(o).find((s) => s.description === desc);
const settle = (ms = 30) => new Promise((resolve) => setTimeout(resolve, ms));

(async () => {
  print('shape', typeof emitKeypressEvents, emitKeypressEvents.name, emitKeypressEvents.length);

  const s = new EventEmitter();
  const keys = [];
  const iface = { escapeCodeTimeout: 10 };
  print('returns', emitKeypressEvents(s, iface));
  print('after', counts(s), syms(s), syms(iface), Object.keys(iface).join());
  const decoder = s[sym(s, 'keypress-decoder')];
  const gen = s[sym(s, 'escape-decoder')];
  print('decoder', decoder.constructor.name, decoder.encoding, Object.prototype.toString.call(gen));
  const onKey = (ch, key) => keys.push(`${str(ch)}${keyText(key)}`);
  s.on('keypress', onKey);
  print('listening', counts(s));
  const flags = () => `saw=${iface[sym(iface, '_sawKeyPress')]} completion=${iface.isCompletionEnabled}`;
  const data = (label, chunk) => {
    s.emit('data', chunk);
    print(label, keys.join(' ; '), flags());
    keys.length = 0;
  };
  data('abc', Buffer.from('abc'));
  data('one', Buffer.from('x'));
  data('emoji', Buffer.from('\u{1F600}'));
  const emoji = Buffer.from('\u{1F600}!');
  data('emoji head', emoji.subarray(0, 2));
  data('emoji tail', emoji.subarray(2));
  data('string chunk', 'q\r\n');
  data('up', Buffer.from('\x1b[A'));
  data('split up head', Buffer.from('\x1b['));
  data('split up tail', Buffer.from('B'));
  data('escape then letter', Buffer.from('\x1bb'));
  data('lone surrogates', 'a😀\ude00');
  data('escape', Buffer.from('\x1b'));
  print('escape pending', keys.length);
  await settle();
  print('escape timeout', keys.join(' ; '), flags());
  keys.length = 0;
  data('escape cancelled head', Buffer.from('\x1b'));
  data('escape cancelled tail', Buffer.from('[C'));
  await settle();
  print('escape cancelled after', keys.length);
  data('escape mid', Buffer.from('a\x1bb'));
  data('two escapes', Buffer.from('\x1b\x1b'));
  await settle();
  print('two escapes timeout', keys.join(' ; '));
  keys.length = 0;
  data('empty', Buffer.alloc(0));

  print('again', emitKeypressEvents(s, {}), counts(s));
  s.removeListener('keypress', onKey);
  s.emit('data', Buffer.from('z'));
  print('no listener', counts(s));
  s.on('keypress', onKey);
  print('listener back', counts(s));
  data('back', Buffer.from('y'));

  s.once('keypress', () => {
    throw new Error('from listener');
  });
  show('listener throws', () => s.emit('data', Buffer.from('ab')));
  print('restarted', s[sym(s, 'escape-decoder')] !== gen, keys.join(' ; '));
  keys.length = 0;
  data('after restart', Buffer.from('c'));
  show('bad chunk', () => s.emit('data', null));
  show('number chunk', () => s.emit('data', 5));
  data('after bad chunk', Buffer.from('d'));

  // a keypress listener added before emitKeypressEvents
  const t = new EventEmitter();
  t.on('keypress', (ch, key) => keys.push(`${str(ch)}${keyText(key)}`));
  emitKeypressEvents(t);
  print('listener first', counts(t));
  t.emit('data', Buffer.from('k\x1b'));
  print('default iface', keys.join(' ; '));
  keys.length = 0;
  await new Promise((resolve) => setTimeout(resolve, 600));
  print('default timeout', keys.join(' ; '));
  keys.length = 0;

  // other ifaces
  const u = new EventEmitter();
  show('iface null', () => emitKeypressEvents(u, null));
  print('iface null left', counts(u), syms(u));
  const v = new EventEmitter();
  const reads = [];
  emitKeypressEvents(v, {
    get escapeCodeTimeout() {
      reads.push('escapeCodeTimeout');
      return 5;
    },
  });
  print('iface getter', reads.join(), counts(v));
  const w = new EventEmitter();
  const frozen = Object.freeze({ escapeCodeTimeout: 1 });
  emitKeypressEvents(w, frozen);
  w.on('keypress', () => {});
  show('frozen iface', () => w.emit('data', Buffer.from('f')));
  const w2 = new EventEmitter();
  emitKeypressEvents(w2, 'str');
  w2.on('keypress', () => {});
  show('string iface', () => w2.emit('data', Buffer.from('f')));
  const w3 = new EventEmitter();
  emitKeypressEvents(w3, { escapeCodeTimeout: undefined });
  print('undefined timeout', counts(w3));

  // other streams
  show('stream null', () => emitKeypressEvents(null));
  show('stream undefined', () => emitKeypressEvents());
  show('stream plain', () => emitKeypressEvents({}));
  show('stream number', () => emitKeypressEvents(5));
  const marked = new EventEmitter();
  marked[Symbol.for('x')] = 1;
  const proxyLog = [];
  const proxied = new Proxy(new EventEmitter(), {
    get(target, key, recv) {
      proxyLog.push(`get ${String(key)}`);
      return Reflect.get(target, key, recv);
    },
    set(target, key, value, recv) {
      proxyLog.push(`set ${String(key)}`);
      return Reflect.set(target, key, value, recv);
    },
  });
  emitKeypressEvents(proxied);
  print('proxy', proxyLog.join(','));
  const half = {
    listenerCount() {
      return 1;
    },
  };
  show('stream without on', () => emitKeypressEvents(half));
  print('half left', syms(half));
  const counted = new EventEmitter();
  counted.listenerCount = () => {
    throw new RangeError('count');
  };
  show('listenerCount throws', () => emitKeypressEvents(counted));
  const preset = new EventEmitter();
  for (const v of [true, 0, '']) {
    const p = new EventEmitter();
    Object.defineProperty(p, 'probe', { value: 1 });
    show(`preset ${str(v)}`, () => {
      emitKeypressEvents(p);
      const k = sym(p, 'keypress-decoder');
      p[k] = v;
      emitKeypressEvents(p);
      return counts(p);
    });
  }
  print('preset', counts(preset));
})();
