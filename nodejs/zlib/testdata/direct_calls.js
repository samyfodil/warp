// The module's own calls of a handle's write and of its write callback: a write the program put on
// the handle is the one called, and with async_hooks' before and after hooks on, the write callback
// runs between them, in the stream's async context.
const zlib = require('zlib');
const async_hooks = require('async_hooks');

(async () => {
  const text = 'replaced write '.repeat(50);
  const z = zlib.createGzip();
  const own = z._handle.write;
  let calls = 0;
  z._handle.write = function (...args) {
    calls++;
    return own.apply(this, args);
  };
  const out = [];
  z.on('data', (d) => out.push(d));
  await new Promise((resolve) => {
    z.on('end', resolve);
    z.end(Buffer.from(text));
  });
  print('replaced write called', calls, 'inflates back', zlib.gunzipSync(Buffer.concat(out)).toString() === text);

  const events = [];
  let zid = -1;
  const hook = async_hooks.createHook({
    init(id, type) {
      if (type === 'ZLIB' && zid < 0) zid = id;
    },
    before(id) {
      if (id === zid) events.push('before');
    },
    after(id) {
      if (id === zid) events.push('after');
    },
  }).enable();
  const z2 = zlib.createGzip();
  z2.on('data', () => {});
  await new Promise((resolve) => {
    z2.write(Buffer.from('hooked'), () => {
      events.push(async_hooks.executionAsyncId() === zid ? 'callback in the stream' : 'callback elsewhere');
    });
    z2.flush(zlib.constants.Z_SYNC_FLUSH, resolve);
  });
  hook.disable();
  print(events.slice(0, 5).join(', '));
})();
