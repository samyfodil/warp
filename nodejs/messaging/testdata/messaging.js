const log = (...a) => print(require('util').format(...a));
const { MessageChannel, BroadcastChannel, receiveMessageOnPort } = require('worker_threads');
const m = new Map([[1, { a: [1, 2n, 'x'] }]]);
const c = structuredClone({ d: new Date(0), r: /a/g, m, s: new Set([1]), u: new Uint8Array([1, 2]), e: new RangeError('x') });
log(c.d.toISOString(), c.r.flags, c.m.get(1).a, [...c.s], c.u, c.e instanceof RangeError, c.e.message);
const cyc = { n: 1 }; cyc.self = cyc; const cc = structuredClone(cyc); log(cc.self === cc, cc !== cyc);
try { structuredClone(() => {}); } catch (e) { log(e.name, e.message); }
try { structuredClone(Symbol('s')); } catch (e) { log(e.name, e.message); }
const ab = new ArrayBuffer(4); const moved = structuredClone(ab, { transfer: [ab] }); log(ab.byteLength, moved.byteLength);
const { port1, port2 } = new MessageChannel();
port2.postMessage({ sync: true }); log(JSON.stringify(receiveMessageOnPort(port1)), receiveMessageOnPort(port1));
const got = [];
port1.on('message', (v) => {
  got.push(JSON.stringify(v));
  if (got.length === 2) {
    log(got.join(' '));
    port1.close();
  }
});
port1.on('close', () => {
  log('closed');
  const b1 = new BroadcastChannel('ch'), b2 = new BroadcastChannel('ch');
  b2.onmessage = (ev) => { log('broadcast', ev.data, ev.constructor.name); b1.close(); b2.close(); };
  b1.postMessage('hi');
});
port2.postMessage({ a: 1 });
port2.postMessage([1, 'two']);
log(Object.prototype.toString.call(port1), typeof port1.ref, typeof port1.start);
