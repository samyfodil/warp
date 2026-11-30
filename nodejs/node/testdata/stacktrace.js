// V8's stack trace API: Error.prepareStackTrace and CallSites, formatting on first read and kept,
// Error.captureStackTrace's accessor, eval origins. (A frame's receiver is not compared.)
const here = (s) => String(s).split(__filename).join('F');

function sites(fn) {
  Error.prepareStackTrace = (e, cs) => cs;
  try {
    return fn();
  } finally {
    delete Error.prepareStackTrace;
  }
}
function named() { return new Error('n').stack; }
const cs = sites(named)[0];
print('named', cs.getFileName() === __filename, cs.getLineNumber(), cs.getColumnNumber(), cs.getFunctionName(),
  cs.isEval(), cs.isNative(), cs.isAsync(), cs.isPromiseAll(), cs.getPromiseIndex(), cs.getEvalOrigin(), here(cs),
  cs.getEnclosingLineNumber(), cs.getEnclosingColumnNumber(), typeof cs.getPosition(), cs.getScriptHash());
class K { constructor() { this.s = new Error().stack; } }
const ks = sites(() => new K().s)[0];
print('class', ks.getFunctionName(), ks.isConstructor(), here(ks));
const ev = sites(() => eval('new Error().stack'))[0];
print('eval', ev.isEval(), ev.getFunctionName(), ev.getFileName(), here(ev.getEvalOrigin()), here(ev));
const nf = sites(() => new Function('return new Error().stack')())[0];
print('Function', nf.isEval(), nf.getFunctionName(), here(nf.getEvalOrigin()));
try {
  cs.getFileName.call({});
} catch (e) {
  print('receiver', e.name);
}
print('proto', Object.getOwnPropertyNames(Object.getPrototypeOf(cs)).filter((k) => k !== 'constructor').sort().join());

const e = new Error('m');
e.name = 'Late';
print('first read', e.stack.split('\n')[0]);
e.name = 'Later';
print('kept', e.stack.split('\n')[0]);
const e2 = new Error('y');
Error.prepareStackTrace = (err, frames) => `custom ${err.message} ${frames.length > 0}`;
print('hook at read', e2.stack);
print('hook kept', (delete Error.prepareStackTrace, e2.stack));
Error.prepareStackTrace = (err) => ({ obj: err.message });
print('any value', JSON.stringify(new Error('v').stack));
Error.prepareStackTrace = (err) => `outer[${new Error('inner').stack.split('\n')[0]}]`;
print('nested', new Error('o').stack);
Error.prepareStackTrace = () => { throw new TypeError('hook threw'); };
try {
  new Error('t').stack;
} catch (x) {
  print('hook throws', x.message);
}
delete Error.prepareStackTrace;

const o = { name: 'A', message: 'm' };
Error.captureStackTrace(o);
o.name = 'B';
const d = Object.getOwnPropertyDescriptor(o, 'stack');
print('capture', o.stack.split('\n')[0], typeof d.get, typeof d.set, d.enumerable, d.configurable);
o.stack = 'replaced';
print('set', o.stack);
const p = {};
function ctorOpt() { Error.captureStackTrace(p, ctorOpt); }
(function outerFn() { ctorOpt(); })();
print('constructorOpt', p.stack.split('\n')[1].includes('outerFn'));
Error.stackTraceLimit = 0;
print('limit 0', JSON.stringify(new Error('z').stack));
Error.stackTraceLimit = 10;
