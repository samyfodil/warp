// Which promises count: an async function's, Promise.all's, a then or finally's derived promise;
// not one with a catch, or one whose rejection another promise adopted.
process.on('unhandledRejection', (r) => print('unh', r instanceof Error ? r.message : r));
async function f() { await null; throw new Error('async'); }
f();
Promise.all([Promise.reject(4), 1]);
Promise.reject(5).then(() => {});
Promise.reject(6).finally(() => print('finally'));
new Promise((_, rej) => rej(7)).catch(() => {});
Promise.resolve(Promise.reject(8)).catch(() => print('adopted then caught'));
(async () => { try { await Promise.reject(9); } catch { print('awaited and caught'); } })();
