// zlib's calls into JS in callback scopes, as node's MakeCallback makes them: a throw from a 'data'
// listener, a completion callback or the handle's onerror is reported inside the scope (the
// uncaught exception handler sees the callback's async id), and the ticks queued there wait for the
// next scope; a throw from onerror in a synchronous write comes back to the caller; and a
// 'beforeExit' listener is in a scope of its own, so a synchronous zlib error's onerror inside it
// is a nested one.
const zlib = require('zlib');
const { executionAsyncId } = require('async_hooks');

let onUncaught = (e) => print('uncaught', e.message);
process.on('uncaughtException', (e) => onUncaught(e));

function probe(out) {
  process.nextTick(() => out.push('tick'));
  try {
    zlib.inflateSync(Buffer.from('bad'));
  } catch {
    out.push('caught');
  }
  out.push('end');
}

const tasks = [];
function task(name, fn) { tasks.push([name, fn]); }

task('data listener throws', (done) => {
  const out = [];
  const d = zlib.createDeflate();
  let id;
  onUncaught = (e) => {
    out.push(`same-id=${executionAsyncId() === id}`, e.message);
    probe(out);
    d.destroy();
    setTimeout(() => { print('data listener', out.join(' ')); done(); }, 5);
  };
  d.once('data', () => {
    id = executionAsyncId();
    throw new Error('boom');
  });
  d.end('x');
});

task('completion callback throws', (done) => {
  const out = [];
  onUncaught = (e) => {
    out.push(e.message);
    probe(out);
    setTimeout(() => { print('completion callback', out.join(' ')); done(); }, 5);
  };
  zlib.deflate(Buffer.from('x'), () => { throw new Error('cb'); });
});

task('onerror throws', (done) => {
  const out = [];
  const z = zlib.createInflate();
  let id;
  z._handle.onerror = () => {
    id = executionAsyncId();
    throw new Error('onerror');
  };
  onUncaught = (e) => {
    out.push(`same-id=${executionAsyncId() === id}`, e.message);
    probe(out);
    setTimeout(() => {
      print('onerror', out.join(' '));
      z.close();
      done();
    }, 5);
  };
  z.write(Buffer.from('bad'));
});

task('sync onerror throws', (done) => {
  onUncaught = (e) => print('uncaught', e.message);
  const z = zlib.createInflate();
  z._handle.onerror = () => { throw new Error('sync onerror'); };
  try {
    z._processChunk(Buffer.from('bad'), zlib.constants.Z_FINISH);
    print('sync onerror', 'returned');
  } catch (e) {
    print('sync onerror', 'caught', e.message);
  }
  setTimeout(done, 5);
});

task('beforeExit', (done) => {
  process.once('beforeExit', () => {
    const out = [];
    probe(out);
    setImmediate(() => print('beforeExit', out.join(' ')));
  });
  done();
});

(function next() {
  const t = tasks.shift();
  if (t) t[1](() => setTimeout(next, 5));
})();
