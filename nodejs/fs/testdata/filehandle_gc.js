// FileHandles collected while open (run by TestFileHandleGC, gc() collecting between tasks): each
// descriptor closed, its warning, and DEP0137 once.
'use strict';
const fs = require('fs');

let warnings = 0;
process.on('warning', (w) => {
  warnings++;
  print('warning', w.name, w.code, w.message.replace(/\d+/, 'N'));
});
async function openOne() { return (await fs.promises.open(__filename)).fd; }

(async () => {
  const fds = [await openOne(), await openOne()];
  for (let i = 0; i < 50 && warnings < 3; i++) {
    gc();
    await new Promise((r) => setTimeout(r, 10));
  }
  print(fds.map((fd) => { try { fs.fstatSync(fd); return 'open'; } catch (e) { return e.code; } }).join());
})();
