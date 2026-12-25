'use strict';
// domain: entering and leaving, errors from timers, emitters, intercept, bind and run reaching the
// domain's 'error' listeners, and what loading it changes in process and EventEmitter.
const before = Object.getOwnPropertyDescriptor(process, 'domain');
const domain = require('domain');
const EventEmitter = require('events');
const log = (...a) => console.log(...a);

log('keys', Object.keys(domain).join());
log('before', JSON.stringify(before));
const desc = Object.getOwnPropertyDescriptor(process, 'domain');
log('after', typeof desc.get, typeof desc.set, desc.enumerable, desc.configurable, process.domain);
log('usingDomains', EventEmitter.usingDomains);
log('proto', Object.keys(domain.Domain.prototype).join());
log('names', domain.create.name, domain.Domain.prototype.enter.name === '', domain.Domain.length);

const d = domain.create();
log('instance', d instanceof EventEmitter, d.domain, Array.isArray(d.members), Object.keys(d).join());
log('listeners', d.listenerCount('newListener'), d.listenerCount('removeListener'));

d.enter();
log('entered', process.domain === d, domain.active === d, domain._stack.length);
const inner = domain.create();
inner.run(() => {
  log('inner', process.domain === inner, domain._stack.length);
});
log('back', process.domain === d, domain._stack.length);
d.exit();
log('exited', process.domain, domain.active, domain._stack.length);

try {
  process.setUncaughtExceptionCaptureCallback(() => {});
} catch (e) {
  log('capture', e.code, e.stack.includes('-'.repeat(40)), e.stack.includes('require(`domain`) at this point'));
  log('capture frame', e.stack.split('\n')[1]);
  log('require frame', e.stack.split('\n').find((l) => l.includes('node:domain:130')));
}

const ee = new EventEmitter();
log('plain ee', ee.domain, Object.getOwnPropertyNames(ee)[0]);
d.add(ee);
log('added', ee.domain === d, d.members.length);
d.remove(ee);
log('removed', ee.domain, d.members.length);

const steps = [];
const next = () => { const f = steps.shift(); if (f) setImmediate(f); };

steps.push(() => {
  const t = domain.create();
  t.on('error', (e) => {
    log('timer error', e.message, e.domain === t, e.domainThrown, process.domain === undefined);
    next();
  });
  t.run(() => {
    const timer = setTimeout(() => { throw new Error('from timer'); }, 1);
    log('timer domain', timer.domain === t);
  });
});

steps.push(() => {
  const e1 = domain.create();
  e1.on('error', (e) => {
    log('emitter error', e.message, e.domainEmitter === em, e.domainThrown, e.domain === e1);
    next();
  });
  let em;
  e1.run(() => { em = new EventEmitter(); });
  log('emitter domain', em.domain === e1);
  em.emit('error', new Error('unheard'));
});

steps.push(() => {
  const e2 = domain.create();
  e2.on('error', (e) => {
    log('unhandled', e.code, e.message, e.stack.split('\n')[1]);
    next();
  });
  const em = new EventEmitter();
  e2.add(em);
  em.emit('error');
});

steps.push(() => {
  const i = domain.create();
  i.on('error', (e) => {
    log('intercepted', e.message, e.domainBound === cb, e.domainThrown, e.domain === i);
    next();
  });
  const cb = (a, b) => log('intercept args', a, b, process.domain === i);
  const f = i.intercept(cb);
  log('intercept fn', f.name, f.length);
  f(null, 1, 2);
  f(new Error('first arg'));
});

steps.push(() => {
  const b = domain.create();
  b.on('error', (e) => {
    log('bound error', e.message, e.domain === b, e.domainThrown);
    next();
  });
  const f = b.bind(function (x) { log('bound call', x, this.k, process.domain === b); throw new Error('in bound'); });
  log('bind fn', f.name, f.domain === b, Object.getOwnPropertyDescriptor(f, 'domain').enumerable);
  setImmediate(() => f.call({ k: 'K' }, 7));
});

steps.push(() => {
  const n = domain.create();
  n.on('error', (e) => {
    log('nested error', e.message, process.domain === undefined, domain._stack.length);
    next();
  });
  n.run(() => {
    process.nextTick(() => {
      log('tick domain', process.domain === n);
      Promise.resolve().then(() => {
        log('promise domain', process.domain === n);
        throw new Error('in promise');
      });
    });
  });
});

steps.push(() => {
  process.on('uncaughtException', (e) => log('uncaught listener', e.message));
  log('first listener', process.listeners('uncaughtException')[0].name);
  log('done');
});

next();
