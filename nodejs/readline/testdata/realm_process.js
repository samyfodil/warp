// The helpers schedule on the realm's process, not on whatever globalThis.process is when the
// modules load.
const realProcess = process;
let fake = 0;
globalThis.process = new Proxy(realProcess, { get(t, k) { if (k === 'nextTick') fake++; const v = Reflect.get(t, k); return typeof v === 'function' ? v.bind(t) : v; } });
const readline = require('readline');
const rlp = require('readline/promises');
globalThis.process = realProcess;
fake = 0;
readline.clearScreenDown(null, () => print('cb ran'));
const { Writable } = require('stream');
const w = new Writable({ write(c, e, cb) { cb(); } });
new rlp.Readline(w, { autoCommit: true }).clearScreenDown();
print('fake nextTick lookups', fake);
setImmediate(() => print('done'));
