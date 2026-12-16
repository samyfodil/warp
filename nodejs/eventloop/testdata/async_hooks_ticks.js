// process.nextTick and queueMicrotask under async_hooks: the ids a callback runs under, relative to
// the code that queued it, the resource executionAsyncResource gives it (a TickObject, an
// AsyncResource named Microtask), the hooks each one runs and the frames of those hooks and of the
// callback. A stack shows node's frames whole and the program's by name.
const ah = require('async_hooks');

const frames = (e) => {
  const out = [];
  for (let l of String(e.stack).split('\n').map((s) => s.trim())) {
    if (!l.startsWith('at ')) continue;
    l = l.slice(3);
    out.push(l.includes('node:') ? l : (/^(?:async )?(\S+) \(/.exec(l) || [, '<anonymous>'])[1]);
    if (out.length === 6) break;
  }
  return out.join(' | ');
};
const show = (o) => Reflect.ownKeys(o).map((k) => String(k) + '=' + (typeof o[k] === 'function' ? 'fn' : Array.isArray(o[k]) ? '[' + o[k] + ']' : typeof o[k])).join(' ') + ' proto ' + (Object.getPrototypeOf(o) === Object.prototype);

const a = ah.executionAsyncId();
process.nextTick(function t1() {
  const r = ah.executionAsyncResource();
  print('t1', ah.executionAsyncId() - a, ah.triggerAsyncId() - a, show(r), frames(new Error()));
});
process.nextTick(function t2(x, y) { print('t2', x, y, show(ah.executionAsyncResource())); }, 1, 2);
queueMicrotask(function m1() {
  const r = ah.executionAsyncResource();
  print('m1', ah.executionAsyncId() - a, ah.triggerAsyncId() - a, r.constructor.name, typeof r.callback, frames(new Error()));
});
setImmediate(() => {
  const b = ah.executionAsyncId();
  process.nextTick(() => print('t3', ah.executionAsyncId() - b, ah.triggerAsyncId() - b));
  queueMicrotask(() => print('m2', ah.executionAsyncId() - b, ah.triggerAsyncId() - b));
  Promise.resolve().then(() => print('then', ah.executionAsyncId(), ah.triggerAsyncId()));
  setImmediate(hooked);
});

function hooked() {
  const c = ah.executionAsyncId();
  const types = new Map();
  const hook = ah.createHook({
    init(id, type, trigger, res) {
      if (type !== 'TickObject' && type !== 'Microtask') return;
      types.set(id, type);
      print('init', type, id - c, trigger - c, show(res), frames(new Error()));
    },
    before(id) { if (types.has(id)) print('before', types.get(id), id - c, frames(new Error())); },
    after(id) { if (types.has(id)) print('after', types.get(id), id - c, frames(new Error())); },
    destroy(id) { if (types.has(id)) print('destroy', types.get(id), id - c, frames(new Error())); },
  }).enable();
  process.nextTick(function t4(x) {
    print('t4', x, ah.executionAsyncId() - c, ah.triggerAsyncId() - c, show(ah.executionAsyncResource()), frames(new Error()));
    process.nextTick(function t5() { print('t5', ah.executionAsyncId() - c, ah.triggerAsyncId() - c); });
  }, 7);
  queueMicrotask(function m3() {
    print('m3', ah.executionAsyncId() - c, ah.triggerAsyncId() - c, frames(new Error()));
    queueMicrotask(function m4() { print('m4', ah.executionAsyncId() - c, ah.triggerAsyncId() - c); });
  });
  setImmediate(() => setImmediate(() => hook.disable()));
}
