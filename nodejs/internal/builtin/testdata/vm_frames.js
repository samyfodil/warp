'use strict';
// vm's JS as scripts see it: the exports' shapes, Script's and each function's checks with node's
// frames, the order options are read in, the contexts' options, compileFunction, measureMemory's
// checks, and runs that break on SIGINT.
const vm = require('vm');

const frames = (stack) => String(stack).split('\n').slice(1)
  .filter((l) => /node:(vm|internal\/vm)\b/.test(l))
  .map((l) => l.trim()).join(' | ');
const t = (label, f) => {
  try {
    print(label, 'ok', f());
  } catch (e) {
    print(label, e?.name, e?.code, e?.message, '|', frames(e?.stack));
  }
};
const fn = (v) => `${v.name}/${v.length}/${typeof v.prototype}`;
const spy = (o, label = 'get') => new Proxy(o, {
  get(target, k, recv) {
    print(label, typeof k === 'symbol' ? `[${k.description}]` : k);
    return Reflect.get(target, k, recv);
  },
  ownKeys(target) {
    print('ownKeys');
    return Reflect.ownKeys(target);
  },
});
process.on('warning', (w) => print('warning', w.name, w.message));

for (const k of Object.keys(vm)) {
  const d = Object.getOwnPropertyDescriptor(vm, k);
  print('export', k, typeof d.value, typeof d.value === 'function' ? fn(d.value) : '', d.enumerable, d.writable);
}
print('constants', Object.isFrozen(vm.constants), Object.getPrototypeOf(vm.constants),
  Reflect.ownKeys(vm.constants).map((k) => `${k}:${typeof vm.constants[k]}:${vm.constants[k].description}`).join(' '));
const Base = Object.getPrototypeOf(vm.Script);
print('Script', fn(vm.Script), Base.name, Reflect.ownKeys(vm.Script.prototype).map((k) => {
  const d = Object.getOwnPropertyDescriptor(vm.Script.prototype, k);
  return `${String(k)}:${typeof d.value === 'function' ? fn(d.value) : d.value}:${d.enumerable}`;
}).join(' '));

t('isContext 1', () => vm.isContext(1));
t('isContext null', () => vm.isContext(null));
t('isContext array', () => vm.isContext([]));
t('isContext ctx', () => vm.isContext(vm.createContext()));

t('Script call', () => vm.Script('1'));
t('Script symbol', () => new vm.Script(Symbol('s')));
t('Script object code', () => new vm.Script({ toString() { print('toString'); return '41 + 1'; } }).runInThisContext());
t('Script options 5', () => new vm.Script('1', 5));
t('Script options null', () => new vm.Script('1', null));
t('Script string filename', () => new vm.Script('throw new Error("x")', 'file.js').runInThisContext());
t('Script reads', () => new vm.Script('1', spy({})).runInThisContext());
t('Script inherited', () => new vm.Script('1', Object.create({ filename: 1 })));
for (const [k, v] of [['filename', 1], ['lineOffset', 'x'], ['lineOffset', 2 ** 31], ['columnOffset', 1.5],
  ['cachedData', 'x'], ['produceCachedData', 1], ['importModuleDynamically', 1]]) {
  t(`Script ${k} ${v}`, () => new vm.Script('1', { [k]: v }));
}
t('Script syntax', () => new vm.Script('(', { filename: 'syn.js' }));
t('Script offsets', () => new vm.Script('\n  throw new Error("off")', { filename: 'off.js', lineOffset: 3, columnOffset: 5 })
  .runInThisContext());
class Sub extends vm.Script {
  constructor(code) {
    super(code);
    this.sub = true;
  }
}
t('Script subclass', () => {
  const s = new Sub('7 * 6');
  return `${s.sub} ${s instanceof vm.Script} ${s.runInThisContext()}`;
});
t('Script default import', () => new vm.Script('1', {
  importModuleDynamically: vm.constants.USE_MAIN_CONTEXT_DEFAULT_LOADER,
}).runInThisContext());
t('Script import function', () => typeof new vm.Script('1', { importModuleDynamically() {} }));

const script = new vm.Script('typeof globalThis.x');
t('runInThisContext', () => script.runInThisContext());
t('runInThisContext options 5', () => script.runInThisContext(5));
t('runInThisContext reads', () => script.runInThisContext(spy({})));
for (const [k, v] of [['timeout', 'x'], ['timeout', 0], ['timeout', 2 ** 32], ['displayErrors', 1],
  ['breakOnSigint', 'x']]) {
  t(`runInThisContext ${k} ${v}`, () => script.runInThisContext({ [k]: v }));
}
t('runInThisContext timeout', () => new vm.Script('1').runInThisContext({ timeout: 1000 }));
t('runInContext {}', () => script.runInContext({}));
t('runInContext 1', () => script.runInContext(1));
const ctx = vm.createContext({ x: 1 });
t('runInContext', () => script.runInContext(ctx));
t('runInContext reads', () => script.runInContext(ctx, spy({})));
t('runInContext other', () => vm.Script.prototype.runInContext.call({}, ctx));
t('runInThisContext other', () => vm.Script.prototype.runInThisContext.call({}));
t('runInNewContext', () => new vm.Script('typeof y + typeof x').runInNewContext({ y: 1 }));
t('runInNewContext reads', () => new vm.Script('1').runInNewContext({}, spy({})));

