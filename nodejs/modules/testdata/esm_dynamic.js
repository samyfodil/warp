// node's internal/modules/esm/create_dynamic_module: the facade module the wasm translator makes,
// its reflect, the order its ready callbacks run in, and the errors of what it is given, in its
// frames. Under node it runs with --expose-internals.
'use strict';
const util = require('util');
const create = globalThis.esmDynamic ?? require('internal/modules/esm/create_dynamic_module');
const { compileSourceTextModule } = globalThis.esmUtils ?? require('internal/modules/esm/utils');
Error.stackTraceLimit = 50;
const lines = (e) => String(e && e.stack).split('\n').map((s) => s.trim()).filter((s) => s.startsWith('at '))
  .map((s) => s.slice(3));
const frames = (e) => {
  const out = [];
  for (const l of lines(e)) {
    if (l.includes('esm_dynamic.js')) break;
    out.push(l);
  }
  return out.join(' | ');
};
// inner is the frames between the callback that made e and the next frame of this file.
const inner = (e) => {
  const out = [];
  for (const l of lines(e).slice(1)) {
    if (l.includes('esm_dynamic.js')) break;
    out.push(l);
  }
  return out.join(' | ');
};
const describe = (e) => [e?.name, JSON.stringify(e?.message), JSON.stringify(String(e?.stack).split('\n    at ')[0]),
  frames(e)].join(' | ');
const fn = (f) => `${typeof f} ${JSON.stringify(f?.name)} ${f?.length} ${typeof f?.prototype} ${util.inspect(f)}`;
const requests = (m) => JSON.stringify(m.getModuleRequests().map((r) => [r.specifier, Object.keys(r.attributes)]));
const run = async (m) => {
  m.instantiate();
  await m.evaluate(-1, false);
  return m.getNamespace();
};
const ns = (n) => JSON.stringify(Object.keys(n).map((k) => [k, n[k]]));

