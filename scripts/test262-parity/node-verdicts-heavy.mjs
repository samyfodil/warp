// Subprocess-based Node runner for the module + async test262 tests the vm-context runner can't do
// (modules need a real .mjs with relative-import resolution; async needs the event loop + $DONE). Reads
// test relpaths from argv[2], prints "<verdict>\t<relpath>" (PASS|FAIL|SKIP). Runs each in a fresh `node`
// subprocess on a temp file written INTO the test's own directory (so relative imports/fixtures resolve).
import fs from 'fs';
import path from 'path';
import { execFileSync } from 'child_process';

const ROOT = process.env.TEST262_ROOT || '/tmp/test262';
const HARNESS = path.join(ROOT, 'harness');
const rels = fs.readFileSync(process.argv[2], 'utf8').split('\n').map(s => s.trim()).filter(Boolean);

const hcache = {};
const harness = n => (hcache[n] ??= fs.readFileSync(path.join(HARNESS, n), 'utf8'));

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

function assemble(src, fm, strict, isAsync) {
  let s = '';
  if (strict) s += '"use strict";\n';
  // print() is a test262 host function (doneprintHandle uses it); map it to stdout.
  s += 'globalThis.print = function(m){ process.stdout.write(String(m) + "\\n"); };\n';
  if (!fm.flags.includes('raw')) {
    s += harness('assert.js') + '\n' + harness('sta.js') + '\n';
    for (const inc of fm.includes) s += harness(inc) + '\n';
    if (isAsync && !fm.includes.includes('doneprintHandle.js')) s += harness('doneprintHandle.js') + '\n';
  }
  return s + src;
}

function runFile(dir, ext, code) {
  // unique temp file in the test's own directory so relative imports resolve
  const name = '__t262_' + Math.random().toString(36).slice(2) + ext;
  const fp = path.join(dir, name);
  fs.writeFileSync(fp, code);
  try {
    const out = execFileSync(process.execPath, [fp], { stdio: ['ignore', 'pipe', 'pipe'], timeout: 10000 });
    return { err: false, stdout: out.toString(), stderr: '' };
  } catch (e) {
    return { err: true, stdout: (e.stdout || '').toString(), stderr: ((e.stderr || '') + (e.message || '')).toString() };
  } finally {
    try { fs.unlinkSync(fp); } catch {}
  }
}

function verdictForMode(absdir, src, fm, strict, isModule, isAsync) {
  const ext = isModule ? '.mjs' : '.cjs';
  const code = assemble(src, fm, strict && !isModule, isAsync);
  const r = runFile(absdir, ext, code);
  if (isAsync) {
    if (fm.neg) return !r.err ? 'FAIL' : (new RegExp(fm.neg.type).test(r.stderr) ? 'PASS' : 'FAIL');
    if (r.stdout.includes('Test262:AsyncTestComplete') && !r.stdout.includes('Test262:AsyncTestFailure')) return 'PASS';
    return 'FAIL';
  }
  if (fm.neg) {
    if (!r.err) return 'FAIL';
    return new RegExp(fm.neg.type).test(r.stderr) ? 'PASS' : 'FAIL';
  }
  return r.err ? 'FAIL' : 'PASS';
}

function verdict(rel) {
  let src;
  const abs = path.join(ROOT, rel);
  try { src = fs.readFileSync(abs, 'utf8'); } catch { return 'SKIP'; }
  const fm = parseFM(src);
  const isModule = fm.flags.includes('module');
  const isAsync = fm.flags.includes('async');
  if (!isModule && !isAsync) return 'SKIP'; // not our department
  const absdir = path.dirname(abs);

  let modes;
  if (isModule) modes = [false];                 // modules are implicitly strict; single run
  else if (fm.flags.includes('onlyStrict')) modes = [true];
  else if (fm.flags.includes('noStrict') || fm.flags.includes('raw')) modes = [false];
  else modes = [false, true];

  for (const strict of modes) {
    if (verdictForMode(absdir, src, fm, strict, isModule, isAsync) !== 'PASS') return 'FAIL';
  }
  return 'PASS';
}

const out = [];
for (const rel of rels) {
  let v; try { v = verdict(rel); } catch { v = 'SKIP'; }
  out.push(v + '\t' + rel);
}
process.stdout.write(out.join('\n') + '\n');
