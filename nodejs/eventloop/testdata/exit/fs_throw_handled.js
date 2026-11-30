// An I/O callback that throws: no checkpoint after it; its tick runs after the next I/O callback of
// the same poll phase. (Both requests finish during the busy wait, so both callbacks are due in the
// first poll phase; whichever runs first throws.)
const fs = require('fs');
process.on('uncaughtException', (e, o) => print('caught', e.message, o));
let first = true;
function cb() {
  if (first) {
    first = false;
    process.nextTick(() => print('tick'));
    throw new Error('fs');
  }
  print('fs 2');
}
fs.stat(__filename, cb);
fs.stat(__filename, cb);
const start = Date.now();
while (Date.now() - start < 100);
