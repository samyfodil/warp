// The modules that keep a stream class under its old name, and _stream_wrap, deprecated.
const stream = require('stream');
const { builtinModules, isBuiltin } = require('module');
for (const [id, name] of [['_stream_duplex', 'Duplex'], ['_stream_passthrough', 'PassThrough'],
  ['_stream_readable', 'Readable'], ['_stream_transform', 'Transform'], ['_stream_writable', 'Writable']]) {
  console.log(id, require(id) === stream[name], require(`node:${id}`) === stream[name], isBuiltin(id),
              builtinModules.includes(id));
}
process.on('warning', (w) => console.log('warning', w.name, w.code, w.message));
const wrap = require('_stream_wrap');
console.log(typeof wrap, wrap.name, require('node:_stream_wrap') === wrap, isBuiltin('_stream_wrap'),
            builtinModules.includes('_stream_wrap'));
setTimeout(() => console.log('again', require('_stream_wrap') === wrap));
