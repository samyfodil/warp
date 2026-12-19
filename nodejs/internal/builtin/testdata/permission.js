'use strict';
// internal/process/permission: a frozen object of no prototype whose isEnabled is --permission's
// value and whose has validates its scope and reference and asks the permission binding, and the
// frames of the errors it throws. Under node it runs with --expose-internals; warp's test hands it
// the module.
const p = globalThis.permission ?? require('internal/process/permission');
// The frames up to the first of this file's, with its path as <file>.
const frames = (e) => {
  const out = [];
  for (const l of String(e && e.stack).split('\n').map((s) => s.trim())) {
    if (!l.startsWith('at ')) continue;
    const f = l.slice(3).split(__filename).join('<file>');
    out.push(f);
    if (f.includes('<file>')) break;
  }
  return out.join(' | ');
};
const shape = (f) => typeof f === 'function' ?
  [typeof f, JSON.stringify(f.name), f.length, Object.hasOwn(f, 'prototype')].join(' ') : typeof f;
print('proto', Object.getPrototypeOf(p), Object.isFrozen(p));
for (const k of Reflect.ownKeys(p)) print('export', k, shape(p[k]));
print('enabled', p.isEnabled(), p.isEnabled.call(undefined));
const fail = (label, f) => {
  try {
    print(label, 'ok', f());
  } catch (e) {
    print(label, e.name, e.code, e.message, '|', frames(e));
  }
};
fail('has fs', () => p.has('fs'));
fail('has path', () => p.has('fs.read', '/tmp'));
fail('has buffer', () => p.has('fs.read', Buffer.from('/tmp')));
fail('has null', () => p.has('child', null));
fail('unknown scope', () => p.has('nothing'));
fail('scope number', () => p.has(1));
fail('scope missing', () => p.has());
fail('reference number', () => p.has('fs', 1));
fail('reference url', () => p.has('fs', new URL('file:///tmp')));
fail('fake buffer', () => p.has('fs', Object.create(Buffer.prototype)));
fail('plain', () => { const { has } = p; return has(1); });
