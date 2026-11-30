// Batched faithful-enough test262 runner: reads test relpaths (one per line) from argv[2], runs each in
// a fresh vm realm in THIS process, prints "<verdict>\t<relpath>" where verdict ∈ {PASS, FAIL, SKIP}.
// Faithful to: raw/onlyStrict/noStrict flags, negative (parse+runtime expected error), includes, both
// strict+sloppy modes for default tests. async ($DONE) and module tests are SKIP.
import fs from 'fs';
import vm from 'vm';
import path from 'path';

const ROOT = process.env.TEST262_ROOT || '/tmp/test262';
const HARNESS = path.join(ROOT, 'harness');
const listFile = process.argv[2];
const rels = fs.readFileSync(listFile, 'utf8').split('\n').map(s => s.trim()).filter(Boolean);

const harnessCache = {};
function harness(name) {
  if (!(name in harnessCache)) harnessCache[name] = fs.readFileSync(path.join(HARNESS, name), 'utf8');
  return harnessCache[name];
}

function parseFM(src) {
  const m = src.match(/\/\*---([\s\S]*?)---\*\//);
  const fm = m ? m[1] : '';
  const flags = (fm.match(/flags:\s*\[([^\]]*)\]/) || [, ''])[1].split(',').map(s => s.trim()).filter(Boolean);
  const includes = (fm.match(/includes:\s*\[([^\]]*)\]/) || [, ''])[1].split(',').map(s => s.trim()).filter(Boolean);
  let neg = null;
  const nm = fm.match(/negative:\s*\n\s*phase:\s*(\S+)\s*\n\s*type:\s*(\S+)/);
  if (nm) neg = { phase: nm[1], type: nm[2] };
  return { flags, includes, neg };
}

function assemble(src, fm, strict) {
  let s = strict ? '"use strict";\n' : '';
  if (!fm.flags.includes('raw')) {
    s += harness('assert.js') + '\n' + harness('sta.js') + '\n';
    for (const inc of fm.includes) s += harness(inc) + '\n';
  }
  return s + src;
}

// run one (source, mode) in a fresh realm; return {ok, errName}
function runOne(code, neg) {
  const ctx = vm.createContext({});
  try {
    vm.runInContext(code, ctx, { timeout: 5000, displayErrors: false });
    return { ok: true };
  } catch (e) {
    let name = '';
    try { name = (e && e.constructor && e.constructor.name) || String(e); } catch { name = 'Error'; }
    // SyntaxError from compile shows up here too
    if (e instanceof SyntaxError || (e && /SyntaxError/.test(String(e)))) name = 'SyntaxError';
    return { ok: false, errName: name, err: e };
  }
}

function verdict(rel) {
  let src;
  try { src = fs.readFileSync(path.join(ROOT, rel), 'utf8'); } catch { return 'SKIP'; }
  const fm = parseFM(src);
  if (fm.flags.includes('module') || fm.flags.includes('async') || fm.flags.includes('CanBlockIsFalse')) return 'SKIP';

  let modes;
  if (fm.flags.includes('onlyStrict')) modes = [true];
  else if (fm.flags.includes('noStrict') || fm.flags.includes('raw')) modes = [false];
  else modes = [false, true];

  for (const strict of modes) {
    const code = assemble(src, fm, strict);
    const r = runOne(code, fm.neg);
    if (fm.neg) {
      if (r.ok) return 'FAIL';                         // expected an error, none thrown
      if (!new RegExp(fm.neg.type).test(r.errName) && !(r.err && new RegExp(fm.neg.type).test(String(r.err)))) return 'FAIL';
    } else {
      if (!r.ok) return 'FAIL';                         // unexpected throw (Test262Error = assertion fail)
    }
  }
  return 'PASS';
}

const out = [];
for (const rel of rels) {
  let v;
  try { v = verdict(rel); } catch (e) { v = 'SKIP'; }
  out.push(v + '\t' + rel);
}
process.stdout.write(out.join('\n') + '\n');
