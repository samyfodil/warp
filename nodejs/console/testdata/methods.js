// The rest of node's console: groups, counts, timers, assert, dir, table, trace, the Console class
// over streams of its own, its options and errors, the diagnostics channels and V8's methods.
const { Console } = require('console');
const { Writable } = require('stream');
const dc = require('diagnostics_channel');

console.group('group 1');
console.log('inside\nmultiline');
console.group();
console.warn('deeper');
console.groupEnd();
console.groupCollapsed('collapsed');
console.info('in collapsed');
console.groupEnd();
console.groupEnd();
console.groupEnd();
console.log('outside');

console.count();
console.count();
console.count('x');
console.count(1);
console.countReset();
console.count();
console.countReset('nope');

console.assert(true, 'not printed');
console.assert(false, 'failed %s', 'here');
console.assert(false);
console.assert(0, { obj: 1 });

console.dir({ a: { b: { c: { d: 1 } } } }, { depth: 0 });
console.dir({ [Symbol.for('nodejs.util.inspect.custom')]() { return 'custom'; }, plain: 1 });
console.dirxml('dirxml', 1);

console.table([{ a: 1, b: 'y' }, { a: 'z', c: [1, 2, 3, 4] }]);
console.table([[1, 2], [3, 4]], ['0']);
console.table({ r1: 1, r2: { x: true } });
console.table(new Map([['k', { v: 1 }], [{ o: 1 }, 2]]));
console.table(new Set(['s', 2]));
console.table(new Map([[1, 2]]).entries());
console.table(new Set([1]).values());
console.table('not tabular');
console.table([]);
try { console.table([], 'bad'); } catch (e) { console.log(e.code, e.message); }

console.time('t');
console.time('t');
console.timeEnd('nope');
console.timeLog('nope');

const out = [];
const sink = (name) => new Writable({ write(chunk, enc, cb) { out.push(name + ':' + chunk); cb(); } });
const c = new Console({ stdout: sink('o'), stderr: sink('e'), groupIndentation: 4 });
c.log('to %s', 'stdout');
c.error('to stderr');
c.group('g');
c.log('indented');
c.groupEnd();
c._times.set('fake', [process.hrtime()[0] - 3725, process.hrtime()[1]]);
c.timeLog('fake', 'extra', 1);
c._times.set('min', [process.hrtime()[0] - 61, process.hrtime()[1]]);
c.timeEnd('min');
c._times.set('sec', [process.hrtime()[0] - 2, process.hrtime()[1]]);
c.timeEnd('sec');
c.time('ms');
c.timeEnd('ms');
c.trace('traced %d', 5);
console.log(out.map((s) => s.replace(/\d+\.\d+/g, 'N.N').replace(/:\d\d\./g, ':SS.').replace(/\n {4}at ([^\n]*)((\n {4}at [^\n]*)*)/, (m, first) => '\n    at ' + /([^/\\(\s]+:\d+:\d+)\)?$/.exec(first)[1])).join('|'));
console.log(c instanceof Console, console instanceof Console, {} instanceof Console, Object.keys(c).length, c.log.name, c.dir.length);
const c2 = Console(sink('x'));
c2.log('no new');
console.log(out.pop(), Object.getOwnPropertyNames(c2).includes('_stdout'));
const c3 = new Console({ stdout: sink('i'), inspectOptions: { depth: 0, breakLength: 20 } });
c3.log({ a: { b: 1 } }, ['long string one', 'long string two']);
console.log(JSON.stringify(out.pop()));
for (const bad of [
  () => new Console(),
  () => new Console({ stdout: {} }),
  () => new Console({ stdout: sink('a'), stderr: 5 }),
  () => new Console({ stdout: sink('a'), colorMode: 'yes' }),
  () => new Console({ stdout: sink('a'), groupIndentation: 1.5 }),
  () => new Console({ stdout: sink('a'), groupIndentation: 2000 }),
  () => new Console({ stdout: sink('a'), groupIndentation: '2' }),
  () => new Console({ stdout: sink('a'), inspectOptions: null }),
  () => new Console({ stdout: sink('a'), inspectOptions: { colors: true }, colorMode: true }),
]) {
  try { bad(); console.log('no throw'); } catch (e) { console.log(e.name, e.code, e.message); }
}
const strict = new Console({ stdout: { write() { throw new Error('write failed'); } }, ignoreErrors: false });
try { strict.log('x'); } catch (e) { console.log('ignoreErrors false:', e.message); }
const lax = new Console({ stdout: { write() { throw new Error('swallowed'); }, listenerCount() { return 1; }, removeListener() {} } });
lax.log('x');
console.log('lax survived');

const seen = [];
const onLog = (args) => seen.push(args.length);
dc.subscribe('console.log', onLog);
console.log('published', 1);
dc.unsubscribe('console.log', onLog);
console.log('seen', seen.join());

console.profile(); console.profileEnd(); console.timeStamp('ts');
const ctx = console.context('named');
ctx.log('context log is the inspector\'s');
console.log(typeof ctx.log, Object.keys(ctx).length, console.createTask('task').run(() => 'ran'));
console.log(require('console') === console, Object.prototype.toString.call(console), String(Object.getPrototypeOf(console)));
const vm = require('vm');
console.log(vm.runInNewContext('typeof console.log + Object.keys(console).length'));
console.trace('global trace %s', 'here');