for (const [k, v] of [['contextName', 1], ['contextOrigin', 1], ['contextCodeGeneration', 1],
  ['contextCodeGeneration', { strings: 1 }], ['contextCodeGeneration', { wasm: 1 }], ['microtaskMode', 1]]) {
  t(`runInNewContext ${k}`, () => vm.runInNewContext('1', {}, { [k]: v }));
}
t('runInNewContext codeGeneration', () => vm.runInNewContext('eval("1")', {}, { contextCodeGeneration: { strings: false } }));
t('runInNewContext codeGeneration reads', () => vm.runInNewContext('1', {}, { contextCodeGeneration: spy({}, 'cg') }));

t('createContext', () => vm.isContext(vm.createContext()));
t('createContext same', () => vm.createContext(ctx) === ctx);
t('createContext 1', () => vm.createContext(1));
t('createContext options 1', () => vm.createContext({}, 1));
t('createContext reads', () => vm.isContext(vm.createContext({}, spy({}))));
t('createContext codeGeneration reads', () => vm.isContext(vm.createContext({}, { codeGeneration: spy({}, 'cg') })));
for (const [k, v] of [['name', 1], ['origin', 1], ['codeGeneration', 1], ['codeGeneration', { strings: 1 }],
  ['codeGeneration', { wasm: 'x' }], ['microtaskMode', 'x'], ['importModuleDynamically', 'x']]) {
  t(`createContext ${k}`, () => vm.createContext({}, { [k]: v }));
}
t('createContext no strings', () => vm.runInContext('eval("1")', vm.createContext({}, { codeGeneration: { strings: false } })));
t('createContext afterEvaluate', () => vm.runInContext('Promise.resolve(1).then(() => { globalThis.done = 1 }); done',
  vm.createContext({ done: 0 }, { microtaskMode: 'afterEvaluate' })));
t('createContext DONT_CONTEXTIFY', () => {
  const g = vm.createContext(vm.constants.DONT_CONTEXTIFY);
  return `${vm.isContext(g)} ${typeof g.Array} ${vm.runInContext('typeof globalThis.Array', g)}`;
});

t('runInContext string', () => vm.runInContext('throw new Error("rc")', ctx, 'rc.js'));
t('runInContext {}', () => vm.runInContext('1', {}));
t('runInContext spread', () => vm.runInContext('x', ctx, spy({ filename: 'sp.js' })));
t('runInNewContext string', () => vm.runInNewContext('throw new Error("rn")', {}, 'rn.js'));
t('runInNewContext spread', () => vm.runInNewContext('z', { z: 3 }, spy({ filename: 'sp.js' })));
t('runInThisContext string', () => vm.runInThisContext('throw new Error("rt")', 'rt.js'));
t('runInThisContext value', () => vm.runInThisContext('1 + 1'));
t('createScript', () => vm.createScript('2').runInThisContext());

t('compileFunction', () => vm.compileFunction('return a + b', ['a', 'b'])(1, 2));
t('compileFunction code 1', () => vm.compileFunction(1));
t('compileFunction options 1', () => vm.compileFunction('', [], 1));
t('compileFunction params', () => vm.compileFunction('', 'a'));
t('compileFunction params 1', () => vm.compileFunction('', [1]));
t('compileFunction reads', () => typeof vm.compileFunction('', undefined, spy({})));
for (const [k, v] of [['filename', 1], ['columnOffset', 'x'], ['lineOffset', 1.5], ['cachedData', 1],
  ['produceCachedData', 'x'], ['parsingContext', {}], ['parsingContext', 1], ['contextExtensions', 1],
  ['contextExtensions', [{}, 1]], ['importModuleDynamically', 1]]) {
  t(`compileFunction ${k}`, () => vm.compileFunction('', [], { [k]: v }));
}
t('compileFunction extensions', () => vm.compileFunction('return e + 1', [], { contextExtensions: [{ e: 2 }] })());
t('compileFunction context', () => vm.compileFunction('return typeof x', [], { parsingContext: ctx })());
t('compileFunction filename', () => vm.compileFunction('throw new Error("cf")', [], { filename: 'cf.js' })());
t('compileFunction produce', () => {
  const f = vm.compileFunction('return 1', [], { produceCachedData: true });
  return `${typeof f.cachedDataProduced} ${f.name} ${f.length}`;
});

t('measureMemory 1', () => vm.measureMemory(1));
t('measureMemory mode', () => vm.measureMemory({ mode: 'x' }));
t('measureMemory execution', () => vm.measureMemory({ execution: 'x' }));
t('measureMemory reads', () => vm.measureMemory(spy({})) instanceof Promise);

const order = [];
const a = () => order.push('a');
const b = () => order.push('b');
process.on('SIGINT', a);
process.once('SIGINT', b);
process.on('newListener', (event, l) => {
  if (event === 'SIGINT') order.push(`new ${l === a ? 'a' : l === b ? 'b' : typeof l}`);
});
globalThis.count = () => process.listenerCount('SIGINT');
t('breakOnSigint', () => `${new vm.Script('count()').runInThisContext({ breakOnSigint: true })} ${count()}`);
t('breakOnSigint context', () => `${new vm.Script('count()').runInContext(vm.createContext({ count }), { breakOnSigint: true })} ${count()}`);
t('breakOnSigint throws', () => new vm.Script('throw new Error("in")').runInThisContext({ breakOnSigint: true }));
print('order', order.join(), count(), process.rawListeners('SIGINT').map((l) => l === a ? 'a' : l.listener === b ? 'once b' : '?').join());
process.removeAllListeners('SIGINT');
