// node's messaging over V8's serializer: structuredClone and postMessage's transfer list checks and
// errors, SharedArrayBuffer sharing, process.env, receiveMessageOnPort, a transferred port and
// ArrayBuffer, BroadcastChannel, and MessagePort's prototype.
const { format } = require('util');
const log = (...a) => print(format(...a));
const t = (n, f) => { try { const r = f(); log(n, 'ok', r); } catch (e) { log(n, e.constructor.name, e.name, e.code, e.message); } };
const { port1: p1, port2: p2 } = new MessageChannel();
t(1, () => structuredClone(1, { transfer: [1] })); t(2, () => structuredClone(1, { transfer: [{}] })); t(3, () => structuredClone(1, { transfer: null }));
t(4, () => structuredClone(1, 1)); t(5, () => structuredClone()); t(6, () => MessageChannel());
const ab = new ArrayBuffer(1); const c = structuredClone(ab, { transfer: [ab] }); log(ab.byteLength, c.byteLength);
t(7, () => structuredClone(ab, { transfer: [ab] }));
{ const rb = new ArrayBuffer(2, { maxByteLength: 8 }); new Uint8Array(rb)[1] = 9; const rc = structuredClone({ rb }, { transfer: [rb] }).rb; log(rb.detached, rc.byteLength, rc.resizable, rc.maxByteLength, new Uint8Array(rc)[1]); }
const a2 = new ArrayBuffer(2); t(8, () => structuredClone(1, { transfer: [a2, a2] }));
t(9, () => p1.postMessage(1, { transfer: null })); t(10, () => p1.postMessage(1, null)); t(11, () => p1.postMessage(1, 1));
t(12, () => p1.postMessage(1, [p1])); t(13, () => p1.postMessage(p2)); t(14, () => p1.postMessage(1, [p2, p2]));
t(15, () => structuredClone(() => 1)); t(16, () => structuredClone(Symbol()));
const sab = new SharedArrayBuffer(2); const sc = structuredClone(sab); new Uint8Array(sc)[0] = 7; log(new Uint8Array(sab)[0]);
t(17, () => structuredClone(process.env).constructor === Object);
t(18, () => structuredClone(new (require('events'))()));
t(19, () => p1.postMessage());
log(typeof require('worker_threads').receiveMessageOnPort);
const { port1: q1, port2: q2 } = new MessageChannel();
q1.postMessage({ a: 1, d: new Date(0) }); q1.postMessage('two');
log(require('worker_threads').receiveMessageOnPort(q2), require('worker_threads').receiveMessageOnPort(q2), require('worker_threads').receiveMessageOnPort(q2));
const { port1: r1, port2: r2 } = new MessageChannel();
r2.on('message', (m) => { log('msg', m); if (m.port) { m.port.on('message', (x) => { log('via transferred', x); m.port.close(); r2.close(); }); } });
const { port1: s1, port2: s2 } = new MessageChannel();
const buf = new ArrayBuffer(4);
r1.postMessage({ hello: 'x', port: s1, buf }, [s1, buf]); log('detached', buf.byteLength);
s2.postMessage('through'); s2.close();
const bc1 = new BroadcastChannel('ch'); const bc2 = new BroadcastChannel('ch');
bc2.onmessage = (e) => { log('bc', e.data); bc1.close(); bc2.close(); };
bc1.postMessage({ z: [1, 2] });
const { port1: m1, port2: m2 } = new MessageChannel();
m2.on('messageerror', (e) => log('messageerror', e.constructor.name)); m2.on('message', (m) => log('m2', m)); m2.unref();
log(Object.getOwnPropertyNames(Object.getPrototypeOf(p1)), p1.hasRef());
p1.close(); p2.close(); q1.close(); q2.close(); m1.close();
