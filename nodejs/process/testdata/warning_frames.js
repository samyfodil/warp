// process.emitWarning and internal/process/warning's emitWarningSync: the node frames of what each
// throws and of the warnings it makes. Under node it runs with --expose-internals; warp's test hands
// it the module.
const w = globalThis.internalWarning ?? require('internal/process/warning');
Error.stackTraceLimit = 50;
const frames = (e) => {
  const out = [];
  for (let l of String(e && e.stack).split('\n').map((s) => s.trim())) {
    if (!l.startsWith('at ')) continue;
    l = l.slice(3);
    if (/^(show|main) /.test(l) || /node:internal\/(timers|process\/task_queues|modules)/.test(l)) break;
    out.push(l.includes('node:') ? l : (/^(?:async |new )?(\S+) \(/.exec(l) || [, '<anonymous>'])[1]);
  }
  return out.join(' | ');
};
const head = (e) => String(e && e.stack).split('\n')[0];
const show = (label, f) => {
  try {
    f();
    print(label, 'ok');
  } catch (e) {
    print(label, head(e), '|', e && e.code, '|', frames(e));
  }
};
const tick = () => new Promise((resolve) => setImmediate(resolve));
const throwing = (key) => ({ get [key]() { throw new Error(key); } });
process.on('warning', (warning) => print('warning', warning.name, warning.code, warning.message, warning.detail, '|', frames(warning)));

function emitsFrom() { process.emitWarning('from a function'); }
function outer() { inner(); }
function inner() { process.emitWarning('trimmed', { ctor: inner }); }

async function main() {
  show('type', () => process.emitWarning('x', 5));
  show('code', () => process.emitWarning('x', 'T', 5));
  show('warning', () => process.emitWarning(5));
  for (const key of ['ctor', 'code', 'detail', 'type']) show('opts ' + key, () => process.emitWarning('x', throwing(key)));
  let reads = 0;
  show('opts detail again', () => process.emitWarning('x', { get detail() { if (reads++) throw new Error('detail again'); return 'd'; } }));
  const e = new Error('n');
  Object.defineProperty(e, 'name', { get() { throw new Error('name'); } });
  show('error name', () => process.emitWarning(e));
  show('as method', () => ({ x: process.emitWarning }).x(5));
  show('plain call', () => { const f = process.emitWarning; f(5); });

  emitsFrom();
  outer();
  process.emitWarning('ctor elsewhere', 'T', 'C', function elsewhere() {});
  process.emitWarning('ctor bad', 'T', 'C', 5);
  process.emitWarning('options', { type: 'Custom', code: 'OPT', detail: 'more' });
  process.emitWarning('code fn', 'T', emitsFrom);
  await tick();

  let n = 0;
  Object.defineProperty(process, 'noDeprecation', { get() { if (n++ === 1) throw new Error('noDeprecation again'); return false; }, configurable: true });
  show('noDeprecation again', () => process.emitWarning('x', 'DeprecationWarning'));
  Object.defineProperty(process, 'noDeprecation', { get() { throw new Error('noDeprecation'); }, configurable: true });
  show('noDeprecation', () => process.emitWarning('x', 'DeprecationWarning'));
  delete process.noDeprecation;
  Object.defineProperty(process, 'throwDeprecation', { get() { throw new Error('throwDeprecation'); }, configurable: true });
  show('throwDeprecation', () => process.emitWarning('x', 'DeprecationWarning'));
  delete process.throwDeprecation;
  const nextTick = process.nextTick;
  process.nextTick = function nextTick() { throw new Error('tick'); };
  show('tick', () => process.emitWarning('x'));
  process.throwDeprecation = true;
  show('throw tick', () => process.emitWarning('x', 'DeprecationWarning'));
  process.nextTick = nextTick;
  delete process.throwDeprecation;

  w.emitWarningSync('sync', 'T', 'S', 5);
  w.emitWarningSync('sync trimmed', 'T', undefined, main);
  const emit = process.emit;
  process.emit = function emit() { throw new Error('emit'); };
  show('sync emit', () => w.emitWarningSync('x', 'T'));
  process.emit = emit;
  print('exports', Object.keys(w).join(), w.onWarning === process.listeners('warning')[0], w.emitWarning === process.emitWarning);

  process.once('uncaughtException', (err) => print('uncaught', err.message, '|', frames(err)));
  const thrower = function thrower() { throw new Error('listener'); };
  process.on('warning', thrower);
  process.emitWarning('to a throwing listener');
  await tick();
  process.off('warning', thrower);
}

main().catch((e) => print('main failed', e && e.stack));
