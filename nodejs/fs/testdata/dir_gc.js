// Dirs collected while open (run by TestDirGC, gc() collecting between tasks): each directory
// closed with node's warning; a Dir closed before it was dropped closes nothing more.
'use strict';
const fs = require('fs');

let warnings = 0;
process.on('warning', (w) => {
  warnings++;
  print('warning', w.name, w.code, w.message);
});

(async () => {
  fs.opendirSync(__dirname);
  await fs.promises.opendir(__dirname);
  fs.opendirSync(__dirname).closeSync();
  for (let i = 0; i < 50 && warnings < 2; i++) {
    gc();
    await new Promise((r) => setTimeout(r, 10));
  }
  for (let i = 0; i < 5; i++) {
    gc();
    await new Promise((r) => setTimeout(r, 10));
  }
  print('warnings', warnings);
})();
