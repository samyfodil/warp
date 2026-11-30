// The sync API: spawnSync's result (status, signal, output, stdout / stderr, pid, error), input,
// encoding, a missing command, a signal ending the child, timeout and killSignal, maxBuffer;
// execSync and execFileSync with their thrown errors (status, stdout, stderr) and stdio options.
const cp = require('child_process');

const show = (r) => JSON.stringify({
  status: r.status, signal: r.signal, stdout: r.stdout && String(r.stdout), stderr: r.stderr && String(r.stderr),
  output: r.output && r.output.map((o) => (o === null ? null : String(o))), pid: typeof r.pid, error: r.error && r.error.code,
});

print('spawnSync', show(cp.spawnSync('sh', ['-c', 'echo out; echo err >&2; exit 5'])));
const buf = cp.spawnSync('printf', ['xyz']);
print('buffers', Buffer.isBuffer(buf.stdout), Buffer.isBuffer(buf.stderr), buf.output.length, buf.output[0]);
print('encoding', show(cp.spawnSync('echo', ['enc'], { encoding: 'utf8' })), typeof cp.spawnSync('echo', ['x'], { encoding: 'utf8' }).stdout);
print('input', show(cp.spawnSync('tr', ['a-z', 'A-Z'], { input: 'make me loud\n' })));
print('input buffer', show(cp.spawnSync('wc', ['-c'], { input: Buffer.alloc(1000, 1) })).replace(/ +/g, ' '));
const missing = cp.spawnSync('definitely-not-a-command-warp', ['a']);
print('missing', show(missing), missing.error.syscall, missing.error.path, JSON.stringify(missing.error.spawnargs));
print('signaled', show(cp.spawnSync('sh', ['-c', 'kill -TERM $$'])));
const t0 = Date.now();
const timed = cp.spawnSync('sleep', ['5'], { timeout: 50 });
print('timeout', show(timed), Date.now() - t0 < 3000);
print('killSignal', show(cp.spawnSync('sleep', ['5'], { timeout: 50, killSignal: 'SIGKILL' })));
const over = cp.spawnSync('yes', { maxBuffer: 100 }); // never exits on its own: only the kill ends it
print('maxBuffer', over.error.code, over.status, over.signal, over.stdout.length > 100);
print('cwd', show(cp.spawnSync('pwd', { cwd: '/' })));
print('stdio ignore', show(cp.spawnSync('echo', ['gone'], { stdio: 'ignore' })));

print('execSync', JSON.stringify(String(cp.execSync('echo $((6 * 7))'))));
print('execSync encoding', JSON.stringify(cp.execSync('printf hi', { encoding: 'utf8' })));
print('execSync input', JSON.stringify(cp.execSync('cat', { input: 'piped in' }).toString()));
try {
  cp.execSync('echo partial; echo bad >&2; exit 9', { stdio: 'pipe' });
} catch (e) {
  print('execSync throws', e.status, e.signal, JSON.stringify(String(e.stdout)), JSON.stringify(String(e.stderr)),
        e.message.split('\n')[0], JSON.stringify(e.output.map((o) => o && String(o))));
}
print('execFileSync', JSON.stringify(cp.execFileSync('sh', ['-c', 'echo "$1"', 'x', 'arg one'], { encoding: 'utf8' })));
try {
  cp.execFileSync('definitely-not-a-command-warp');
} catch (e) {
  print('execFileSync missing', e.code, e.syscall, e.errno < 0);
}
try {
  cp.execFileSync('sh', ['-c', 'exit 3'], { stdio: 'pipe' });
} catch (e) {
  print('execFileSync status', e.status, e.message);
}
try {
  cp.spawnSync('echo', [], { stdio: ['pipe', 'pipe', 'pipe', 'ipc'] });
} catch (e) {
  print('sync ipc', e.code);
}
for (const bad of [[42], ['echo', 'x'], ['echo', [], { timeout: -1 }], ['echo', [], { maxBuffer: 'x' }]]) {
  try {
    cp.spawnSync(...bad);
    print('no throw', JSON.stringify(bad));
  } catch (e) {
    print('spawnSync throws', e.code);
  }
}
