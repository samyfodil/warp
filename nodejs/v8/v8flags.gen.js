'use strict';
// Writes v8flags.txt, the flags V8 12.9 (node v23.11.1) accepts, one "name type" per line, from
// `node --v8-options`. Run with that node: node v8flags.gen.js
const { execFileSync } = require('child_process');
const fs = require('fs');
const path = require('path');

const out = execFileSync(process.execPath, ['--v8-options'], { encoding: 'utf8' });
const lines = out.split('\n');
const flags = [];
for (let i = 0; i < lines.length; i++) {
  const m = /^ {2}--([a-z0-9-]+) /.exec(lines[i]);
  if (!m) continue;
  const t = /^ {8}type: ([a-z0-9_]+)/.exec(lines[i + 1] || '');
  if (t) flags.push(`${m[1]} ${t[1]}`);
}
fs.writeFileSync(path.join(__dirname, 'v8flags.txt'), flags.join('\n') + '\n');
