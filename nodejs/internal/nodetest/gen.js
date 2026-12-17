// node gen.js <case.js>: records the case's expected output. It runs the case under node with
// print() = console.log of the String()'d arguments, from the case's own directory, with TMP a fresh
// empty directory (removed afterwards), and writes what it printed to <case>.node.txt next to it.
//
// node gen.js --process <case.js>...: records cases that end the process (an uncaught exception,
// process.exit, an exit code). Each runs as its own node process, with the same print and TMP; what
// it printed goes to <case>.node.txt, and <case>.node.err gets "exit <code>" and then its stderr,
// with the case's directory written as $DIR (and its file URL as file://$DIR) and node's pid as $PID. Its stdin is a pipe carrying
// <case>.stdin when that file exists, and empty otherwise. Either mode runs node on UTC (TZ), as
// nodetest runs warp.
const path = require('path');
const fs = require('fs');
const os = require('os');

process.env.TZ = 'UTC';

if (process.argv[2] === '--process') {
  const cp = require('child_process');
  for (const arg of process.argv.slice(3)) {
    const file = path.resolve(arg);
    const tmp = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'nodetest-')));
    const prelude = path.join(tmp, 'prelude.js');
    fs.writeFileSync(prelude, `globalThis.print = (...a) => console.log(a.map(String).join(' '));\n` +
      `globalThis.TMP = ${JSON.stringify(path.join(tmp, 'tmp'))};\n`);
    fs.mkdirSync(path.join(tmp, 'tmp'));
    // <case>.stdin, when there is one, is what the case reads on stdin (a pipe); else stdin is empty.
    const stdinFile = file.replace(/\.js$/, '.stdin');
    const input = fs.existsSync(stdinFile) ? fs.readFileSync(stdinFile) : '';
    const r = cp.spawnSync(process.execPath, ['-r', prelude, file], { cwd: path.dirname(file), encoding: 'utf8', input });
    fs.rmSync(tmp, { recursive: true, force: true });
    const dir = path.dirname(file);
    const stderr = r.stderr.split(require('url').pathToFileURL(dir).href).join('file://$DIR').split(dir).join('$DIR')
      .replace(/\(node:\d+\)/g, '(node:$PID)');
    fs.writeFileSync(file.replace(/\.m?js$/, '.node.txt'), r.stdout);
    fs.writeFileSync(file.replace(/\.m?js$/, '.node.err'), `exit ${r.status}\n${stderr}`);
  }
  return;
}

const file = path.resolve(process.argv[2]);
const lines = [];
globalThis.print = (...a) => lines.push(a.map(String).join(' '));
globalThis.TMP = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'nodetest-')));
process.chdir(path.dirname(file));
process.on('exit', () => {
  fs.rmSync(globalThis.TMP, { recursive: true, force: true });
  fs.writeFileSync(file.replace(/\.m?js$/, '.node.txt'), lines.join('\n') + '\n');
});
// An ES module case (.mjs) is imported, so it may use top-level await.
if (file.endsWith('.mjs')) import(require('url').pathToFileURL(file).href);
else require(file);
