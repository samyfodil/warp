// Writes v8flags_<arch>.json: the flags of the V8 the node running this embeds, in the order
// `node --v8-options` lists them, which node hands V8 from its command line. Each is
// [name, type, comment, value at the start, value once V8 is initialized], the values as V8's help
// prints them (the last only where V8::Initialize's implications changed it): `node --v8-options`'s
// and v8.setFlagsFromString('--help')'s. The list depends on the build's target, so run it with the
// node release this layer ports, on Linux, on each architecture warp builds for:
//
//	node v8flags.gen.js > v8flags_amd64.json   (x64)
//	node v8flags.gen.js > v8flags_arm64.json   (arm64)
'use strict';
const { spawnSync } = require('child_process');

function help(args) {
  const out = spawnSync(process.execPath, args, { encoding: 'utf8', maxBuffer: 1 << 26 }).stdout;
  const lines = out.split(/\r?\n/);
  const flags = [];
  for (let i = 0; i < lines.length; i++) {
    const m = /^  --(\S+) \((.*)\)$/.exec(lines[i]);
    if (!m) continue;
    const t = /^        type: (\w+)  default: (.*)$/.exec(lines[i + 1]);
    if (!t) throw new Error(`no type line after ${lines[i]}`);
    flags.push([m[1], t[1], m[2], t[2]]);
    i++;
  }
  return flags;
}

const start = help(['--v8-options']);
const init = help(['-e', 'require("v8").setFlagsFromString("--help")']);
if (init.length !== start.length) throw new Error('the two lists differ');
const flags = start.map((f, i) => {
  if (init[i][0] !== f[0]) throw new Error(`${f[0]} is ${init[i][0]} once initialized`);
  return init[i][3] === f[3] ? f : [...f, init[i][3]];
});
process.stdout.write(JSON.stringify({ node: process.version, arch: process.arch, flags }) + '\n');
