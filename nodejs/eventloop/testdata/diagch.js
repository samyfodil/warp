const dc = require('diagnostics_channel');
const { AsyncLocalStorage } = require('async_hooks');
const ch = dc.channel('my-channel');
print(ch.hasSubscribers, dc.hasSubscribers('my-channel'));
const onMessage = (msg, name) => print('got', JSON.stringify(msg), name);
dc.subscribe('my-channel', onMessage);
print(ch.hasSubscribers);
ch.publish({ a: 1 });
dc.unsubscribe('my-channel', onMessage);
ch.publish({ a: 2 });
print(ch.hasSubscribers);

const tc = dc.tracingChannel('op');
const events = [];
tc.subscribe({
  start: (m) => events.push('start ' + m.x),
  end: (m) => events.push('end ' + m.x),
  asyncStart: (m) => events.push('asyncStart ' + m.x),
  asyncEnd: (m) => events.push('asyncEnd ' + m.x),
  error: (m) => events.push('error ' + m.error.message),
});
print(tc.traceSync((a) => a * 2, { x: 1 }, null, 21));
try { tc.traceSync(() => { throw new Error('boom'); }, { x: 2 }); } catch (e) { print('caught', e.message); }
tc.tracePromise(async () => 'p', { x: 3 }).then((v) => {
  print('promise', v);
  tc.traceCallback((cb) => cb(null, 'cbv'), 0, { x: 4 }, null, (err, v) => {
    print('callback', err, v);
    print(events.join('\n'));
    const als = new AsyncLocalStorage();
    const bound = dc.channel('bound');
    bound.bindStore(als, (m) => ({ from: m }));
    bound.runStores('msg', () => print('store', JSON.stringify(als.getStore())));
    print('outside', als.getStore());
    // Subscriber exceptions are uncaught exceptions on the next tick, not thrown at publish.
    process.on('uncaughtException', (e) => print('uncaught', e.message));
    dc.subscribe('bad', () => { throw new Error('sub fail'); });
    dc.channel('bad').publish(1);
    print('after publish');
  });
});
