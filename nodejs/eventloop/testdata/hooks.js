// async_hooks.createHook over timers, immediates, promises and AsyncResource; the ids and
// resources seen from inside each callback.
const ah = require('async_hooks');
const fs = require('fs');
const log = [];
const types = new Map();
let base = 0;
const rel = (id) => (id > base ? 'n' + (id - base) : String(id));
const hook = ah.createHook({
  init(id, type, trigger, resource) {
    types.set(id, type);
    log.push(`init ${type} ${rel(id)} trigger ${rel(trigger)} ${typeof resource}`);
  },
  before(id) { log.push(`before ${types.get(id)} ${rel(id)}`); },
  after(id) { log.push(`after ${types.get(id)} ${rel(id)}`); },
  destroy(id) { log.push(`destroy ${types.get(id)} ${rel(id)}`); },
  promiseResolve(id) { log.push(`resolve ${types.get(id)} ${rel(id)}`); },
});
print('top ids', ah.executionAsyncId(), ah.triggerAsyncId());
base = ah.executionAsyncId() + 1000;
// Ids are relative to the first one made after enable, so they compare across runs.
const probe = new ah.AsyncResource('PROBE');
base = probe.asyncId() - 1;
hook.enable();
const res = new ah.AsyncResource('MyRes');
res.runInAsyncScope(() => {
  log.push(`in res exec ${rel(ah.executionAsyncId())} trigger ${rel(ah.triggerAsyncId())} same ${ah.executionAsyncResource() === res}`);
});
res.emitDestroy();
setTimeout(() => {
  log.push(`timeout exec ${rel(ah.executionAsyncId())} trigger ${rel(ah.triggerAsyncId())}`);
  setImmediate(() => {
    log.push(`immediate exec ${rel(ah.executionAsyncId())}`);
    Promise.resolve(1).then(() => {
      log.push(`then exec ${rel(ah.executionAsyncId())} trigger ${rel(ah.triggerAsyncId())}`);
      hook.disable();
      setTimeout(() => print(log.join('\n')), 5);
    });
  });
}, 30); // past the first loop turn, whose check phase emits MyRes's destroy (in node too)
