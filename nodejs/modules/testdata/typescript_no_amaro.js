// warp is a build of node without amaro: past stripTypeScriptTypes' validation, and in
// stripTypeScriptModuleTypes, internal/util's assertTypeScript throws ERR_NO_TYPESCRIPT where
// lib/internal/modules/typescript.js loads the parser. No official node records this (it has amaro):
// warp's test holds what node's source makes of it. An initializer getLazy ran that threw runs again.
const ts = globalThis.modulesTypescript;
const frames = (e) => {
  const out = [];
  for (const l of String(e && e.stack).split('\n').map((s) => s.trim()).filter((s) => s.startsWith('at '))) {
    if (!l.includes('node:')) {
      if (out.length) break;
      continue;
    }
    out.push(l.slice(3));
  }
  return out.join(' | ');
};
const t = (label, f) => {
  try {
    print(label, 'ok', String(f()));
  } catch (e) {
    print(label, `${e.name} [${e.code}]: ${e.message}`, '|', frames(e));
  }
};
print('amaro', process.versions.amaro);
t('strip', () => ts.stripTypeScriptTypes('const a: number = 1'));
t('strip again', () => ts.stripTypeScriptTypes('const a: number = 1', { mode: 'transform', sourceUrl: 'a.ts' }));
t('module', () => ts.stripTypeScriptModuleTypes('const a: number = 1', 'a.ts', false));
