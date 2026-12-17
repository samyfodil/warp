// The loader's functions node assigns unnamed (Module._load = function (request, parent, isMain)
// {...}) show in a trace under the name V8 finds them by on their receiver; called on another
// object, they have none: "Object.<anonymous>".
const Module = require('module');
const v8Name = (l) => l.replace(/^at Function\./, 'at Module.');
const frames = (e) => e.stack.split('\n').map((l) => l.trim()).filter((l) => l.includes('cjs/loader')).slice(0, 3).map(v8Name).join(' | ');
const t = (label, f) => {
  try {
    print(label, 'ok', f());
  } catch (e) {
    print(label, e.code || e.message, '|', frames(e));
  }
};
const thrower = (name) => ({ get [name]() { throw new Error(name); }, id: 'x', children: [] });
t('require', () => module.require.call(thrower('filename'), 'fs'));
t('require on module', () => module.require(5));
t('_load', () => Module._load.call({}, 'x', thrower('path')));
t('_load on Module', () => Module._load('x', thrower('path')));
t('load', () => Module.prototype.load.call({}, '/nonexistent-warp/f.js'));
t('_compile', () => Module.prototype._compile.call({}, 'throw new Error("in")', 'f.js'));
t('_resolveFilename', () => Module._resolveFilename.call({}, 'nope-pkg', thrower('paths')));
t('_resolveLookupPaths', () => Module._resolveLookupPaths.call({}, 'nope-pkg', thrower('paths')));
// node reads the parent's id for wrapModuleLoad's labels and Module._load's debug arguments, made
// whether or not they print, and a load's id for its debug.
let reads = 0;
const counted = { get id() { reads++; return 'q'; }, filename: __filename, children: [] };
module.require.call(counted, 'fs');
print('id reads', reads);
t('id toString', () => module.require.call({ id: { toString() { throw new Error('ts'); } }, children: [] }, 'fs'));
reads = 0;
t('load id', () => Module.prototype.load.call({ get id() { reads++; return 'l'; } }, '/nonexistent-warp/f.js'));
print('load id reads', reads);
reads = 0;
print('lookup', JSON.stringify(Module._resolveLookupPaths('./x', { get id() { reads++; return 'r'; }, filename: '/a/b.js' })), reads);
