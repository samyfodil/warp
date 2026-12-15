// The timers modules as scripts see them: timers' and timers/promises' exports, Timeout, Immediate
// and a timer list with their own keys and descriptors, util.inspect of each, the coercion of a
// Timeout to its id, the legacy enroll API, and the errors and warnings the setters give.
const util = require('util');
const timers = require('timers');
const tp = require('timers/promises');

const name = (k) => typeof k === 'symbol' ? `[${k.description}]` : k;
const fn = (f) => typeof f === 'function' ? `fn(${JSON.stringify(f.name)},${f.length},${'prototype' in f})` : typeof f;
const desc = (o, k) => {
  const d = Object.getOwnPropertyDescriptor(o, k);
  const flags = `${d.enumerable ? 'e' : '-'}${d.configurable ? 'c' : '-'}`;
  if ('value' in d) {
    const v = typeof d.value === 'function' ? fn(d.value) : d.value !== null && typeof d.value === 'object' ? typeof d.value : String(d.value);
    return `${name(k)}=${v} ${d.writable ? 'w' : '-'}${flags}`;
  }
  return `${name(k)}=get:${fn(d.get)} set:${fn(d.set)} ${flags}`;
};
const masked = new Set(['_idleStart', 'expiry', 'id', '[asyncId]', '[triggerId]']);
const shape = (label, o) => print(label, Reflect.ownKeys(o).map((k) => desc(o, k)).map((s) => masked.has(s.split('=')[0]) ? s.replace(/=-?\d+ /, '=N ') : s).join(' | '));
const clean = (s) => s.replace(/_idleStart: -?\d+/g, '_idleStart: N').replace(/\[Symbol\(asyncId\)\]: \d+/g, '[Symbol(asyncId)]: N')
  .replace(/\[Symbol\(triggerId\)\]: \d+/g, '[Symbol(triggerId)]: N').replace(/expiry: \d+/g, 'expiry: N').replace(/id: -\d+/g, 'id: N');

shape('timers', timers);
print('timers inspect', util.inspect(timers).replace(/\s+/g, ' '));
shape('timers.setTimeout', timers.setTimeout);
shape('timers.setImmediate', timers.setImmediate);
print('promisify', timers.setTimeout[util.promisify.custom] === tp.setTimeout, timers.setImmediate[util.promisify.custom] === tp.setImmediate,
  util.promisify(setTimeout) === tp.setTimeout, timers.promises === tp, setTimeout === timers.setTimeout, setImmediate === timers.setImmediate);
shape('timers/promises', tp);
// setInterval is a host function, not of the AsyncGeneratorFunction kind, so util.inspect and
// Object.prototype.toString name it a Function (docs/87); the rest of it is node's.
const fnKind = (s) => s.replace(/AsyncGeneratorFunction/g, 'Function');
print('tp inspect', fnKind(util.inspect(tp).replace(/\s+/g, ' ')));
print('scheduler', util.inspect(tp.scheduler), Object.prototype.toString.call(tp.scheduler), Reflect.ownKeys(tp.scheduler).map(name).join(','));
shape('Scheduler.prototype', Object.getPrototypeOf(tp.scheduler));
shape('Scheduler', Object.getPrototypeOf(tp.scheduler).constructor);
for (const f of [() => new (Object.getPrototypeOf(tp.scheduler).constructor)(), () => tp.scheduler.wait.call({}, 1), () => tp.scheduler.yield.call({})]) {
  try { f(); print('no throw'); } catch (e) { print('scheduler error', e.name, e.code, e.message); }
}
const it = tp.setInterval(1);
print('setInterval', fnKind(util.inspect(tp.setInterval)), fnKind(Object.prototype.toString.call(tp.setInterval)), util.inspect(it), Object.prototype.toString.call(it),
  typeof it.next, typeof it[Symbol.asyncIterator], Object.getPrototypeOf(it) === tp.setInterval.prototype);
it.return();

const t = setTimeout(() => {}, 1000);
const Timeout = t.constructor;
shape('Timeout', Timeout);
shape('Timeout.prototype', Timeout.prototype);
shape('timeout', t);
print('timeout inspect', clean(util.inspect(t)));
print('timeout nested', clean(util.inspect({ t }, { depth: 0 })), clean(util.inspect([t], { depth: 1 })));
print('timeout misc', Object.prototype.toString.call(t), String(Timeout).startsWith('class'), t.hasRef(), t.unref() === t, t.hasRef(), t.ref() === t, t.refresh() === t);
const list = t._idlePrev;
print('list', list === t._idleNext, list.constructor.name, list.msecs, typeof list.expiry, typeof list.id, list.priorityQueuePosition);
shape('list', list);
shape('TimersList.prototype', Object.getPrototypeOf(list));
print('list inspect', clean(util.inspect(list)));
const t2 = setTimeout(() => {}, 1000);
print('two', t._idlePrev === t2 || t._idleNext === t2, t2._idlePrev === list || t2._idleNext === list, list._idleNext === t2, list._idlePrev === t);
clearTimeout(t);
print('cleared', t._idleTimeout, t._idleNext, t._idlePrev, t._destroyed, t._onTimeout, list._idlePrev === t2, list._idleNext === t2);
print('cleared inspect', clean(util.inspect(t)));
clearTimeout(t2);

