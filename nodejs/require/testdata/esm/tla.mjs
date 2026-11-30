// Top-level await, with the event loop running: timers, ticks and promise jobs interleave with the
// module's evaluation, and an importer waits for an async dependency.
import { order } from './tla/dep.mjs';
import { done } from './tla/sibling.mjs';
print('static', order.join(' | '), done);

print('start');
setTimeout(() => print('timeout 0'), 0);
process.nextTick(() => print('tick'));
Promise.resolve().then(() => print('microtask'));
setImmediate(() => print('immediate'));

const { v } = await import('tla-pkg');
print('after tla-pkg', v);
await new Promise((r) => setTimeout(r, 10));
print('after sleep');
try {
  await import('./tla/reject.mjs');
} catch (e) {
  print('rejected', e.message);
}
print('again', await import('./tla/reject.mjs').catch((e) => e.message));
const results = await Promise.all([import('./tla/dep.mjs'), import('tla-pkg')]);
print('shared', results[0].order === order, results[1].v);
print('end');
