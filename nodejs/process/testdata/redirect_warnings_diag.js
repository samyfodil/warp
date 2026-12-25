'use strict';
// --diagnostic-dir without --redirect-warnings: where a warning goes, and the files the child left.
const fs = require('fs');
const path = require('path');
const { spawnSync } = require('child_process');
const dir = path.join(TMP, 'run');
fs.mkdirSync(dir);
const c = spawnSync(process.execPath, ['--diagnostic-dir=diag', '-e', 'process.emitWarning("first")'], { cwd: dir, encoding: 'utf8' });
print('status', c.status, 'stderr', JSON.stringify(c.stderr.split('\n')[0].replace(/:\d+\)/, ':PID)')));
print('files', JSON.stringify(fs.readdirSync(dir)));
