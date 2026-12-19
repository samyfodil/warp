'use strict';
// internal/options: its exports, option values (read once, again after refreshOptions), the
// binding's info and embedder options (read once), the config file schema, and the warning
// NODE_TLS_REJECT_UNAUTHORIZED=0 gives once, with the node frames of what goes through them. Under
// node it runs with --expose-internals; warp's test hands it the module.
const o = globalThis.internalOptions ?? require('internal/options');
// The frames down to the first of this file's below a node frame, with its path as <file>.
const frames = (e) => {
  const out = [];
  let node = false;
  for (const l of String(e && e.stack).split('\n').map((s) => s.trim())) {
    if (!l.startsWith('at ')) continue;
    out.push(l.slice(3).split(__filename).join('<file>'));
    if (l.includes('(node:')) node = true;
    else if (node && l.includes(__filename)) break;
  }
  return out.join(' | ');
};
const shape = (f) => [typeof f, f.name, f.length, Object.hasOwn(f, 'prototype')].join(' ');
for (const k of Reflect.ownKeys(o)) print('export', k, shape(o[k]));

const get = o.getOptionValue;
for (const k of ['--conditions', '--no-deprecation', '--pending-deprecation', '--input-type',
  '--experimental-vm-modules', '--max-http-header-size', '--no-such-option', 'stack-trace-limit']) {
  print('value', k, JSON.stringify(get(k)));
}
print('symbol', get(Symbol('x')), 'number', get(1), 'none', get());
print('this', o.getOptionValue.call(undefined, '--conditions').length);
const conditions = get('--conditions');
print('same', conditions === get('--conditions'), Object.getPrototypeOf(conditions) === Array.prototype);
print('refresh', o.refreshOptions(), conditions === get('--conditions'));
try {
  get({ toString() { throw new Error('key'); } });
} catch (e) {
  print('key throws', e.message, '|', frames(e));
}

const info = o.getCLIOptionsInfo();
print('info', info === o.getCLIOptionsInfo(), Object.keys(info), info.options.constructor.name,
  info.aliases.constructor.name, info.options.size > 100, info.aliases.size > 10);
print('info option', JSON.stringify(info.options.get('--conditions')));
print('info alias', JSON.stringify(info.aliases.get('-C')));
const embedder = o.getEmbedderOptions();
print('embedder', embedder === o.getEmbedderOptions(), JSON.stringify(embedder));

const schema = o.generateConfigJsonSchema();
const nodeOptions = schema.properties.nodeOptions;
const proto = (v) => (Object.getPrototypeOf(v) === null ? 'null' : Object.getPrototypeOf(v) === Object.prototype ? 'Object' : 'other');
print('schema', schema === o.generateConfigJsonSchema(), proto(schema), proto(schema.properties),
  proto(nodeOptions), proto(nodeOptions.properties), Object.keys(schema), Object.keys(nodeOptions));
const names = Object.keys(nodeOptions.properties);
print('schema options', names.length, names.slice(0, 3), names.every((n, i) => i === 0 || names[i - 1] < n));
for (const n of names) {
  const v = nodeOptions.properties[n];
  if (proto(v) !== 'null' || (v.oneOf && v.oneOf.some((x) => proto(x) !== 'null'))) print('schema proto', n);
}
print('schema json', JSON.stringify(schema));

process.on('warning', (w) => print('warning', w.name, w.code, w.message, '|', frames(w)));
const before = process.env.NODE_TLS_REJECT_UNAUTHORIZED;
delete process.env.NODE_TLS_REJECT_UNAUTHORIZED;
print('allow unset', o.getAllowUnauthorized());
process.env.NODE_TLS_REJECT_UNAUTHORIZED = '1';
print('allow 1', o.getAllowUnauthorized());
process.env.NODE_TLS_REJECT_UNAUTHORIZED = '0';
print('allow 0', o.getAllowUnauthorized(), o.getAllowUnauthorized());
if (before === undefined) delete process.env.NODE_TLS_REJECT_UNAUTHORIZED;
else process.env.NODE_TLS_REJECT_UNAUTHORIZED = before;
