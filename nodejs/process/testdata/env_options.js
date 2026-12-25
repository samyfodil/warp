'use strict';
// Options an Environment takes as it is made, and how node's process ends when its C++ gives up:
// --no-global-search-paths leaves Module.globalPaths empty (getEmbedderOptions().noGlobalSearchPaths),
// --no-force-async-hooks-checks turns the async id checks off (AsyncHooks::no_force_checks); a
// corrupted async id stack (FailWithCorruptedAsyncStack), a failed CHECK (Assert) and
// process.abort() (Abort) write their native and JavaScript stacks, and the process ends with code
// 1 or by SIGABRT. Each case runs as a child of this one; the native frames, whose addresses and
// symbols are the build's, are left out.
const fs = require('fs');
const path = require('path');
const { spawnSync } = require('child_process');
const nativeFrame = /^ ?\d+: 0x[0-9a-f]+ /;
// A child's title is its argv[0], which a CHECK's header starts with.
const title = spawnSync(process.execPath, ['-p', 'process.title'], { encoding: 'utf8' }).stdout.trim();
const run = (label, src, flags = []) => {
  const file = path.join(TMP, label + '.js');
  fs.writeFileSync(file, src);
  const c = spawnSync(process.execPath, [...flags, file], { encoding: 'utf8', env: { ...process.env, NODE_PATH: '' } });
  print(label, flags.join(' '), 'status', c.status, c.signal);
  print(c.stdout.trimEnd());
  const err = c.stderr.split(file).join('<file>').split(TMP).join('<TMP>').split(title + '[').join('<title>[')
    .replace(/\[\d+\]/g, '[PID]').replace(/\(node:\d+\)/g, '(node:PID)').trimEnd();
  if (err) for (const l of err.split('\n')) if (!nativeFrame.test(l)) print('  |', l);
};
const paths = `const Module = require('module');
console.log(Module.globalPaths.length, require.resolve.paths('x').length - module.paths.length);`;
run('paths', paths);
run('paths', paths, ['--no-global-search-paths']);
run('paths', paths, ['--global-search-paths']);
const internals = ['--expose-internals', '--no-deprecation'];
const pop = `const async_hooks = require('internal/async_hooks');
async_hooks.emitBefore(5, 1);
async_hooks.emitAfter(6);
console.log('popped');`;
run('pop', pop, internals);
run('pop', pop, [...internals, '--no-force-async-hooks-checks']);
run('pop', pop, [...internals, '--abort-on-uncaught-exception']);
const push = (id, trigger) => `const { internalBinding } = require('internal/test/binding');
const aw = internalBinding('async_wrap');
const async_hooks = require('internal/async_hooks');
const fields = aw.async_hook_fields, kStackLength = aw.constants.kStackLength;
async_hooks.pushAsyncContext(${id}, ${trigger}, {});
while (fields[kStackLength] * 2 < aw.async_ids_stack.length) async_hooks.pushAsyncContext(10 + fields[kStackLength], 1, {});
console.log('grown at', fields[kStackLength]);
async_hooks.emitBefore(${id}, ${trigger}, {});
console.log('pushed');`;
run('push', push(-2, 1), internals);
run('push', push(5, -3), internals);
run('push', push(-2, 1), [...internals, '--no-force-async-hooks-checks']);
run('abort', `console.log('aborting');
function aborts() { process.abort(); }
aborts();`);
const check = `const { internalBinding } = require('internal/test/binding');
internalBinding('performance').createELDHistogram(0);`;
run('check', check, internals);
run('check_titled', `process.title = 'zztitle';
${check}`, internals);
