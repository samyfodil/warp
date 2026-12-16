// internal/modules/customization_hooks, node's lib/internal/modules/customization_hooks.js: module.registerHooks'
// ModuleHooks, the hook chains resolveWithHooks and loadWithHooks run, what they make of a hook's
// result, and the CommonJS filename <-> URL conversions, in node's frames.
// Under node it runs with --expose-internals; warp's test hands it the module.
const ch = globalThis.modulesCustomizationHooks ?? require('internal/modules/customization_hooks');
const win = process.platform === 'win32';
Error.stackTraceLimit = 50;
// The node: frames of e's stack above the fixture's t.
const frames = (e) => {
  const out = [];
  for (const l of String(e && e.stack).split('\n').map((s) => s.trim()).filter((s) => s.startsWith('at '))) {
    if (l.startsWith('at t (')) break;
    if (l.includes('node:')) out.push(l.slice(3));
    else out.push('<fixture>');
  }
  while (out.at(-1) === '<fixture>') out.pop();
  return out.join(' | ');
};
const show = (v) => {
  if (typeof v === 'string') return JSON.stringify(v);
  if (typeof v === 'symbol') return v.toString();
  if (typeof v === 'function') return `[function ${v.name}]`;
  if (v === null || typeof v !== 'object') return String(v);
  if (ArrayBuffer.isView(v)) return `${v.constructor.name}(${v.length})`;
  const proto = Object.getPrototypeOf(v);
  const name = proto === null ? 'null' : proto.constructor?.name;
  return `${name}{${Reflect.ownKeys(v).map((k) => `${typeof k === 'symbol' ? k.toString() : k}: ${show(v[k])}`).join(', ')}}`;
};
const t = (label, f) => {
  try {
    print(label, 'ok', show(f()));
  } catch (e) {
    print(label, `${e.name} [${e.code}]: ${e.message}`, '|', frames(e));
  }
};

print('exports', Object.keys(ch).join(','));
print('shapes', Object.entries(ch).map(([k, f]) => typeof f === 'function' ? `${f.name}/${f.length}${'prototype' in f ? ' prototype' : ''}` : `${k}:${Array.isArray(f)}/${f.length}`).join(' '));

// registerHooks and ModuleHooks
const { registerHooks, resolveHooks, loadHooks } = ch;
t('register undefined', () => registerHooks());
t('register null', () => registerHooks(null));
t('register resolve number', () => registerHooks({ resolve: 5 }));
t('register load string', () => registerHooks({ resolve() {}, load: 'x' }));
{
  const log = [];
  const hooks = { get resolve() { log.push('resolve'); return undefined; }, get load() { log.push('load'); return 0; } };
  t('register getters', () => registerHooks(hooks));
  print('register getters', log.join(','));
}
const none = registerHooks({});
print('none lengths', resolveHooks.length, loadHooks.length);
const proto = Object.getPrototypeOf(none);
print('class', proto.constructor.name, proto.constructor.length, Object.getOwnPropertyNames(proto).join(','),
  proto.deregister.name, proto.deregister.length, 'prototype' in proto.deregister);
print('instance', Object.isFrozen(none), Reflect.ownKeys(none).map(String).join(','));
t('call class', () => proto.constructor());
const r1 = (s, c, n) => n(s, c);
const l1 = (u, c, n) => n(u, c);
const h1 = registerHooks({ resolve: r1 });
const h2 = registerHooks({ load: l1 });
const h3 = registerHooks({ resolve: r1, load: l1 });
print('lengths', resolveHooks.length, loadHooks.length, resolveHooks[0] === h1, resolveHooks[1] === h3, loadHooks[0] === h2);
print('ids', [none, h1, h2, h3].map((h) => Object.getOwnPropertySymbols(h).map((s) => `${s.toString()}=${h[s].toString()}`)).join(' '));
t('deregister', () => h1.deregister());
print('after deregister', resolveHooks.length, loadHooks.length, resolveHooks[0] === h3);
t('deregister again', () => h1.deregister());
t('deregister other', () => proto.deregister.call({}));
t('deregister undefined', () => proto.deregister.call(undefined));
t('deregister h3', () => h3.deregister());
t('deregister h2', () => h2.deregister());
t('deregister none', () => none.deregister());
print('emptied', resolveHooks.length, loadHooks.length);
const direct = new proto.constructor(r1, undefined);
print('direct', resolveHooks.length, resolveHooks[0] === direct, show(direct.load));
direct.deregister();
{
  const bad = registerHooks({ resolve: r1 });
  resolveHooks.unshift(null);
  t('deregister past null', () => bad.deregister());
  resolveHooks.length = 0;
}

