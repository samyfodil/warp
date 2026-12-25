'use strict';
// The reports a process writes of itself as it ends, run as children of this one: an uncaught Error
// with reportOnUncaughtException (the fatal text, the report's lines on stderr, the report's event,
// trigger and stack), an uncaught primitive and an uncaught object with a name and a message, and an
// uncaught exception the capture callback takes (no report).
const fs = require('fs');
const path = require('path');
const { spawnSync } = require('child_process');
const norm = (s) => String(s).split(TMP).join('<TMP>').replace(/\d{8}\.\d{6}\.\d+\.0\.\d{3}/g, '<stamp>');
const run = (label, src, name) => {
  const file = path.join(TMP, label + '.js');
  fs.writeFileSync(file, `process.report.directory = ${JSON.stringify(TMP)};
process.report.filename = ${JSON.stringify(name)};
${src}`);
  const c = spawnSync(process.execPath, [file], { encoding: 'utf8' });
  print(label, 'status', c.status, 'signal', c.signal);
  print(norm(c.stdout).trimEnd());
  for (const l of norm(c.stderr).split(file).join('<file>').split('\n')) print('  |', l);
  const out = path.join(TMP, name);
  if (!fs.existsSync(out)) {
    print('  no report');
    return;
  }
  const j = JSON.parse(fs.readFileSync(out, 'utf8'));
  print('  report', j.header.event, '/', j.header.trigger, '/', j.header.filename, '/', j.header.threadId);
  const s = j.javascriptStack;
  print('  stack', JSON.stringify(Object.keys(s)), s.message, '|', norm((s.stack ?? []).slice(0, 2).join(' | ')).split(file).join('<file>'),
    JSON.stringify(s.errorProperties));
};
run('uncaught', `process.report.reportOnUncaughtException = true;
function thrower() { throw new Error('boom'); }
thrower();`, 'u.json');
run('primitive', `process.report.reportOnUncaughtException = true;
throw 42;`, 'p.json');
run('named', `process.report.reportOnUncaughtException = true;
throw { name: 'Nm', message: 'msg' };`, 'n.json');
run('captured', `process.report.reportOnUncaughtException = true;
process.setUncaughtExceptionCaptureCallback((e) => console.log('captured', e.message));
throw new Error('taken');`, 'c.json');