async function main() {
  print('create', fn(create));

  const order = [];
  let saved;
  const result = create([], ['a', 'b c', 'default', 'x"y'], 'file:///d.mjs', (reflect) => {
    order.push('evaluate');
    print('evaluate this', reflect === result.reflect, JSON.stringify(Object.keys(reflect)),
      reflect.onReady === saved);
    const e = reflect.exports;
    print('exports', Object.getPrototypeOf(e) === null, JSON.stringify(Object.keys(e)));
    for (const k of Object.keys(e)) {
      print('export', JSON.stringify(k), JSON.stringify(Object.keys(e[k])), fn(e[k].get), fn(e[k].set),
        Object.getPrototypeOf(e[k]) === Object.prototype, e[k].get());
    }
    print('set', e.a.set(1), e['b c'].set(2), e.default.set(3), e['x"y'].set(4), e.a.get());
    print('frames', inner(new Error('here')));
  });
  const { module: m, reflect } = result;
  print('result', JSON.stringify(Object.keys(result)), Object.getPrototypeOf(result) === Object.prototype,
    m.constructor.name, JSON.stringify(m.url), requests(m));
  print('reflect', JSON.stringify(Object.keys(reflect)), Object.getPrototypeOf(reflect) === Object.prototype,
    'imports' in reflect, Object.getPrototypeOf(reflect.exports) === null, JSON.stringify(Object.keys(reflect.exports)),
    fn(reflect.onReady));
  saved = reflect.onReady;
  let again = true;
  const a = (r) => {
    order.push('a');
    print('a', r === reflect);
    if (again) {
      again = false;
      saved(c);
      saved(a);
    }
  };
  const b = (r) => { order.push('b'); print('b', r === reflect, reflect.onReady === saved); };
  const c = (r) => { order.push('c'); print('c', r === reflect); };
  print('onReady', saved(a), saved(b), saved(a));
  print('namespace', ns(await run(m)), order.join());
  print('after', fn(reflect.onReady), reflect.onReady === saved);
  print('ready now', reflect.onReady((r) => order.push(`now ${r === reflect}`)), order.join());
  print('saved after', saved(() => order.push('lost')), order.join());

  const dep = compileSourceTextModule('file:///dep.mjs', 'export const q = 42; export default "d";');
  const withImports = create(['./dep.mjs', 'node:x'], ['q'], 'file:///i.mjs', (r) => {
    print('imports', Object.getPrototypeOf(r.imports) === null, JSON.stringify(Object.keys(r.imports)),
      r.imports['./dep.mjs'] === r.imports['node:x'], ns(r.imports['./dep.mjs']));
    r.exports.q.set(r.imports['./dep.mjs'].q);
  });
  print('with imports', JSON.stringify(Object.keys(withImports.reflect)), requests(withImports.module));
  withImports.module.link(['./dep.mjs', 'node:x'], [dep, dep]);
  print('with imports ns', ns(await run(withImports.module)));

  const replaced = create([], ['r'], 'file:///r.mjs', (r) => r.exports.r.set?.(1));
  const swap = { __proto__: null };
  replaced.reflect.exports = swap;
  print('replaced', ns(await run(replaced.module)), JSON.stringify(Object.keys(swap)));

  for (const [label, args] of [
    ['no url', [[], ['n']]], ['url 7', [[], [], 7]], ['url null', [[], [], null]],
    ['url obj', [[], [], { toString() { return 'file:///o.mjs'; } }]],
    ['string imports', ['ab', []]], ['array-like', [{ length: 1, 0: 'z' }, []]], ['holes', [[, 'h'], [, 'e']]],
    ['toJSON', [[{ toJSON() { return 'j'; } }], [{ toJSON: () => 'k' }]]], ['numbers', [[1], [2]]],
    ['empty imports', [[], []]],
  ]) {
    try {
      const { module, reflect: rf } = create(args[0], args[1], args[2], () => {});
      print('ok', label, JSON.stringify(module.url), requests(module), JSON.stringify(Object.keys(rf)),
        JSON.stringify(Object.keys(rf.exports)));
    } catch (e) {
      print('err', label, describe(e));
    }
  }

  for (const [label, args] of [
    ['undefined imports', [undefined, []]], ['null exports', [[], null]], ['bigint import', [[1n], []]],
    ['bigint export', [[], [1n]]], ['symbol url', [[], [], Symbol('u')]],
    ['throwing toJSON', [[{ toJSON() { throw new RangeError('tj'); } }], []]],
    ['undefined import', [[undefined], []]], ['duplicate export', [[], ['a', 'a']]],
    ['bad export', [[], ['\ud800']]], ['symbol import', [[Symbol('s')], []]],
  ]) {
    try {
      const { module } = create(args[0], args[1], args[2], () => {});
      print('ok', label, requests(module));
    } catch (e) {
      print('err', label, describe(e));
    }
  }

  const noEval = create([], ['n'], 'file:///e.mjs');
  try {
    await run(noEval.module);
  } catch (e) {
    print('no evaluate', describe(e), inner(e));
  }
  const notFn = create([], [], 'file:///f.mjs', () => {});
  notFn.reflect.onReady(42);
  try {
    await run(notFn.module);
  } catch (e) {
    print('ready not fn', describe(e));
  }
  const throws = create([], [], 'file:///t.mjs', () => { throw new RangeError('in evaluate'); });
  try {
    await run(throws.module);
  } catch (e) {
    print('evaluate throws', describe(e), inner(e));
  }
  const evalReturn = create([], [], 'file:///v.mjs', function () { print('evaluate this', this, arguments.length); });
  print('evaluate called', ns(await run(evalReturn.module)));

  const late = create([], [], 'file:///l.mjs', () => {});
  await run(late.module);
  try {
    late.reflect.onReady(() => { throw new RangeError('late'); });
  } catch (e) {
    print('late ready', describe(e), inner(e));
  }
  const getter = create([], ['g'], 'file:///g.mjs', () => {});
  Object.defineProperty(getter.reflect, 'exports', { get() { throw new RangeError('exports getter'); } });
  try {
    await run(getter.module);
  } catch (e) {
    print('exports getter', describe(e), inner(e));
  }
  const dropped = create(['./dep.mjs'], [], 'file:///x.mjs', () => print('dropped evaluate'));
  delete dropped.reflect.imports;
  dropped.module.link(['./dep.mjs'], [dep]);
  try {
    await run(dropped.module);
  } catch (e) {
    print('no imports', describe(e));
  }
  const frozen = create([], [], 'file:///z.mjs', () => print('frozen evaluate'));
  Object.freeze(frozen.reflect);
  try {
    await run(frozen.module);
  } catch (e) {
    print('frozen', describe(e));
  }

  const hits = [];
  const keys = ['module', 'reflect', 'exports', 'onReady', 'imports', 'initializeImportMeta'];
  for (const k of keys) {
    Object.defineProperty(Object.prototype, k, { set() { hits.push(k); }, configurable: true });
  }
  let made;
  try {
    made = create(['./dep.mjs'], ['p'], 'file:///p.mjs', () => {});
  } finally {
    for (const k of keys) delete Object.prototype[k];
  }
  print('proto setters', JSON.stringify(hits), JSON.stringify(Object.keys(made)), JSON.stringify(Object.keys(made.reflect)));
}
main().catch((e) => print('main', describe(e)));
