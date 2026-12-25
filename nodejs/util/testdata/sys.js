// sys, util under its old name: the same exports, a builtin by either name, and DEP0025 once.
process.on('warning', (w) => print('warning', w.name, w.code, w.message));
const sys = require('sys');
print(sys === require('util'), require('node:sys') === sys, require('sys') === sys);
const { builtinModules, isBuiltin } = require('module');
print(builtinModules.includes('sys'), isBuiltin('sys'), isBuiltin('node:sys'), builtinModules.includes('stream/consumers'));
setImmediate(() => print('after'));
