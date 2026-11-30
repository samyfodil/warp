// console.log and friends format their arguments with util.format, as node's do: strings bare,
// everything else through util.inspect, a format string's specifiers first. log, info and debug
// write stdout; error and warn write stderr.
console.log(['a', 'b']);
console.log('plain string');
console.log('two', 'strings', 3, true, null, undefined, 10n, -0, Symbol('s'));
console.log({ a: 1, nested: { deep: { deeper: { deepest: 1 } } }, list: [1, 'two', [3, [4, [5]]]] });
console.log('obj:', { a: 1 }, 'arr:', [1, 2], 'map:', new Map([['k', 'v']]));
console.log('%s is %d years and %i days, %f%%', 'Bob', 42.5, 3.9, 1.25, 'extra', { x: 1 });
console.log('%o and %O', { f() {}, a: [1] }, { b: { c: { d: { e: 1 } } } });
console.log('%j', { json: [1, 'x'] }, '%s');
console.log('%c styled', 'color: red');
console.log();
console.log('');
console.log(new Set([1, 2]), new Uint8Array([1, 2]), Buffer.from('hi'), Promise.resolve('done'));
console.log(function named() {}, class K {}, () => {}, new (class Inst { constructor() { this.v = 1; } })());
const circ = { name: 'c' };
circ.me = circ;
console.log('circular', circ);
console.log(Array.from({ length: 30 }, (_, i) => i * 3));
console.log({ key1: 'a fairly long string value', key2: 'another fairly long string value', key3: [1, 2, 3] });
console.log('multi\nline', 'string');
console.info('info', { level: 'info' });
console.debug('debug', ['d']);
console.error('error', { level: 'error' }, [1, 2]);
console.warn('warn %s', 'formatted', new Map([[1, { deep: { deeper: {} } }]]));
const err = new Error('logged error');
err.stack = 'Error: logged error\n    at somewhere (file.js:1:1)';
err.code = 'E_LOGGED';
console.error(err);
console.log('%s', err.message, { err: 'as prop' });
console.log(null, undefined, NaN, [undefined, null], { u: undefined });
console.log(new Date(0), /x/g, new Error('no').message);
console.log(Object.create(null), Object.assign(Object.create(null), { a: 1 }));
print('print still works');
console.log('after print');