const iv = setInterval(() => {}, 50);
print('interval', iv._repeat, iv._idleTimeout, iv.constructor === Timeout, clean(util.inspect(iv)));
clearInterval(iv);
print('interval cleared', iv._repeat, iv._idleTimeout, iv._destroyed);

const im = setImmediate(() => {});
const Immediate = im.constructor;
shape('Immediate', Immediate);
shape('Immediate.prototype', Immediate.prototype);
shape('immediate', im);
print('immediate inspect', clean(util.inspect(im)));
print('immediate misc', im.hasRef(), im.unref() === im, im.hasRef(), im.ref() === im, im.hasRef());
const im2 = setImmediate((a, b) => {}, 1, 2);
print('immediates', im._idleNext === im2, im2._idlePrev === im, im._idlePrev, im2._idleNext, im2._argv);
clearImmediate(im);
print('immediate cleared', im._destroyed, im._onImmediate, im._idleNext, im._idlePrev, String(im[Object.getOwnPropertySymbols(im)[0]]));
print('immediate cleared inspect', clean(util.inspect(im)));
clearImmediate(im2);
clearImmediate(im2);
clearImmediate();
clearImmediate(null);
clearImmediate({});

const p = setTimeout(() => print('never'), 1000);
const id = +p;
print('primitive', typeof id, id === p[Object.getOwnPropertySymbols(p).find((s) => s.description === 'asyncId')], `${p}` === String(id),
  p[Object.getOwnPropertySymbols(p).find((s) => s.description === 'kHasPrimitive')]);
clearTimeout(String(id));
print('cleared by id', p._destroyed, p._onTimeout);
const q = setTimeout(() => print('q not cleared by unknown id'), 1);
clearTimeout(+q + 1000);
clearTimeout('nope');
clearTimeout({});
clearTimeout(null);
clearTimeout();
clearInterval(undefined);
const r = setTimeout(() => print('never r'), 1);
r.close();
print('closed', r._destroyed, r._onTimeout === null);
const s = setTimeout(() => print('never s'), 1);
s[Symbol.dispose]();
const si = setImmediate(() => print('never si'));
si[Symbol.dispose]();
print('disposed', s._destroyed, si._destroyed);

for (const [label, f] of [
  ['setTimeout', () => setTimeout('x')], ['setInterval', () => setInterval(null, 1)], ['setImmediate', () => setImmediate(1)],
  ['enroll', () => timers.enroll({}, -1)], ['enroll NaN', () => timers.enroll({}, NaN)], ['enroll string', () => timers.enroll({}, '1')],
]) {
  try { f(); print(label, 'no throw'); } catch (e) {
    print(label, e.name, e.code, e.message, e.stack.split('\n').slice(1, 4).map((l) => l.trim().replace(/(?:[A-Za-z]:)?[\\/]\S*[\\/]/, '')).join(' | '));
  }
}

process.on('warning', (w) => print('warning', w.name, w.code, w.message.replace(/\n/g, ' / ')));
const warned = [setTimeout(() => {}, 2 ** 31), setTimeout(() => {}, -5), setTimeout(() => {}, -6), setTimeout(() => {}, 'abc'),
  setTimeout(() => {}, NaN), setTimeout(() => {}, '10'), setTimeout(() => {}, 0), setTimeout(() => {}, 1.7), setTimeout(() => {}, true),
  setTimeout(() => {}, Infinity)];
print('durations', warned.map((w) => w._idleTimeout).join(','));
warned.forEach(clearTimeout);

const legacy = { _onTimeout() { print('legacy fired', this === legacy); } };
timers.enroll(legacy, 5);
print('enrolled', legacy._idleTimeout, legacy._idleNext === legacy, legacy._idlePrev === legacy);
timers.active(legacy);
print('active', legacy._idleTimeout, typeof legacy._idleStart, legacy._idleNext !== legacy, Object.getOwnPropertySymbols(legacy).map(name).join(','));
const legacy2 = { _onTimeout() { print('legacy2 fired'); } };
timers.enroll(legacy2, 3);
timers._unrefActive(legacy2);
timers.unenroll(legacy2);
print('unenrolled', legacy2._idleTimeout, legacy2._destroyed, legacy2._idleNext);
try { timers.enroll(legacy, 2 ** 32); } catch (e) { print('enroll big', e.code); }
print('enroll big', legacy._idleTimeout);
timers.enroll(legacy, 5);
timers.active(legacy);
setTimeout(() => print('done'), 30);
