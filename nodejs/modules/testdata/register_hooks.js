// module.registerHooks through require: the CommonJS loader resolves and loads through the hooks
// of internal/modules/customization_hooks, builtins included, until they are deregistered.
const Module = require('module');
const seen = [];
const where = (url) => (url.startsWith('node:') || url.startsWith('virtual:') ? url : `file:${url.slice(url.lastIndexOf('/') + 1)}`);
const hooks = Module.registerHooks({
  resolve(specifier, context, next) {
    if (specifier.startsWith('virtual:')) {
      seen.push(`resolve ${specifier} short ${context.conditions.constructor.name} ${[...context.conditions].join('+')}`);
      return { url: specifier, format: specifier.endsWith('.json') ? 'json' : 'commonjs', shortCircuit: true };
    }
    const r = next(specifier, context);
    seen.push(`resolve ${specifier} -> ${where(r.url)} ${r.format}`);
    return r;
  },
  load(url, context, next) {
    if (url === 'virtual:a') {
      seen.push(`load ${url} short ${context.format}`);
      return { source: Buffer.from('﻿module.exports = `virtual a, ${typeof require}, ${__filename}`;'), format: 'commonjs', shortCircuit: true };
    }
    if (url === 'virtual:data.json') {
      return { source: new TextEncoder().encode('{"k": [1, 2]}'), format: 'json', shortCircuit: true };
    }
    const r = next(url, context);
    seen.push(`load ${where(url)} ${context.format} -> ${r.format} ${r.source === null ? 'null' : typeof r.source}`);
    return r;
  },
});
print(require('virtual:a'));
print(JSON.stringify(require('virtual:data.json')));
print(typeof require('node:os').cpus, typeof require('path').join);
print(require('./register_hooks_dep.js'));
print(require('virtual:a') === require('virtual:a'));
print(seen.join('\n'));
seen.length = 0;
hooks.deregister();
try {
  require('virtual:b');
} catch (e) {
  print(e.code, seen.length);
}
