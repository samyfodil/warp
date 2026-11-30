// A tracing channel's trace methods with no subscribers: fn called with thisArg and the arguments past
// the context, no context made; a fn that is not callable throws as ReflectApply does; with a
// subscriber the same calls are traced.
'use strict';
const dc = require('diagnostics_channel');
const log = (...a) => print(require('util').format(...a));
const tc = dc.tracingChannel('untraced');
function f(...a) { return [this === undefined ? 'undef' : typeof this === 'object' ? JSON.stringify(this) : String(this), a.length, ...a].join(); }
log(tc.traceSync(f), tc.traceSync(f, { c: 1 }), tc.traceSync(f, undefined, { t: 1 }, 1, 2, 3), tc.traceSync(f, {}, 7, 'x'));
log(tc.traceCallback(f, 0, {}, null, (e, v) => v), tc.traceCallback(f));
tc.tracePromise(async function (a, b) { return a + b + (this?.k ?? 0); }, {}, { k: 10 }, 1, 2).then((v) => log('promise', v));
for (const bad of [1, null, {}, undefined]) {
  try { tc.traceSync(bad, {}); log('no'); } catch (e) { log(e.name, e.message.split(' ')[0]); }
}
let n = 0; for (let i = 0; i < 300; i++) n += tc.traceSync((a) => a, undefined, undefined, i).length ?? 0;
log(n, tc.traceSync(() => 5));
const seen = [];
tc.subscribe({ start: (c) => seen.push('start:' + Object.keys(c)), end: (c) => seen.push('end:' + c.result) });
log(tc.traceSync(f, { a: 1 }, null, 9), seen.join(' '));
try { tc.traceSync(1, {}); } catch (e) { log(e.name, seen.length); }
const sub = { start: () => seen.push('s2') };
const tc2 = dc.tracingChannel({ start: dc.channel('u2:start'), end: dc.channel('u2:end'), asyncStart: dc.channel('u2:as'), asyncEnd: dc.channel('u2:ae'), error: dc.channel('u2:err') });
let m = 0; for (let i = 0; i < 200; i++) m += tc2.traceSync((a) => a * 2, {}, null, i);
tc2.subscribe(sub); log(m, tc2.traceSync(f, {}, 'q'), seen.slice(-1)[0]);
tc2.unsubscribe(sub); log(tc2.hasSubscribers, tc2.traceSync(f, {}, 'r', 1), seen.length);
