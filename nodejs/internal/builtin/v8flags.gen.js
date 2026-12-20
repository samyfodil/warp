// Writes v8flags_<arch>.json: the flags of the V8 the node running this embeds, as
// `node --v8-options` lists them (each with its type), which node hands V8 from its command line.
// The list depends on the build's target, so run it with the node release this layer ports on
// each architecture warp builds for:
//
//	node v8flags.gen.js > v8flags_amd64.json   (x64)
//	node v8flags.gen.js > v8flags_arm64.json   (arm64)
'use strict';
const { spawnSync } = require('child_process');
const out = spawnSync(process.execPath, ['--v8-options'], { encoding: 'utf8' }).stdout;
const lines = out.split('\n');
const flags = [];
for (let i = 0; i < lines.length; i++) {
  const m = /^  --(\S+) \(/.exec(lines[i]);
  if (!m) continue;
  for (let j = i + 1; j < lines.length; j++) {
    const t = /^\s+type: (\w+)\s/.exec(lines[j]);
    if (t) {
      flags.push([m[1], t[1]]);
      break;
    }
  }
}
process.stdout.write(JSON.stringify({ node: process.version, arch: process.arch, flags }) + '\n');
