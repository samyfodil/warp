'use strict';
// node's internal/main/run_main_module running this file as the main module: the RegExp statics
// it resets before user code, process.argv[1] resolved to the file's absolute path, and the
// frames down to its Module.runMain call. It runs as the main module (gen.js --process).
const statics = [RegExp.lastMatch, RegExp.input, RegExp.$1, RegExp.leftContext, RegExp.rightContext,
  RegExp.lastParen, RegExp['$+'], RegExp['$_']];
print('statics', JSON.stringify(statics));
print('argv1', process.argv[1] === __filename, require('path').isAbsolute(process.argv[1]));
// node 23's V8 names a static method's receiver Function, newer V8s (and warp) by the function's name.
const v8Name = (l) => l.replace(/^Function\.(?=\S+ (\[as \S+\] )?\(node:internal\/modules\/(cjs\/loader|run_main):)/, 'Module.');
const stack = String(new Error('x').stack).split('\n').slice(1).map((s) => v8Name(s.trim().slice(3)));
print('frames', stack.length, stack.slice(1).join(' | '));
print('main', require.main === module, module.id, module.loaded, process.mainModule === module);
