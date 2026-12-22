'use strict';
// --disable-proto in children: Object.prototype.__proto__ deleted ("delete") or an accessor that
// throws ERR_PROTO_ACCESS ("throw") in each context node makes (the main one, a vm context's, a
// worker's), a literal's __proto__ still setting the prototype; the mode from NODE_OPTIONS, and one
// that is neither.
const fs = require('fs');
const path = require('path');
const { spawnSync } = require('child_process');
const script = path.join(TMP, 'proto.js');
fs.writeFileSync(script, `
const d = Object.getOwnPropertyDescriptor(Object.prototype, '__proto__');
console.log('descriptor', d && Object.keys(d).join(), d && typeof d.get, d && d.get === d.set, d && JSON.stringify(d.get.name), d && d.get.length);
try {
  console.log('read', ({}).__proto__ === Object.prototype);
} catch (e) {
  console.log('read throws', e.name, e.code, e.message, Object.keys(e).join(), e instanceof Error);
}
try {
  const o = {};
  o.__proto__ = null;
  console.log('write', Object.getPrototypeOf(o) === Object.prototype, Object.keys(o).join());
} catch (e) {
  console.log('write throws', e.code);
}
console.log('literal', Object.getPrototypeOf({ __proto__: null }));
const vm = require('vm');
console.log('vm', vm.runInNewContext("typeof Object.getOwnPropertyDescriptor(Object.prototype, '__proto__')"),
  vm.runInNewContext("try { ({}).__proto__; 'read' } catch (e) { e.code + ' ' + (e instanceof Error) }"));
const { Worker } = require('worker_threads');
new Worker("console.log('worker', typeof Object.getOwnPropertyDescriptor(Object.prototype, '__proto__'))", { eval: true });
`);
const run = (label, args, env = {}) => {
  const c = spawnSync(process.execPath, [...args, script], { encoding: 'utf8', env: { ...process.env, ...env } });
  print(label, 'status', c.status);
  for (const l of (c.stdout + c.stderr).trimEnd().split('\n')) if (l) print('  |', l.split(process.execPath).join('<exec>'));
};
run('none', []);
run('delete', ['--disable-proto=delete']);
run('throw', ['--disable-proto=throw']);
run('from NODE_OPTIONS', [], { NODE_OPTIONS: '--disable-proto=delete' });
run('neither', ['--disable-proto=bogus']);
