// async_hooks' surface: the module's exports, AsyncHook, AsyncResource and AsyncLocalStorage, their
// prototypes, inspection and own symbols, the errors they throw with node's frames, bind's function
// and its deprecated asyncResource, and the symbols a promise gets while a store is on.
const ah = require('async_hooks');
const util = require('util');
Error.stackTraceLimit = 50;

const frames = (e) => {
  const out = [];
  for (let l of String(e && e.stack).split('\n').map((s) => s.trim())) {
    if (!l.startsWith('at ')) continue;
    l = l.slice(3);
    if (/^(show|main) /.test(l) || /node:internal\/(timers|process\/task_queues|modules)/.test(l)) break;
    out.push(l.includes('node:') ? l : (/^(?:async )?(\S+) \(/.exec(l) || [, '<anonymous>'])[1]);
  }
  return out.join(' | ');
};
const head = (e) => String(e && e.stack).split('\n')[0];
const show = (label, f) => {
  try {
    const v = f();
    print(label, 'ok', typeof v === 'function' ? `[function ${v.name}]` : ids(util.inspect(v)));
  } catch (e) {
    print(label, head(e), '|', e && e.code, '|', frames(e));
  }
};
const ids = (s) => s.replace(/(async_id_symbol\)\]: |trigger_async_id_symbol\)\]: )-?\d+/g, '$1N');
const desc = (o, k) => {
  const d = Object.getOwnPropertyDescriptor(o, k);
  if (!d) return 'none';
  const v = (x) => (typeof x === 'function' ? 'fn:' + x.name : x !== null && typeof x === 'object' ? 'object' : String(x));
  return Object.keys(d).map((x) => `${x}=${v(d[x])}`).join(',');
};
const fnInfo = (f) => `${typeof f} ${f.name} ${f.length}`;
const members = (o) => Reflect.ownKeys(o).map((k) => `${String(k)}{${desc(o, k)}}`).join(' ');

