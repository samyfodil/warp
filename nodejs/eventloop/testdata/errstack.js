// An error's stack as node's V8 (12.4) has it: an own unnamed accessor, the error's first property,
// shared with Error.captureStackTrace; no stack on Error.prototype.
const e = new Error('x', { cause: 1 });
print(Object.getOwnPropertyNames(e).join(), Reflect.ownKeys(new TypeError()).join());
let t; try { null.x } catch (err) { t = err; } print(Reflect.ownKeys(t).join());
const a = new AggregateError([1], 'm'); print(Reflect.ownKeys(a).join());
class E extends Error { constructor() { super('s'); this.extra = 1; } } print(Reflect.ownKeys(new E()).join());
const d1 = Object.getOwnPropertyDescriptor(e, 'stack'), d2 = Object.getOwnPropertyDescriptor(new Error(), 'stack');
print(d1.get === d2.get, d1.set === d2.set, d1.get.name, d1.set.name, d1.enumerable, d1.configurable);
const o = {}; Error.captureStackTrace(o); const d3 = Object.getOwnPropertyDescriptor(o, 'stack'); print(d3.get === d1.get, Reflect.ownKeys(o).join());
print('stack' in Error.prototype, Object.getOwnPropertyDescriptor(Error.prototype, 'stack'));
e.stack = 'mine'; print(e.stack, Object.getOwnPropertyDescriptor(e, 'stack').get === d1.get);
const f = Object.create(new Error('p')); print(typeof f.stack, f.stack.split('\n')[0]);
