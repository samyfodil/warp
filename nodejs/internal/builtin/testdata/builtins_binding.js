'use strict';
// internalBinding('builtins'): its members and their properties; config, the serialized config.gypi
// process.config is parsed from; builtinCategories, the ids that can and cannot be required, made
// afresh on every read; and getCacheUsage, what was compiled and what is in the startup snapshot.
// Under node it runs with --expose-internals; warp's test hands it internal/test/binding.
const { internalBinding } = globalThis.testBinding ?? require('internal/test/binding');
const b = internalBinding('builtins');
const sorted = (xs) => xs.every((x, i) => i === 0 || xs[i - 1] < x);

for (const k of Reflect.ownKeys(b)) {
  const d = Object.getOwnPropertyDescriptor(b, k);
  const v = d.value;
  print(k, 'get' in d ? 'accessor' : typeof v, d.writable, d.enumerable, d.configurable,
    typeof v === 'function' ? `${v.length} ${v.name} ${'prototype' in v}` : '');
}
print('fresh', b.natives === b.natives, b.builtinIds === b.builtinIds, b.builtinCategories === b.builtinCategories,
  b.config === b.config);

print('config', typeof b.config, b.config.startsWith('{ "target_defaults": '),
  JSON.stringify(JSON.parse(b.config)) === JSON.stringify(process.config));
for (const op of [() => { b.config = 'x'; }, () => delete b.config]) {
  try {
    op();
  } catch (e) {
    print('config', e.constructor.name, e.message);
  }
}
print('config kept', typeof b.config);

const ids = b.builtinIds;
const c = b.builtinCategories;
print('categories', Object.getPrototypeOf(c) === Object.prototype, Reflect.ownKeys(c));
for (const k of Reflect.ownKeys(c)) {
  const d = Object.getOwnPropertyDescriptor(c, k);
  print(k, Object.prototype.toString.call(d.value), d.writable, d.enumerable, d.configurable,
    sorted([...d.value]));
}
const { canBeRequired: can, cannotBeRequired: cannot } = c;
print('each id in one', ids.every((id) => can.has(id) !== cannot.has(id)),
  [...can].every((id) => ids.includes(id)), [...can].some((id) => cannot.has(id)));
for (const id of ['fs', 'sys', 'wasi', 'sqlite', 'quic', 'internal/test/binding', 'internal/bootstrap/realm',
  'internal/per_context/primordials', 'internal/per_context/domexception', 'internal/deps/cjs-module-lexer/lexer',
  'internal/util', 'internal/v8_prof_processor', 'internal/quic/quic', 'zlib', 'internal/url']) {
  print(id, can.has(id), cannot.has(id));
}
print('by prefix', [...can].filter((id) => /^internal\/(bootstrap|per_context|deps|main)\//.test(id)));
cannot.add('fs');
print('a fresh set', internalBinding('builtins').builtinCategories.cannotBeRequired.has('fs'), b.builtinCategories.cannotBeRequired.has('fs'));

require('zlib');
const u = b.getCacheUsage();
print('usage', Object.getPrototypeOf(u) === Object.prototype, Reflect.ownKeys(u));
for (const k of Reflect.ownKeys(u)) {
  const v = u[k];
  print(k, Object.prototype.toString.call(v), sorted([...v]));
}
const compiled = new Set([...u.compiledWithCache, ...u.compiledWithoutCache]);
print('zlib compiled', compiled.has('zlib'), u.compiledInSnapshot.includes('zlib'));
print('snapshot', u.compiledInSnapshot.includes('fs'), u.compiledInSnapshot.includes('buffer'),
  u.compiledInSnapshot.some((id) => compiled.has(id)), u.compiledInSnapshot.some((id) => id.startsWith('internal/per_context/')));
print('a fresh usage', b.getCacheUsage() !== u, b.getCacheUsage().compiledInSnapshot !== u.compiledInSnapshot);
print('hasCachedBuiltins', typeof b.hasCachedBuiltins());

// Every binding's exports is an instance of its own template's constructor, a function of no name;
// constants has no prototype, and builtins and permission are frozen.
const kinds = {};
for (const n of ['async_context_frame', 'async_wrap', 'block_list', 'buffer', 'builtins', 'cares_wrap', 'config',
  'constants', 'contextify', 'credentials', 'crypto', 'encoding_binding', 'errors', 'fs', 'heap_utils', 'http_parser',
  'icu', 'js_stream', 'messaging', 'mksnapshot', 'modules', 'module_wrap', 'options', 'os', 'performance',
  'permission', 'pipe_wrap', 'process_methods', 'process_wrap', 'serdes', 'signal_wrap', 'spawn_sync', 'stream_wrap',
  'string_decoder', 'symbols', 'task_queue', 'tcp_wrap', 'timers', 'tls_wrap', 'trace_events', 'tty_wrap', 'types',
  'udp_wrap', 'url', 'url_pattern', 'util', 'uv', 'v8', 'worker', 'zlib']) {
  const o = internalBinding(n);
  const p = Object.getPrototypeOf(o);
  let k = p === null ? 'null' : p === Object.prototype ? 'Object.prototype' :
    Reflect.ownKeys(p).join() === 'constructor' && Object.getPrototypeOf(p) === Object.prototype &&
      p.constructor.name === '' && p.constructor.prototype === p ? 'template' : 'other';
  if (Object.isFrozen(o)) k += ' frozen';
  (kinds[k] ??= []).push(n);
}
for (const [k, v] of Object.entries(kinds)) print(k, v.length, v.join(' '));
const fsProto = Object.getPrototypeOf(internalBinding('fs'));
print('own template', fsProto !== Object.getPrototypeOf(internalBinding('util')), Object.getPrototypeOf(b) !== fsProto);
print('template ctor', typeof fsProto.constructor, fsProto.constructor.length, Reflect.ownKeys(fsProto.constructor),
  JSON.stringify(Object.getOwnPropertyDescriptor(fsProto, 'constructor').enumerable));
print('binding text', Object.prototype.toString.call(internalBinding('fs')), String(internalBinding('fs')));
