// node's internal/modules/esm/module_job: ModuleJob, ModuleJobSync and ModuleJobBase over real
// ModuleWraps and a fake loader: their shapes, what they ask the loader in which order, the ticks
// each step takes, the errors they decorate, and the frames of what they throw. Under node it runs
// with --expose-internals.
'use strict';
const fs = require('fs');
const path = require('path');
const util = require('util');
const { pathToFileURL } = require('url');
const mj = globalThis.esmModuleJob ?? require('internal/modules/esm/module_job');
const binding = globalThis.moduleWrapBinding ??
  require('internal/test/binding').internalBinding('module_wrap');
const { ModuleWrap, kInstantiated, kEvaluated } = binding;
const { ModuleJob, ModuleJobSync, ModuleJobBase } = mj;
Error.stackTraceLimit = 50;
const dir = fs.realpathSync(TMP);
const base = pathToFileURL(dir).href;
const clean = (s) => String(s).replaceAll(base, 'file://TMP').replaceAll(JSON.stringify(dir).slice(1, -1), 'TMP').replaceAll(dir, 'TMP');

// The V8 of node 23 names a method call on a function "Function" (at Function.fail); V8 14, whose
// stack traces warp's engine has, names it by the function's name (at assert.fail).
const v8Name = (l) => l.replace(/^Function\.(?=fail \(node:internal\/assert:)/, 'assert.');
// frames are a stack's frames up to the first of this file's after others, which stands as "F".
const frames = (e) => {
  const out = [];
  let other = false;
  for (const l of String(e && e.stack).split('\n').map((s) => s.trim()).filter((s) => s.startsWith('at '))) {
    if (l.includes('esm_module_job.js')) {
      out.push('F');
      if (other) break;
      continue;
    }
    other = true;
    out.push(v8Name(l.slice(3)));
  }
  return clean(out.join(' | '));
};
const describe = (e) => clean([e?.name, e?.code, JSON.stringify(e?.message),
  JSON.stringify(String(e?.stack).split('\n    at ')[0]), frames(e)].join(' | '));
const show = (v) => {
  if (v instanceof ModuleWrap) return `ModuleWrap(${clean(v.url)})`;
  if (v instanceof ModuleJobBase) return `${v.constructor.name}(${clean(v.url)})`;
  if (v instanceof Promise) return 'Promise';
  if (v === null || typeof v !== 'object') return clean(util.inspect(v));
  const proto = Object.getPrototypeOf(v);
  return `${proto === null ? 'null-proto ' : ''}${Array.isArray(v) ? 'array ' : ''}{${Reflect.ownKeys(v)
    .map((k) => `${String(k)}: ${show(v[k])}`).join(', ')}}`;
};
const ticks = async (p) => {
  let settled = false;
  p.then(() => { settled = true; }, () => { settled = true; });
  let n = 0;
  while (!settled && n < 50) {
    await null;
    n++;
  }
  return n;
};
const traced = (target, log) => new Proxy(target, {
  get(t, k, r) { log.push(`get ${String(k)}`); return Reflect.get(t, k, r); },
  set(t, k, v, r) { log.push(`set ${String(k)}`); return Reflect.set(t, k, v, r); },
  has(t, k) { log.push(`has ${String(k)}`); return Reflect.has(t, k); },
});

const url = (name) => `${base}/${name}`;
const wrap = (name, source) => new ModuleWrap(url(name), undefined, source, 0, 0);

const log = [];
const flush = (label) => {
  print(label, log.join(' ; ') || '-');
  log.length = 0;
};
const loader = (graph, extra = {}) => ({
  getModuleJobForImport(specifier, parentURL, attributes) {
    log.push(`import ${specifier} ${clean(parentURL)} ${show(attributes)}`);
    const j = graph[specifier];
    if (j instanceof Error) throw j;
    return j instanceof Promise ? j : Promise.resolve(j);
  },
  getModuleJobForRequire(specifier, parentURL, attributes) {
    log.push(`require ${specifier} ${clean(parentURL)} ${show(attributes)}`);
    const j = graph[specifier];
    if (j instanceof Error) throw j;
    return j;
  },
  loadCache: {
    set(u, type, job) { log.push(`cache set ${clean(u)} ${type} ${show(job)}`); },
    delete(u, type) { log.push(`cache delete ${clean(u)} ${type}`); },
  },
  ...extra,
});
const leaf = (name, source = 'export const x = 1;') => {
  const w = wrap(name, source);
  return new ModuleJob(loader({}), url(name), undefined, Promise.resolve(w), false, false);
};

async function attempt(label, f) {
  try {
    const p = f();
    const n = p instanceof Promise ? await ticks(p) : '-';
    print(label, n, show(await p));
  } catch (e) {
    print(label, 'threw', describe(e));
  }
}

async function shapes() {
  print('keys', Object.keys(mj).join());
  for (const C of [ModuleJobBase, ModuleJob, ModuleJobSync]) {
    const p = C.prototype;
    const pp = Object.getPrototypeOf(p);
    print(C.name, C.length, util.inspect(C), Object.getPrototypeOf(C).name, pp === null ? 'null' : pp.constructor.name,
      Reflect.ownKeys(p).map((k) => {
        const d = Object.getOwnPropertyDescriptor(p, k);
        const f = d.get ?? d.value;
        return `${String(k)}:${d.get ? 'get' : typeof d.value} ${f.name} ${f.length}${util.types.isAsyncFunction(f) ? ' async' : ''}${d.enumerable ? ' enum' : ''}${d.writable ? ' w' : ''}`;
      }).join(','));
    try {
      C();
    } catch (e) {
      print('call', describe(e));
    }
  }
  const b = new ModuleJobBase('u', { a: 1 }, 1, 0, 'extra');
  print('base', show(b), util.inspect(b));
}

async function graph() {
  const dep = leaf('dep.mjs', 'export const x = 1; export default 2;');
  const json = leaf('j.json', "export default 'json';");
  const mainWrap = wrap('main.mjs', [
    "import { x } from './dep.mjs';",
    "import j from './j.json' with { type: 'json' };",
    'globalThis.esmJobOut = [x, j];',
  ].join('\n'));
  const l = loader({ './dep.mjs': dep, './j.json': json });
  const job = new ModuleJob(l, url('main.mjs'), { __proto__: null }, Promise.resolve(mainWrap), true, false);
  print('job', Reflect.ownKeys(job).join(), job.isMain, job.inspectBrk, show(job.importAttributes),
    job.instantiated, 'module' in job, clean(job.url));
  flush('sync log');
  print('linked ticks', await ticks(job.linked));
  flush('link log');
  const deps = await job.linked;
  print('linked', Object.getPrototypeOf(deps) === null, Array.isArray(deps), deps.length,
    Array.from({ length: deps.length }, (_, i) => show(deps[i])).join(), job.module === mainWrap,
    Reflect.ownKeys(job).join());
  const p = job.instantiate();
  print('instantiate same', p === job.instantiate(), job.instantiated === p);
  print('instantiate ticks', await ticks(p), show(await p), mainWrap.getStatus() === kInstantiated);
  print('deps instantiated', dep.instantiated instanceof Promise, dep.instantiated === json.instantiated,
    job.instantiated === p);
  const r = job.run();
  print('run ticks', await ticks(r));
  const res = await r;
  print('run', show(res), res.module === mainWrap, JSON.stringify(globalThis.esmJobOut),
    mainWrap.getStatus() === kEvaluated);
  print('run again ticks', await ticks(job.run()));
  flush('run log');

  const other = leaf('other.mjs');
  await other.run();
  print('resolvedPromise shared', other.instantiated === dep.instantiated);

  const defaults = new ModuleJob(loader({}), url('d.mjs'), undefined, Promise.resolve(wrap('d.mjs', '')));
  print('defaults', show(defaults.importAttributes), defaults.isMain, defaults.inspectBrk);
  await defaults.linked;
}

async function linkFailures() {
  const thrown = new ModuleJob(loader({ './x.mjs': new Error('no job') }), url('lf1.mjs'), undefined,
    Promise.resolve(wrap('lf1.mjs', "import './x.mjs';")), false, false);
  await attempt('link throws', () => thrown.linked);
  flush('link throws log');
  await attempt('link throws run', () => thrown.run());

  const rejected = new ModuleJob(loader({ './x.mjs': Promise.reject(new Error('job rejected')) }), url('lf2.mjs'),
    undefined, Promise.resolve(wrap('lf2.mjs', "import './x.mjs'; import './y.mjs';")), false, false);
  await attempt('dep rejects', () => rejected.linked);
  flush('dep rejects log');

  const depBad = { modulePromise: Promise.reject(new TypeError('module rejected')) };
  depBad.modulePromise.catch(() => {});
  const viaDep = new ModuleJob(loader({ './x.mjs': depBad }), url('lf3.mjs'), undefined,
    Promise.resolve(wrap('lf3.mjs', "import './x.mjs';")), false, false);
  await attempt('dep module rejects', () => viaDep.linked);

  const own = Promise.reject(new RangeError('own module'));
  const self = new ModuleJob(loader({}), url('lf4.mjs'), undefined, own, false, false);
  await attempt('own module rejects', () => self.linked);
  await attempt('own module rejects instantiate', () => self.instantiate());

  const notWrap = new ModuleJob(loader({}), url('lf5.mjs'), undefined, Promise.resolve({}), false, false);
  await attempt('not a wrap', () => notWrap.linked);
}

async function missingExport() {
  const cases = [
    ['module', "import { y } from './dep.mjs';", { format: 'module' }],
    ['commonjs', "import { y as z, x } from './dep.mjs';", { format: 'commonjs' }],
    ['commonjs default', "import d, { y } from './dep.mjs';", { format: 'commonjs' }],
    ['commonjs multiline', "import {\n  y,\n} from './dep.mjs';", { format: 'commonjs' }],
    ['load throws', "import { y } from './dep.mjs';", new Error('load failed')],
    ['resolve throws', "import { y } from './dep.mjs';", null],
  ];
  let i = 0;
  for (const [label, source, loaded] of cases) {
    const name = `me${i++}.mjs`;
    const dep = leaf(`dep${i}.mjs`);
    const l = loader({ './dep.mjs': dep }, {
      resolve(specifier, parentURL, attributes) {
        log.push(`resolve ${specifier} ${clean(parentURL)} ${show(attributes)}`);
        if (loaded === null) throw new Error('resolve failed');
        return Promise.resolve({ url: url(`dep${i}.mjs`) });
      },
      load(u, ...rest) {
        log.push(`load ${clean(u)} ${rest.length}`);
        if (loaded instanceof Error) return Promise.reject(loaded);
        return Promise.resolve(loaded);
      },
    });
    const job = new ModuleJob(l, url(name), undefined, Promise.resolve(wrap(name, source)), false, false);
    await attempt(`missing ${label}`, () => job.run());
    flush(`missing ${label} log`);
    try {
      await job.instantiate();
    } catch (e) {
      print(`missing ${label} stack`, JSON.stringify(clean(e.stack.split('\n    at ')[0])));
    }
  }
}

async function evaluation() {
  fs.mkdirSync(path.join(dir, 'pkg'));
  fs.writeFileSync(path.join(dir, 'pkg', 'package.json'), '{"type":"module"}');
  const cases = [
    ['throw', 'm1.mjs', "throw new Error('boom');"],
    ['throw deep', 'm2.mjs', "function f() { throw new TypeError('deep'); }\nf();"],
    ['require', 'm3.mjs', "require('fs');"],
    ['module', 'm4.mjs', 'module.exports = 1;'],
    ['exports', 'm5.mjs', 'exports.a = 1;'],
    ['__filename', 'm6.mjs', '__filename;'],
    ['__dirname', 'm7.mjs', '__dirname;'],
    ['other ref', 'm8.mjs', 'foo;'],
    ['require pkg js', 'pkg/a.js', "require('fs');"],
    ['module pkg js query', 'pkg/b.js?x=1#h', 'module.x = 1;'],
    ['require pkg cjs', 'pkg/c.cjs', "require('fs');"],
    ['require no pkg js', 'n.js', "require('fs');"],
    ['throw primitive', 'm9.mjs', 'throw 7;'],
    ['throw null', 'm10.mjs', 'throw null;'],
    ['frozen', 'm11.mjs', "throw Object.freeze(new ReferenceError('require is not defined'));"],
    ['fake', 'm12.mjs', "throw { name: 'ReferenceError', message: 'exports is not defined' };"],
    ['tla', 'm13.mjs', "await null;\nthrow new Error('late');"],
    ['ok tla', 'm14.mjs', 'await null; await null;'],
  ];
  for (const [label, name, source] of cases) {
    const job = new ModuleJob(loader({}), url(name), undefined, Promise.resolve(wrap(name, source)), false, false);
    await attempt(`eval ${label}`, () => job.run());
  }
  const elog = [];
  globalThis.esmJobTraced = traced({ name: 'ReferenceError', message: 'require is not defined' }, elog);
  const tj = new ModuleJob(loader({}), url('pkg/t.js'), undefined,
    Promise.resolve(wrap('pkg/t.js', 'throw globalThis.esmJobTraced;')), false, false);
  await attempt('eval traced', () => tj.run());
  print('eval traced log', elog.join(', '));
  const entry = new ModuleJob(loader({}), url('entry.mjs'), undefined,
    Promise.resolve(wrap('entry.mjs', 'globalThis.esmJobEntry = 1;')), true, false);
  await attempt('run entry', () => entry.run(true));
}

async function runSync() {
  const w = wrap('rs.mjs', 'export const v = 5; globalThis.esmJobRS = (globalThis.esmJobRS ?? 0) + 1;');
  const job = new ModuleJob(loader({}), url('rs.mjs'), undefined, w, false, false, true);
  print('runSync job', Reflect.ownKeys(job).join(), job.module === w, job.modulePromise instanceof Promise,
    job.instantiated);
  print('runSync modulePromise', (await job.modulePromise) === w);
  const out = job.runSync({ filename: path.join(dir, 'parent.js') });
  print('runSync', Reflect.ownKeys(out).join(), Object.getPrototypeOf(out) === null, out.module === w,
    out.namespace.v, globalThis.esmJobRS, job.instantiated instanceof Promise);
  const again = job.runSync();
  print('runSync again', Reflect.ownKeys(again).join(), globalThis.esmJobRS);
  print('runSync linked', show(await job.linked));

  const bad = new ModuleJob(loader({}), url('rs2.mjs'), undefined,
    wrap('rs2.mjs', "throw new Error('sync boom');"), false, false, true);
  try {
    bad.runSync(undefined);
  } catch (e) {
    print('runSync throws', describe(e));
  }
  try {
    new ModuleJob(loader({}), url('rs4.mjs'), undefined, {}, false, false, true);
  } catch (e) {
    print('runSync not a wrap', describe(e));
  }
}

async function sync() {
  const depWrap = wrap('sd.mjs', 'export const d = 3;');
  depWrap.instantiateSync();
  const g = { './sd.mjs': { module: depWrap } };
  const mainWrap = wrap('sm.mjs', "import { d } from './sd.mjs'; export const m = d + 1;");
  const job = new ModuleJobSync(loader(g), url('sm.mjs'), { __proto__: null }, mainWrap, false, false);
  flush('sync ctor log');
  print('sync job', Reflect.ownKeys(job).join(), job.module === mainWrap, show(job.linked), job.isMain);
  const a = job.modulePromise;
  print('sync modulePromise', a instanceof Promise, a === job.modulePromise, (await a) === mainWrap);
  const out = job.runSync({ filename: path.join(dir, 'p.cjs') });
  print('sync runSync', Reflect.ownKeys(out).join(), out.namespace.m, mainWrap.async);
  await attempt('sync run evaluated', () => job.run());

  const attrs = { __proto__: null, type: 'json' };
  const tw = wrap('st.mjs', 'await null; globalThis.esmJobST = 1;');
  const tj = new ModuleJobSync(loader({}), url('st.mjs'), attrs, tw, false, false);
  flush('sync tla ctor log');
  try {
    tj.runSync({ filename: path.join(dir, 'q.cjs') });
  } catch (e) {
    print('sync runSync tla', describe(e), tw.async, tw.getStatus() === kInstantiated);
  }
  const rp = tj.run();
  print('sync run instantiated', 'evaluationPromise' in tj, tj.evaluationPromise instanceof Promise);
  print('sync run ticks', await ticks(rp), show(await rp), globalThis.esmJobST, 'evaluationPromise' in tj,
    tj.evaluationPromise);

  const fresh = new ModuleJobSync(loader({}), url('su.mjs'), {}, wrap('su.mjs', ''), false, false);
  await attempt('sync run uninstantiated', () => fresh.run());
  try {
    new ModuleJobSync(loader({}), url('sx.mjs'), undefined, wrap('sx.mjs', ''), false, false);
  } catch (e) {
    print('sync no attributes', describe(e));
  }
  flush('sync no attributes log');
  try {
    new ModuleJobSync(loader({ './x.mjs': new Error('require failed') }), url('sy.mjs'), {},
      wrap('sy.mjs', "import './x.mjs';"), false, false);
  } catch (e) {
    print('sync require throws', describe(e));
  }
  flush('sync require throws log');
  try {
    new ModuleJobSync(loader({}), url('sz.mjs'), {}, {}, false, false);
  } catch (e) {
    print('sync not a wrap', describe(e));
  }
  flush('sync not a wrap log');
  const alog = [];
  const ta = new ModuleJobSync(loader({}), url('sa.mjs'), traced({ type: 'css' }, alog), wrap('sa.mjs', ''), true, true);
  print('sync traced attributes', alog.join(', '), ta.isMain, ta.inspectBrk);
  flush('sync traced log');
}

// What is no function where a job calls one is named as V8 names it from the source.
async function callees() {
  const bad = { getModuleJobForImport: 1, getModuleJobForRequire: 1, loadCache: { set: 1 } };
  const job = new ModuleJob(bad, url('nf1.mjs'), undefined, wrap('nf1.mjs', "import './x.mjs';"), false, false);
  await attempt('callee import', () => job.linked);
  try {
    new ModuleJobSync(bad, url('nf2.mjs'), {}, wrap('nf2.mjs', ''), false, false);
  } catch (e) {
    print('callee loadCache', describe(e));
  }
  bad.loadCache = { set() {}, delete: 2 };
  try {
    new ModuleJobSync(bad, url('nf3.mjs'), {}, wrap('nf3.mjs', "import './y.mjs';"), false, false);
  } catch (e) {
    print('callee require', describe(e));
  }
  const w = wrap('nf4.mjs', '');
  w.getModuleRequests = 4;
  await attempt('callee module', () => new ModuleJob(loader({}), url('nf4.mjs'), undefined, w, false, false).linked);
  const j5 = new ModuleJob(loader({}), url('nf5.mjs'), undefined, wrap('nf5.mjs', ''), false, false);
  await j5.linked;
  j5._instantiate = 5;
  await attempt('callee own method', () => j5.instantiate());
}

async function main() {
  await null;
  await shapes();
  await graph();
  await linkFailures();
  await missingExport();
  await evaluation();
  await runSync();
  await sync();
  await callees();
}
// main runs as a tick, as it would under node after the warning internal/test/binding emits, so its
// microtasks run in processTicksAndRejections under both.
process.nextTick(() => main().catch((e) => print('main', describe(e))));