// resolveWithHooks
const conds = ['node', 'require'];
const defaultResolve = (spec, ctx) => {
  print('  defaultResolve', show(spec), show(ctx), ctx.conditions === conds);
  return { url: `file:///r/${spec}`, format: 'commonjs', extra: 1 };
};
t('resolve no hooks', () => ch.resolveWithHooks('a', 'file:///p.js', undefined, conds, defaultResolve));
t('resolve no hooks default not function', () => ch.resolveWithHooks('a', 'file:///p.js', undefined, conds, 5));
const reg = (hooks, f) => {
  const h = registerHooks(hooks);
  try {
    return f();
  } finally {
    h.deregister();
  }
};
t('resolve passthrough', () => reg({ resolve(spec, ctx, next) {
  print('  hook', show(spec), show(ctx), next.name, next.length, 'prototype' in next);
  return next(spec);
} }, () => ch.resolveWithHooks('b', undefined, { type: 'json' }, conds, defaultResolve)));
t('resolve merge context', () => reg({ resolve(spec, ctx, next) {
  const r = next(`${spec}!`, { parentURL: 'file:///other.js', added: true });
  print('  merged', show(ctx));
  return r;
} }, () => ch.resolveWithHooks('c', 'file:///p.js', undefined, conds, defaultResolve)));
t('resolve short circuit', () => reg({ resolve: () => ({ url: 'file:///x', shortCircuit: true, format: 'module' }) },
  () => ch.resolveWithHooks('d', 'file:///p.js', undefined, conds, defaultResolve)));
t('resolve no short circuit', () => reg({ resolve: () => ({ url: 'file:///x' }) },
  () => ch.resolveWithHooks('d', 'file:///p.js', undefined, conds, defaultResolve)));
t('resolve shortCircuit 0', () => reg({ resolve: () => ({ url: 'file:///x', shortCircuit: 0 }) },
  () => ch.resolveWithHooks('d', 'file:///p.js', undefined, conds, defaultResolve)));
t('resolve undefined result', () => reg({ resolve: () => undefined },
  () => ch.resolveWithHooks('d', 'file:///p.js', undefined, conds, defaultResolve)));
t('resolve default undefined', () => reg({ resolve: (s, c, n) => n(s) },
  () => ch.resolveWithHooks('d', 'file:///p.js', undefined, conds, () => undefined)));
t('resolve url number', () => reg({ resolve: () => ({ url: 5, shortCircuit: true }) },
  () => ch.resolveWithHooks('d', 'file:///p.js', undefined, conds, defaultResolve)));
t('resolve format number', () => reg({ resolve: () => ({ url: 'u', format: 5, shortCircuit: true }) },
  () => ch.resolveWithHooks('d', 'file:///p.js', undefined, conds, defaultResolve)));
t('resolve format empty', () => reg({ resolve: () => ({ url: 'u', format: '', importAttributes: 0, shortCircuit: true }) },
  () => ch.resolveWithHooks('d', 'file:///p.js', undefined, conds, defaultResolve)));
t('resolve attributes string', () => reg({ resolve: () => ({ url: 'u', importAttributes: 'x', shortCircuit: true }) },
  () => ch.resolveWithHooks('d', 'file:///p.js', undefined, conds, defaultResolve)));
t('resolve hook throws', () => reg({ resolve: () => { throw new Error('boom'); } },
  () => ch.resolveWithHooks('d', 'file:///p.js', undefined, conds, defaultResolve)));
t('resolve chain', () => {
  const a = registerHooks({ resolve: (s, c, n) => { print('  a', s); return n(`${s}a`); } });
  const b = registerHooks({ resolve: (s, c, n) => { print('  b', s); return n(`${s}b`); } });
  try {
    return ch.resolveWithHooks('e', 'file:///p.js', undefined, conds, defaultResolve);
  } finally {
    a.deregister();
    b.deregister();
  }
});
t('resolve chain inner throws', () => {
  const a = registerHooks({ resolve: () => { throw new Error('inner'); } });
  const b = registerHooks({ resolve: (s, c, n) => n(s) });
  try {
    return ch.resolveWithHooks('e', 'file:///p.js', undefined, conds, defaultResolve);
  } finally {
    a.deregister();
    b.deregister();
  }
});
t('resolve null hook', () => {
  resolveHooks.push(null);
  try {
    return ch.resolveWithHooks('e', 'file:///p.js', undefined, conds, defaultResolve);
  } finally {
    resolveHooks.length = 0;
  }
});
t('resolve getters', () => reg({ resolve: () => {
  const log = [];
  const res = { shortCircuit: true };
  for (const k of ['url', 'format', 'importAttributes']) Object.defineProperty(res, k, { get() { log.push(k); return k === 'url' ? 'u' : undefined; } });
  Object.defineProperty(res, 'shortCircuit', { get() { log.push('shortCircuit'); return true; } });
  queueMicrotask(() => print('  resolve getters', log.join(',')));
  return res;
} }, () => ch.resolveWithHooks('d', 'file:///p.js', undefined, conds, defaultResolve)));

