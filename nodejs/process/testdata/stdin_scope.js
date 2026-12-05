// A read from process.stdin is delivered in a callback scope, as node's CallJSOnreadMethod's
// MakeCallback: the ticks a 'data' listener queues wait for it to close, past a nested scope (a
// synchronous zlib error's onerror). (Run with stdin a pipe carrying stdin_scope.stdin.)
const zlib = require('zlib');
const out = [];
process.stdin.once('data', () => {
  process.nextTick(() => out.push('tick'));
  try {
    zlib.inflateSync(Buffer.from('bad'));
  } catch {
    out.push('caught');
  }
  out.push('end');
  process.stdin.pause();
  setImmediate(() => print('read', out.join(' ')));
});
