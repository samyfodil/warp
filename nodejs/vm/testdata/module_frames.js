'use strict';
// internal/vm/module's classes as scripts see them under --experimental-vm-modules: their shapes,
// the constructors' checks and the order they read options in, identifiers, the getters, link and
// evaluate with every way a linker can fail, SyntheticModule's exports, createCachedData, inspect,
// and importModuleDynamicallyWrap, with node's frames. interruptSoon(ms) sends this process SIGINT after
// ms (bounded_runs.js).
const { Module, SourceTextModule, SyntheticModule, importModuleDynamicallyWrap } =
  globalThis.vmModule ?? require('internal/vm/module');
const vm = require('vm');
const { inspect } = require('util');
const interruptSoon = globalThis.interruptSoon ?? ((ms) => require('child_process')
  .spawn('sh', ['-c', `sleep ${ms / 1000}; kill -INT ${process.pid}`], { stdio: 'ignore' }));

const frames = (stack) => String(stack).split('\n').slice(1)
  .filter((l) => /node:internal\/vm\/module\b/.test(l))
  .map((l) => l.trim()).join(' | ');
const show = (e) => `${e?.name} ${e?.code} ${e?.message} | ${frames(e?.stack)}`;
const t = (label, f) => {
  try {
    print(label, 'ok', f());
  } catch (e) {
    print(label, show(e));
  }
};
const ta = async (label, f) => {
  try {
    print(label, 'ok', await f());
  } catch (e) {
    print(label, show(e));
  }
};
const fn = (v) => `${v.name}/${v.length}/${typeof v.prototype}`;
const spy = (o) => new Proxy(o, {
  get(target, k, recv) {
    print('get', typeof k === 'symbol' ? `[${k.description}]` : k);
    return Reflect.get(target, k, recv);
  },
});
process.on('warning', (w) => print('warning', w.name, w.message));