// loadWithHooks
const defaultLoad = (url, ctx) => {
  print('  defaultLoad', show(url), show(ctx));
  return { source: 'src', format: ctx.format };
};
t('load no hooks', () => ch.loadWithHooks('file:///a.js', 'commonjs', undefined, conds, defaultLoad));
t('load passthrough', () => reg({ load(url, ctx, next) {
  print('  hook', show(url), show(ctx), next.name);
  return next(url, { format: 'module' });
} }, () => ch.loadWithHooks('file:///a.js', undefined, { type: 'json' }, conds, defaultLoad)));
for (const format of [undefined, 'module', 'commonjs', 'json', 'module-typescript', 'commonjs-typescript', 'typescript', 'wasm', 'builtin']) {
  t(`load buffer ${format}`, () => reg({ load: () => ({ source: Buffer.from('\ufeffbody'), format, shortCircuit: true }) },
    () => ch.loadWithHooks('file:///a.js', undefined, undefined, conds, defaultLoad)));
}
t('load arraybuffer', () => reg({ load: () => ({ source: new TextEncoder().encode('ab').buffer, format: 'module', shortCircuit: true }) },
  () => ch.loadWithHooks('file:///a.js', undefined, undefined, conds, defaultLoad)));
t('load uint16 view', () => reg({ load: () => ({ source: new Uint16Array([0x6968]), format: 'json', shortCircuit: true }) },
  () => ch.loadWithHooks('file:///a.js', undefined, undefined, conds, defaultLoad)));
t('load bad utf8', () => reg({ load: () => ({ source: new Uint8Array([0x61, 0xff, 0x62]), shortCircuit: true }) },
  () => ch.loadWithHooks('file:///a.js', undefined, undefined, conds, defaultLoad)));
t('load builtin null', () => reg({ load: (u, c, n) => n(u) },
  () => ch.loadWithHooks('node:fs', 'builtin', undefined, conds, () => ({ source: null, format: 'builtin' }))));
t('load source number', () => reg({ load: () => ({ source: 5, shortCircuit: true }) },
  () => ch.loadWithHooks('file:///a.js', undefined, undefined, conds, defaultLoad)));
t('load format number', () => reg({ load: () => ({ source: 's', format: 5, shortCircuit: true }) },
  () => ch.loadWithHooks('file:///a.js', undefined, undefined, conds, defaultLoad)));
t('load url number', () => reg({ load: (u, c, n) => n(7) },
  () => ch.loadWithHooks('file:///a.js', undefined, undefined, conds, () => ({ source: 'x' }))));
t('load url undefined', () => reg({ load: (u, c, n) => n() },
  () => ch.loadWithHooks('file:///a.js', undefined, undefined, conds, () => ({ source: 'x' }))));
t('load source getter', () => reg({ load: () => {
  let n = 0;
  return { get source() { n++; return n === 1 ? 's' : 7; }, shortCircuit: true };
} }, () => ch.loadWithHooks('file:///a.js', undefined, undefined, conds, defaultLoad)));
t('load no short circuit', () => reg({ load: () => ({ source: 's' }) },
  () => ch.loadWithHooks('file:///a.js', undefined, undefined, conds, defaultLoad)));
t('load default not function', () => reg({ load: (u, c, n) => n(u) },
  () => ch.loadWithHooks('file:///a.js', undefined, undefined, conds, 'nope')));
t('load hook not function', () => {
  const h = registerHooks({ load: l1 });
  loadHooks[0] = { load: 5 };
  try {
    return ch.loadWithHooks('file:///a.js', undefined, undefined, conds, defaultLoad);
  } finally {
    loadHooks.length = 0;
    h.deregister();
  }
});

// convertCJSFilenameToURL and convertURLToCJSFilename
const abs = win ? 'C:\\a b\\#x%.js' : '/a b/#x%.js';
for (const v of ['', undefined, null, 0, 'fs', 'node:fs', 'node:sqlite', abs, 'rel/x.js', 'file:///y']) {
  t(`toURL ${show(v)}`, () => ch.convertCJSFilenameToURL(v));
}
t('toURL number', () => ch.convertCJSFilenameToURL(5));
t('toURL object', () => ch.convertCJSFilenameToURL({}));
const fileURL = win ? 'file:///C:/a%20b/%23x%25.js' : 'file:///a%20b/%23x%25.js';
for (const v of ['', undefined, 'fs', 'node:fs', fileURL, 'https://x/y', 'rel', 5]) {
  t(`toFilename ${show(v)}`, () => ch.convertURLToCJSFilename(v));
}
t('toFilename host', () => ch.convertURLToCJSFilename('file://host/x'));
t('toFilename object', () => ch.convertURLToCJSFilename({ toString: () => 'file:///q' }));
