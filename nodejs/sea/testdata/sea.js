// node:sea outside a single-executable application: its shape, isSea false, and the errors each
// getter throws, with node's frames.
const sea = require('node:sea');
const { builtinModules, isBuiltin } = require('module');
const shape = (f) => [f.name, f.length, typeof f.prototype, Object.getOwnPropertyNames(f).join('/')].join(':');
print(Object.keys(sea).join(), Object.values(sea).map(shape).join(' '));
print(sea.isSea(), require('node:sea') === sea, isBuiltin('node:sea'), isBuiltin('sea'), builtinModules.includes('node:sea'),
      builtinModules.includes('sea'));
for (const [f, args] of [['getAsset', ['k']], ['getAsset', [1]], ['getAsset', ['k', 1]], ['getAsset', ['k', 'utf8']],
  ['getRawAsset', ['k']], ['getRawAsset', [null]], ['getAssetAsBlob', ['k']], ['getAssetAsBlob', []]]) {
  try {
    sea[f](...args);
    print(f, 'returned');
  } catch (e) {
    print(f, args.length, e.name, e.code, e.message, e.stack.split('\n').slice(1, 3).join('|').split(__filename).join('FILE'));
  }
}
try {
  require('sea');
} catch (e) {
  print(e.code, e.message.split('\n')[0]);
}
const { getRawAsset } = sea;
try {
  getRawAsset('k');
} catch (e) {
  print(e.stack.split('\n')[1]);
}
