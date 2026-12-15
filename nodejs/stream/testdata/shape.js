// The stream module's functions as node's lib leaves them: every export, every class's statics and
// prototype, with each property's attributes and each function's name, length, own keys and
// whether it constructs (node's prototype methods are function expressions; its async and
// shorthand methods are not constructors).
const stream = require('stream');

function isConstructor(f) {
  try {
    Reflect.construct(String, [], f);
    return true;
  } catch {
    return false;
  }
}

function shape(v) {
  if (typeof v !== 'function') return v === null ? 'null' : typeof v;
  const keys = Reflect.ownKeys(v).map(String).join(',');
  return `fn ${JSON.stringify(v.name)}/${v.length}${isConstructor(v) ? ' new' : ''} [${keys}]`;
}

function describe(o, k) {
  const d = Object.getOwnPropertyDescriptor(o, k);
  const attrs = `${d.enumerable ? 'e' : '-'}${'value' in d ? (d.writable ? 'w' : '-') : ''}${d.configurable ? 'c' : '-'}`;
  if ('value' in d) return `${String(k)} ${attrs} ${shape(d.value)}`;
  return `${String(k)} ${attrs} get ${shape(d.get)} set ${shape(d.set)}`;
}

const all = (o, skip = new Set()) => Reflect.ownKeys(o).filter((k) => !skip.has(String(k))).map((k) => describe(o, k));

// Node keeps these fields as own properties of each state; warp keeps them in Go behind accessors
// on the state prototypes, with an inspect.custom that shows them as node's inspect does
// (docs/78-node-streams.md). Neither node's prototypes nor anything else here has these keys.
const goStateFields = new Set(['highWaterMark', 'length', 'bufferIndex', 'buffer', 'pipes', 'awaitDrainWriters',
  'corked', 'onwrite', 'writelen', 'bufferedIndex', 'pendingcb', 'Symbol(kState)', 'Symbol(kBufferedValue)',
  'Symbol(nodejs.util.inspect.custom)']);

print('stream', shape(stream));
for (const line of all(stream)) print(' ', line);
const classes = {
  Stream: stream.Stream, Readable: stream.Readable, Writable: stream.Writable, Duplex: stream.Duplex,
  Transform: stream.Transform, PassThrough: stream.PassThrough,
  ReadableState: stream.Readable.ReadableState, WritableState: stream.Writable.WritableState,
};
for (const [name, C] of Object.entries(classes)) {
  print(name, 'statics');
  for (const line of all(C)) print(' ', line);
  print(name, 'prototype', Object.getPrototypeOf(C.prototype)?.constructor?.name);
  for (const line of all(C.prototype, name.endsWith('State') ? goStateFields : undefined)) print(' ', line);
}
