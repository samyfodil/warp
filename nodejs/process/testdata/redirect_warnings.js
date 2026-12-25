'use strict';
// --redirect-warnings (and NODE_REDIRECT_WARNINGS): warnings appended to the file, opened at the
// first one (a relative name against the working directory) and closed by an exit listener it adds;
// a file that cannot be opened has the warning written to stderr instead. (--diagnostic-dir alone is
// redirect_warnings_diag.js's: node opens the directory's own path as the file.)
const fs = require('fs');
const path = require('path');
const { spawnSync } = require('child_process');
const script = path.join(TMP, 'warn.js');
fs.writeFileSync(script, `
const before = process.listenerCount('exit');
process.emitWarning('first');
process.emitWarning('old', 'DeprecationWarning', 'DEP0999');
process.nextTick(() => {
  console.log('exit listeners', before, process.listenerCount('exit'));
  process.emitWarning('later', { code: 'X1', detail: 'some detail' });
});
`);
let runs = 0;
const run = (label, args, env = {}, setup = () => {}) => {
  const dir = path.join(TMP, `r${++runs}`);
  fs.mkdirSync(dir);
  setup(dir);
  const c = spawnSync(process.execPath, [...args, script], { cwd: dir, encoding: 'utf8', env: { ...process.env, ...env } });
  const clean = (s) => s.split(TMP).join('<TMP>').replace(/\((\w+):\d+\)/g, '($1:PID)').replace(/`[^ `]+ --trace/g, '`<argv0> --trace');
  print(label, 'status', c.status);
  for (const l of c.stdout.trimEnd().split('\n')) if (l) print('  out |', clean(l));
  for (const l of c.stderr.trimEnd().split('\n')) if (l) print('  err |', clean(l));
  const walk = (d) => {
    for (const e of fs.readdirSync(d, { withFileTypes: true }).sort((a, b) => a.name < b.name ? -1 : 1)) {
      const p = path.join(d, e.name);
      if (e.isDirectory()) walk(p);
      else {
        // Each warning is an append of its own on the thread pool, which does not fix their order:
        // the warnings after what the file held are printed sorted.
        const text = fs.readFileSync(p, 'utf8');
        const at = text.indexOf('(node:');
        const sorted = at < 0 ? text : text.slice(0, at) + text.slice(at).split(/(?=\(node:)/).sort().join('');
        for (const l of sorted.split('\n')) print('  ' + path.relative(dir, p), '|', clean(l));
      }
    }
  };
  walk(dir);
};
run('to a file', [`--redirect-warnings=${path.join(TMP, 'r1', 'w.log')}`]);
run('relative', ['--redirect-warnings=w.log']);
run('from the environment', [], { NODE_REDIRECT_WARNINGS: 'env.log' });
run('cannot open', ['--redirect-warnings=no/such/dir/w.log']);
run('appends', ['--redirect-warnings=w.log'], {}, (dir) => fs.writeFileSync(path.join(dir, 'w.log'), 'kept\n'));