async function main() {
  print('keys', Object.keys(ah).join(','));
  for (const k of Object.keys(ah)) print('export', k, desc(ah, k));
  for (const k of ['createHook', 'executionAsyncId', 'triggerAsyncId', 'executionAsyncResource']) print('fn', k, fnInfo(ah[k]));
  const p = ah.asyncWrapProviders;
  print('providers', Object.isFrozen(p), Object.getPrototypeOf(p), Object.keys(p).length, p.NONE, p.PROMISE, p.TCPWRAP, p.VERIFYREQUEST);
  print('top ids', ah.executionAsyncId(), ah.triggerAsyncId());
  const top = ah.executionAsyncResource();
  print('top resource', util.inspect(top), Object.getPrototypeOf(top) === Object.prototype, top === ah.executionAsyncResource());

  // AsyncHook
  const h = ah.createHook({});
  const H = h.constructor;
  print('AsyncHook', fnInfo(H), members(H.prototype));
  print('AsyncHook inspect', util.inspect(h));
  print('AsyncHook symbols', Object.getOwnPropertySymbols(h).map(String).join(','));
  print('enable', h.enable() === h, h.enable() === h, h.disable() === h, h.disable() === h);
  show('createHook init 1', () => ah.createHook({ init: 1 }));
  show('createHook before', () => ah.createHook({ before: 'x' }));
  show('createHook after', () => ah.createHook({ after: {} }));
  show('createHook destroy', () => ah.createHook({ destroy: null }));
  show('createHook promiseResolve', () => ah.createHook({ promiseResolve: 2 }));
  show('createHook undefined', () => ah.createHook());
  show('createHook null', () => ah.createHook(null));
  show('new AsyncHook', () => new H({ init() {} }));
  show('AsyncHook call', () => H({}));
  const getter = { get init() { throw new Error('getter'); } };
  show('createHook getter', () => ah.createHook(getter));

  // AsyncResource
  const R = ah.AsyncResource;
  print('AsyncResource', fnInfo(R), members(R.prototype));
  print('AsyncResource statics', fnInfo(R.bind), Object.getOwnPropertyNames(R).join(','));
  const r = new R('THING');
  print('resource inspect', ids(util.inspect(r)));
  print('resource symbols', Object.getOwnPropertySymbols(r).map(String).join(','));
  print('resource ids', r.asyncId() > 1, typeof r.asyncId(), r.triggerAsyncId() === ah.executionAsyncId());
  print('resource opts number', new R('X', 7).triggerAsyncId(), new R('X', { triggerAsyncId: 9 }).triggerAsyncId(), new R('X', -1).triggerAsyncId());
  show('resource type 1', () => new R(1));
  show('resource type missing', () => new R());
  show('resource trigger -2', () => new R('X', -2));
  show('resource trigger 1.5', () => new R('X', { triggerAsyncId: 1.5 }));
  show('resource trigger str', () => new R('X', { triggerAsyncId: '3' }));
  show('resource opts null', () => new R('X', null));
  show('resource call', () => R('X'));
  show('resource empty type', () => new R(''));
  const hi = ah.createHook({ init() {} }).enable();
  show('resource empty type hooked', () => new R(''));
  hi.disable();
  print('run', r.runInAsyncScope(function (a, b) { return [this, a, b, ah.executionAsyncId() === r.asyncId(), ah.triggerAsyncId() === r.triggerAsyncId()].join(); }, 'T', 1, 2));
  print('run resource', r.runInAsyncScope(() => ah.executionAsyncResource() === r));
  show('run throws', () => r.runInAsyncScope(function inner() { throw new Error('inner'); }));
  show('run not fn', () => r.runInAsyncScope(5));
  print('after throw ids', ah.executionAsyncId(), ah.triggerAsyncId());
  print('emitDestroy', r.emitDestroy() === r);
  const b = r.bind(function named(a, b, c) { return [this, a, b, c].join(); });
  print('bind', fnInfo(b), members(b));
  print('bind call', b.call('self', 1, 2, 3));
  const bt = r.bind(function named2(a) { return [this, a].join(); }, 'fixed');
  print('bind this', fnInfo(bt), bt.call('other', 4));
  show('bind not fn', () => r.bind(1));
  const sb = R.bind(function sname(x) { return x * 2; });
  print('static bind', fnInfo(sb), sb(21), ids(util.inspect(sb.asyncResource)));
  print('static bind anon', ids(util.inspect(R.bind(() => 1).asyncResource)));
  print('static bind typed', ids(util.inspect(R.bind(function f() {}, 'TYPED').asyncResource)));
  show('static bind not fn', () => R.bind(3));
  const o = b.asyncResource;
  b.asyncResource = 5;
  print('asyncResource set', b.asyncResource, o === r);

  // AsyncLocalStorage
  const A = ah.AsyncLocalStorage;
  print('ALS', fnInfo(A), members(A.prototype));
  print('ALS statics', Object.getOwnPropertyNames(A).join(','), fnInfo(A.bind), fnInfo(A.snapshot));
  const als = new A();
  print('ALS inspect', util.inspect(als), Object.keys(als).join(','));
  print('ALS store outside', als.getStore());
  show('ALS run not fn', () => als.run(1, 2));
  show('ALS exit not fn', () => als.exit(3));
  show('ALS run throws', () => als.run(1, function thrower() { throw new Error('t'); }));
  print('ALS after throw', als.getStore(), util.inspect(als));
  const pr = als.run({ s: 1 }, () => {
    const q = Promise.resolve(1);
    print('ALS resource', ah.executionAsyncResource() === top, Object.getOwnPropertySymbols(top).map(String).join(','));
    return q;
  });
  print('promise symbols', Object.getOwnPropertySymbols(pr).map(String).join(','));
  const pd = Object.getOwnPropertyDescriptors(pr);
  print('promise symbol descs', Reflect.ownKeys(pd).map((k) => `${String(k)}:${pd[k].writable}${pd[k].enumerable}${pd[k].configurable}`).join(','));
  print('promise inspect', ids(util.inspect(pr)));
  print('nested', als.run(1, () => als.run(2, () => als.getStore()) + ',' + als.getStore()));
  print('exit', als.run(1, () => als.exit(() => String(als.getStore())) + ',' + als.getStore()));
  print('same store', als.run(top, () => als.run(top, () => als.getStore() === top)));
  const snap = als.run('snap', () => A.snapshot());
  print('snapshot', fnInfo(snap), snap((x) => `${x}:${als.getStore()}`, 'arg'));
  show('snapshot not fn', () => snap(4));
  const ab = als.run('bound', () => A.bind(function boundfn() { return als.getStore(); }));
  print('ALS bind', fnInfo(ab), ab());
  als.enterWith('entered');
  print('enterWith', als.getStore(), Object.getOwnPropertySymbols(top).length);
  await null;
  print('after await', als.getStore());
  als.disable();
  print('disabled', als.getStore(), util.inspect(als));
  als.disable();
  print('ALS call', (() => { try { A(); } catch (e) { return head(e) + ' | ' + frames(e); } })());
}

main().then(() => {}, (e) => print('main failed', e && e.stack));
