// node's own errors come from its primordials: a script that replaces the global Error, TypeError
// and RangeError changes neither what node throws nor how it recognizes an Error.
const { Error: E0, TypeError: T0, RangeError: R0 } = globalThis;
const path = require('path');
const fs = require('fs');
const EventEmitter = require('events');
const { Buffer } = require('buffer');

globalThis.Error = function Error() { return { fake: 'Error' }; };
globalThis.TypeError = function TypeError() { return { fake: 'TypeError' }; };
globalThis.RangeError = function RangeError() { return { fake: 'RangeError' }; };

function show(label, f) {
  try {
    f();
    print(label, 'no throw');
  } catch (e) {
    print(label, e instanceof T0, e instanceof R0, e instanceof E0, e.fake, e.code, e.name);
  }
}

show('path.join', () => path.join(5));
show('Buffer.alloc', () => Buffer.alloc(-1));
show('emit an error', () => new EventEmitter().emit('error', new E0('boom')));
show('emit a string', () => new EventEmitter().emit('error', 'str'));
show('URL', () => new URL('nope'));
show('TextDecoder', () => new TextDecoder('nope'));
show('readFileSync', () => fs.readFileSync('/nonexistent-dir-zz/f'));
show('fetch Headers', () => new Headers({ 'a b': '1' }));
show('wasm Memory', () => new WebAssembly.Memory({ initial: -1 }));
show('Headers brand', () => Headers.prototype.get.call({}, 'a'));

(async () => {
  for (const [label, it] of [
    ['from', { [Symbol.asyncIterator]() { return 5; } }],
    ['from next', { [Symbol.asyncIterator]() { return { next() { return 5; } }; } }],
    ['from fulfill', { [Symbol.asyncIterator]() { return { next() { return Promise.resolve(5); } }; } }],
    ['from sync', { [Symbol.iterator]() { return { next() { return 5; } }; } }],
  ]) {
    try {
      await ReadableStream.from(it).getReader().read();
      print(label, 'no throw');
    } catch (e) {
      print(label, e instanceof T0, e.fake, e.code, e.message);
    }
  }
})();
