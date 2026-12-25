'use strict';
// internal/events/symbols: kFirstEventParam, its object and attributes, and that events.on takes
// it: with it set, each value the iterator yields is the event's first argument alone. Under node it
// runs with --expose-internals; warp's test hands it the module.
const s = globalThis.eventSymbols ?? require('internal/events/symbols');
print('proto', Object.getPrototypeOf(s) === Object.prototype, Object.isExtensible(s));
for (const k of Reflect.ownKeys(s)) {
  const d = Object.getOwnPropertyDescriptor(s, k);
  print(k, typeof d.value, String(d.value), d.value.description, d.writable, d.enumerable, d.configurable);
}
const { EventEmitter, on } = require('events');
const ee = new EventEmitter();
const first = on(ee, 'x', { [s.kFirstEventParam]: true });
const all = on(ee, 'x');
ee.emit('x', 1, 2);
Promise.all([first.next(), all.next()]).then(([a, b]) => print('on', JSON.stringify(a.value), JSON.stringify(b.value)));