(async () => {
  for (const [k, v] of Object.entries({ Module, SourceTextModule, SyntheticModule, importModuleDynamicallyWrap })) {
    print('export', k, fn(v));
  }
  print('protos', Object.getPrototypeOf(SourceTextModule) === Module, Object.getPrototypeOf(SyntheticModule) === Module);
  for (const C of [Module, SourceTextModule, SyntheticModule]) {
    for (const k of Reflect.ownKeys(C.prototype)) {
      const d = Object.getOwnPropertyDescriptor(C.prototype, k);
      const v = d.get ?? d.value;
      print('desc', C.name, String(k), d.get ? 'get' : 'value', typeof v === 'function' ? fn(v) : '', d.enumerable,
        d.configurable, typeof v === 'function' && Object.getPrototypeOf(v) !== Function.prototype ? 'async' : '');
    }
  }

  t('Module new', () => new Module({}));
  t('Module call', () => Module({}));
  class M extends Module {}
  t('Module subclass', () => new M({}));
  t('Module subclass no options', () => new M());

  t('STM code 1', () => new SourceTextModule(1));
  t('STM options 1', () => new SourceTextModule('', 1));
  t('STM options null', () => new SourceTextModule('', null));
  for (const [k, v] of [['lineOffset', 'x'], ['columnOffset', 1.5], ['initializeImportMeta', 1],
    ['importModuleDynamically', 1], ['cachedData', 1], ['context', 1], ['context', {}], ['identifier', 1]]) {
    t(`STM ${k}`, () => new SourceTextModule('', { [k]: v }));
  }
  t('STM syntax', () => new SourceTextModule('export {', { identifier: 'syn.mjs' }));
  t('STM reads', () => new SourceTextModule('', spy({})).identifier);
  t('STM call', () => SourceTextModule(''));

  const a = new SourceTextModule('export const a = 1;');
  const b = new SourceTextModule('');
  const ctx = vm.createContext();
  const c1 = new SourceTextModule('', { context: ctx });
  const c2 = new SourceTextModule('', { context: ctx });
  print('ids', a.identifier, b.identifier, c1.identifier, c2.identifier, a.context, c1.context === ctx,
    Object.getOwnPropertySymbols(ctx).map(String).join(),
    JSON.stringify(Object.getOwnPropertyDescriptor(ctx, Object.getOwnPropertySymbols(ctx)[0])));
  print('own', Reflect.ownKeys(a).map(String).join());
  print('status', a.status, Object.isFrozen(a.dependencySpecifiers), a.dependencySpecifiers.length);
  t('namespace unlinked', () => a.namespace);
  t('error unlinked', () => a.error);
  for (const [C, k] of [[Module, 'identifier'], [Module, 'context'], [Module, 'namespace'], [Module, 'status'],
    [Module, 'error'], [SourceTextModule, 'dependencySpecifiers'], [SourceTextModule, 'status'],
    [SourceTextModule, 'error']]) {
    t(`${C.name} ${k} other`, () => Object.getOwnPropertyDescriptor(C.prototype, k).get.call({}));
  }
  t('createCachedData other', () => SourceTextModule.prototype.createCachedData.call({}));
  t('inspect other', () => Module.prototype[inspect.custom].call({}));

  await ta('link 1', () => a.link(1));
  await ta('link other', () => Module.prototype.link.call({}, () => {}));
  const main = new SourceTextModule('import { x } from "dep"; import "dep"; export const y = x + 1;',
    { identifier: 'main' });
  const dep = new SourceTextModule('export const x = 41;', { identifier: 'dep' });
  print('specifiers', main.dependencySpecifiers.join(), main.dependencySpecifiers === main.dependencySpecifiers);
  await ta('link', async () => {
    const p = main.link((spec, ref, extra) => {
      print('linker', spec, ref === main, JSON.stringify(extra), main.status);
      return dep;
    });
    print('linking', main.status, dep.status);
    await p;
    return `${main.status} ${dep.status}`;
  });
  await ta('link again', () => main.link(() => dep));
  await ta('evaluate options 1', () => main.evaluate(1));
  await ta('evaluate timeout', () => main.evaluate({ timeout: 0 }));
  await ta('evaluate breakOnSigint', () => main.evaluate({ breakOnSigint: 1 }));
  await ta('evaluate reads', () => new SourceTextModule('').evaluate(spy({})));
  await ta('evaluate unlinked', () => new SourceTextModule('').evaluate());
  await ta('evaluate', async () => {
    const r = await main.evaluate();
    return `${r} ${main.status} ${dep.status} ${main.namespace.y} ${Object.keys(main.namespace)}`;
  });
  await ta('evaluate again', async () => `${await main.evaluate()} ${main.status}`);
  t('createCachedData evaluated', () => main.createCachedData());
  t('createCachedData unlinked', () => typeof new SourceTextModule('export let z;').createCachedData());

  await ta('linker not module', () => new SourceTextModule('import "x";').link(() => ({})));
  await ta('linker other context', () => new SourceTextModule('import "x";')
    .link(() => new SourceTextModule('', { context: vm.createContext() })));
  const bad = new SourceTextModule('throw new Error("boom")', { identifier: 'bad' });
  await bad.link(() => {});
  await bad.evaluate().catch((e) => print('evaluate threw', e.message));
  print('bad', bad.status, bad.error.message);
  await ta('linker errored', () => new SourceTextModule('import "x";').link(() => bad));
  const failing = new SourceTextModule('import "x";', { identifier: 'failing' });
  await ta('linker throws', () => failing.link(() => {
    throw new Error('nope');
  }));
  t('failing', () => `${failing.status} ${failing.error?.message}`);
  await ta('link failing again', () => failing.link(() => dep));
  const deep = new SourceTextModule('import "mid";', { identifier: 'deep' });
  const mid = new SourceTextModule('import "leaf";', { identifier: 'mid' });
  const leaf = new SourceTextModule('export default 1;', { identifier: 'leaf' });
  await ta('link chain', async () => {
    await deep.link((spec, ref) => {
      print('chain', spec, ref.identifier);
      return spec === 'mid' ? mid : leaf;
    });
    return `${deep.status} ${mid.status} ${leaf.status}`;
  });

  await ta('link missing export', () => new SourceTextModule('import { nope } from "dep";')
    .link(() => new SourceTextModule('export const yes = 1;')));
  await ta('synthetic dependency', async () => {
    const sdep = new SyntheticModule(['s'], function() {
      this.setExport('s', 5);
    });
    const uses = new SourceTextModule('import { s } from "s"; export const t = s + 1;');
    await uses.link(async () => sdep);
    await uses.evaluate();
    return `${uses.namespace.t} ${sdep.status}`;
  });
  await ta('context module', async () => {
    const cm = new SourceTextModule('export const g = typeof fromCtx; export const same = globalThis === outer;',
      { context: vm.createContext({ fromCtx: 1, outer: globalThis }) });
    await cm.link(() => {});
    await cm.evaluate();
    return `${cm.namespace.g} ${cm.namespace.same}`;
  });
  await ta('evaluate timeout loop', async () => {
    const loop = new SourceTextModule('while (true);');
    await loop.link(() => {});
    await loop.evaluate({ timeout: 20 });
  });
  await ta('evaluate breakOnSigint loop', async () => {
    const loop = new SourceTextModule('while (true);');
    await loop.link(() => {});
    interruptSoon(100);
    await loop.evaluate({ breakOnSigint: true });
  });

  const firstFrame = (e) => String(e.stack).split('\n')[1]?.trim();
  for (const [id, src] of [['off.mjs', '\n  throw new Error("off");'], ['off1.mjs', 'throw new Error("off1");']]) {
    const m = new SourceTextModule(src, { identifier: id, lineOffset: 5, columnOffset: 3 });
    await m.link(() => {});
    await m.evaluate().catch((e) => print('offset frame', id, firstFrame(e)));
  }
  const cachedSrc = 'export const cc = 7;';
  const cd = new SourceTextModule(cachedSrc).createCachedData();
  print('cachedData', Buffer.isBuffer(cd), cd.length > 0);
  await ta('from cache', async () => {
    const m = new SourceTextModule(cachedSrc, { cachedData: cd, identifier: 'cc' });
    await m.link(() => {});
    await m.evaluate();
    return m.namespace.cc;
  });
  t('cachedData other source', () => new SourceTextModule('export const d = 1;', { cachedData: cd }));
  t('cachedData garbage', () => new SourceTextModule(cachedSrc, { cachedData: Buffer.from('nope') }));
  t('cachedData typed array', () => new SourceTextModule(cachedSrc, { cachedData: new Uint8Array(cd) }).status);

  t('SM names 1', () => new SyntheticModule(1, () => {}));
  t('SM names [1]', () => new SyntheticModule(['a', 1], () => {}));
  t('SM duplicate', () => new SyntheticModule(['a', 'b', 'a'], () => {}));
  t('SM callback', () => new SyntheticModule(['a'], 1));
  t('SM options 1', () => new SyntheticModule(['a'], () => {}, 1));
  t('SM context {}', () => new SyntheticModule(['a'], () => {}, { context: {} }));
  t('SM identifier 1', () => new SyntheticModule(['a'], () => {}, { identifier: 1 }));
  const syn = new SyntheticModule(['a', 'b'], function() {
    print('steps', this === syn, syn.status);
    this.setExport('a', 1);
  }, { identifier: 'syn' });
  print('syn', syn.identifier, syn.status, Reflect.ownKeys(syn).map(String).join());
  t('setExport unlinked', () => syn.setExport('a', 1));
  t('setExport name 1', () => syn.setExport(1, 1));
  t('setExport other', () => SyntheticModule.prototype.setExport.call({}, 'a', 1));
  await syn.link(() => {});
  print('syn linked', syn.status);
  await syn.evaluate();
  print('syn ns', syn.status, syn.namespace.a, syn.namespace.b);
  t('setExport', () => {
    syn.setExport('b', 2);
    return syn.namespace.b;
  });
  const synBad = new SyntheticModule([], () => {
    throw new Error('steps');
  });
  await synBad.link(() => {});
  await ta('syn throws', () => synBad.evaluate());
  print('synBad', synBad.status);

  print('inspect', inspect(a));
  print('inspect syn', inspect(syn));
  print('inspect depth', inspect({ m: main }, { depth: 0 }));

  const w = importModuleDynamicallyWrap(async () => syn);
  print('wrap', fn(w), Object.getPrototypeOf(w) === Object.getPrototypeOf(async () => {}));
  await ta('wrap module', async () => Object.keys(await w('x')).join());
  await ta('wrap namespace', async () => (await importModuleDynamicallyWrap(() => syn.namespace)()) === syn.namespace);
  await ta('wrap not module', () => importModuleDynamicallyWrap(() => 1)());
  await ta('wrap errored', () => importModuleDynamicallyWrap(() => bad)());
  await ta('wrap args', async () => Object.keys(await importModuleDynamicallyWrap((...args) => {
    print('args', args.length, args[0]);
    return syn;
  })('spec', 'ref', 'attrs')).join());
})();
