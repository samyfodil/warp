// StringDecoder's throws with node's frames: the constructor's encodings and receivers, write's
// argument and receiver, end's and text's calls through this.write and buf.slice, and the accessors on
// other receivers.
'use strict';
const { StringDecoder } = require('string_decoder');

// frames are a stack's frames from the first that is not this file's to the next that is, or to the
// module loader's.
const frames = (e) => {
  const out = [];
  for (const l of String(e && e.stack).split('\n').map((s) => s.trim()).filter((s) => s.startsWith('at '))) {
    if (l.includes('node:internal/modules/')) break;
    if (l.includes('frames.js')) {
      if (out.length) break;
      continue;
    }
    out.push(l.slice(3));
  }
  return out.join(' | ');
};
const show = (label, f) => {
  try {
    print(label, 'ok', JSON.stringify(f()));
  } catch (e) {
    print(label, e.name, e.code, JSON.stringify(e.message), frames(e));
  }
};
const getter = (k) => Object.getOwnPropertyDescriptor(StringDecoder.prototype, k).get;

show('unknown encoding', () => new StringDecoder('utf9'));
show('symbol encoding', () => new StringDecoder(Symbol('s')));
show('throwing encoding', () => new StringDecoder({ get length() { throw new RangeError('len'); } }));
show('throwing toString encoding', () => new StringDecoder({ length: 4, toString() { throw new RangeError('ts'); } }));
show('no new', () => StringDecoder('utf8'));
show('call on 5', () => StringDecoder.call(5, 'hex'));
show('frozen this', () => StringDecoder.call(Object.freeze({}), 'hex'));
show('encoding setter', () => StringDecoder.call({ set encoding(v) { throw new RangeError(`set ${v}`); } }, 'hex'));
show('encoding getter', () => StringDecoder.call(Object.defineProperty({}, 'encoding', { get() { return undefined; }, set() {} }), 'hex'));
const d = new StringDecoder('utf8');
show('write null', () => d.write(null));
show('write number', () => d.write(5));
show('write foreign', () => d.write.call({}, Buffer.from('x')));
show('write detached', () => {
  const w = d.write;
  return w(Buffer.from('x'));
});
show('write null this', () => d.write.call(null, Buffer.from('x')));
show('end null', () => d.end(null));
show('end foreign', () => d.end.call({}));
show('end detached', () => {
  const e = d.end;
  return e();
});
show('end foreign write', () => d.end.call({ write() { throw new RangeError('w'); } }, 'x'));
show('end no write', () => d.end.call({}, 'x'));
show('end foreign state', () => d.end.call({ write: (b) => b, [Object.getOwnPropertySymbols(d)[0]]: null }, 'x'));
show('text foreign', () => d.text.call(undefined, Buffer.from('x'), 0));
show('text null buf', () => d.text(null, 0));
show('text no slice', () => d.text({}, 0));
show('text slice throws', () => d.text({ slice() { throw new RangeError('s'); } }, 0));
show('text string', () => d.text('abc', 1));
show('text foreign object', () => d.text.call({}, Buffer.from('x'), 0));
show('lastChar foreign', () => getter('lastChar').call({}));
show('lastNeed foreign', () => StringDecoder.prototype.lastNeed);
show('lastTotal foreign', () => getter('lastTotal').call(5));
show('lastChar null', () => getter('lastChar').call(null));
show('lastNeed undefined', () => getter('lastNeed').call(undefined));
show('lastTotal null', () => getter('lastTotal').call(null));
