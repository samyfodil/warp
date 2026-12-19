'use strict';
// vm runs bounded by a timeout or broken by SIGINT (breakOnSigint): the error each ends with, a
// bound of an inner run caught by the code around it, an outer bound stopping an inner run, a stop
// no catch can swallow, the process's SIGINT listeners kept off during a run that breaks on SIGINT
// and back after it, and code running on afterwards. interruptSoon(ms) sends this process SIGINT
// after ms (the Go test offers it to the runtime as cmd/warp offers a real one).
const vm = require('vm');
const interruptSoon = globalThis.interruptSoon ?? ((ms) => require('child_process')
  .spawn('sh', ['-c', `sleep ${ms / 1000}; kill -INT ${process.pid}`], { stdio: 'ignore' }));
globalThis.vm = vm;

const t = (label, f) => {
  try {
    print(label, 'ok', f());
  } catch (e) {
    print(label, e?.name, e?.code, e?.message);
  }
};

t('this timeout', () => vm.runInThisContext('while (true);', { timeout: 20 }));
t('context timeout', () => vm.runInContext('while (true);', vm.createContext(), { timeout: 20 }));
t('script new context timeout', () => new vm.Script('for (;;) {}').runInNewContext({}, { timeout: 20 }));
t('no catch', () => vm.runInThisContext('try { while (true); } catch { "caught"; }', { timeout: 20 }));
t('inner caught', () => vm.runInThisContext(
  'try { vm.runInThisContext("while (true);", { timeout: 20 }); } catch (e) { "inner " + e.code }', { timeout: 5000 }));
t('outer stops inner', () => vm.runInThisContext('vm.runInThisContext("while (true);")', { timeout: 20 }));
t('outer stops bounded inner', () => vm.runInThisContext(
  'try { vm.runInThisContext("while (true);", { timeout: 5000 }); } catch (e) { "inner " + e.code }', { timeout: 20 }));
t('after', () => 1 + 1);

let heard = 0;
const listener = () => heard++;
process.on('SIGINT', listener);
interruptSoon(100);
t('sigint this', () => vm.runInThisContext('while (true);', { breakOnSigint: true }));
print('listeners', process.listenerCount('SIGINT'), process.listeners('SIGINT')[0] === listener, heard);
interruptSoon(100);
t('sigint context', () => new vm.Script('while (true);').runInContext(vm.createContext(), { breakOnSigint: true }));
interruptSoon(100);
t('sigint with timeout', () => vm.runInThisContext('while (true);', { breakOnSigint: true, timeout: 10000 }));
t('timeout with sigint', () => vm.runInThisContext('while (true);', { breakOnSigint: true, timeout: 20 }));
interruptSoon(100);
t('sigint inner', () => vm.runInThisContext(
  'try { vm.runInThisContext("while (true);", { breakOnSigint: true }); } catch (e) { "inner " + e.code }',
  { breakOnSigint: true }));
print('listeners after', process.listenerCount('SIGINT'), heard);
process.off('SIGINT', listener);
t('after sigint', () => 2 + 2);
