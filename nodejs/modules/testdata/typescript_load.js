// TypeScript files the loaders strip: a .ts and a .cts required, a .mts imported, and the errors of
// one amaro refuses and one it cannot parse, with the loader frames above them.
const fs = require('fs');
const path = require('path');
const frames = (e) => {
  const out = [];
  for (const l of String(e && e.stack).split('\n').map((s) => s.trim()).filter((s) => s.startsWith('at '))) {
    if (!l.includes('(node:')) {
      if (out.length) break;
      continue;
    }
    out.push(l.slice(3));
  }
  return out.slice(0, 4).join(' | ');
};
const show = (label, e) => print(label, `${e.name} [${e.code}]: ${e.message}`, '|', frames(e));
process.on('warning', (w) => print('warning', w.name, w.message));
const file = (name, src) => {
  const p = path.join(TMP, name);
  fs.writeFileSync(p, src);
  return p;
};

const a = require(file('a.ts', 'const n: number = 2;\nexport interface I { x: string }\nmodule.exports = { n, t: typeof n };\n'));
print('a.ts', JSON.stringify(a));
const c = require(file('c.cts', 'const s: string = "cts";\nexports.s = s;\n'));
print('c.cts', JSON.stringify(c));
try {
  require(file('enum.ts', 'enum E { A }\n'));
} catch (e) {
  show('enum.ts', e);
}
try {
  require(file('bad.ts', 'let x: = 1;\n'));
} catch (e) {
  show('bad.ts', e);
}
import(require('url').pathToFileURL(file('m.mts', 'export const v: number = 3;\nexport type T = string;\n')).href).then(
  (m) => print('m.mts', JSON.stringify(m)),
  (e) => show('m.mts', e),
);
