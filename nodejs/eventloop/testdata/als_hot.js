// AsyncLocalStorage in hot loops, which machine code runs: run, nested run, exit, getStore and
// enterWith, where AsyncContextFrame's current, set and exchange are the continuation-preserved
// data's native builtins; a throw inside run restores the store, and a promise reaction made inside
// run sees its store.
const { AsyncLocalStorage } = require('async_hooks');
const als = new AsyncLocalStorage();
const other = new AsyncLocalStorage();

let sum = 0, nested = 0, outside = 0, exited = 0, thrown = 0;
for (let i = 0; i < 3000; i++) {
  sum += als.run(i, () => als.getStore());
  nested += als.run(i, () => other.run(-i, () => als.getStore() + other.getStore()));
  if (als.getStore() === undefined) outside++;
  exited += als.run(i, () => als.exit(() => als.getStore() === undefined ? 1 : 0));
  try {
    als.run(i, () => { throw new Error('x' + i); });
  } catch (e) {
    if (als.getStore() === undefined && e.message === 'x' + i) thrown++;
  }
}
console.log('run', sum, 'nested', nested, 'outside', outside, 'exit', exited, 'throw', thrown);

const seen = [];
for (let i = 0; i < 5; i++) als.run('p' + i, () => Promise.resolve().then(() => seen.push(als.getStore())));
als.enterWith('entered');
let entered = 0;
for (let i = 0; i < 2000; i++) if (als.run(i, () => als.getStore()) === i && als.getStore() === 'entered') entered++;
console.log('enterWith', entered, als.getStore());
setTimeout(() => console.log('reactions', seen.join(','), 'timer store', als.getStore()), 1);
