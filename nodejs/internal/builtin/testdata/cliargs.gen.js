// Records what node makes of command lines, for cliargs_test.go: run with the node warp follows
// (v23.11.1), `node cliargs.gen.js > cliargs.node.json`. Each case runs in a directory of its own
// holding its files, with an environment of PATH and the case's variables only. A run that gets
// to JavaScript runs probe.js, which prints process.execArgv, the option values (those that
// differ from a run without options) and what V8's flags show.
'use strict';
const { spawnSync } = require('child_process');
const fs = require('fs');
const os = require('os');
const path = require('path');

const probe = `
const { getOptionValue, getCLIOptionsInfo } = require('internal/options');
const options = {};
for (const name of getCLIOptionsInfo().options.keys()) options[name] = getOptionValue(name);
console.log(JSON.stringify({
  execArgv: process.execArgv,
  argv: process.argv.slice(2),
  options,
  env: { FOO: process.env.FOO ?? null, BAR: process.env.BAR ?? null },
  stackTraceLimit: Error.stackTraceLimit,
  gc: typeof gc === 'function',
}));
`;

const run = ['--expose-internals', 'probe.js', 'x'];
const files = { 'a.js': '', 'b.mjs': '' };
const cases = [
  { name: 'none', args: [] },
  { name: 'bools', args: ['--no-warnings', '--trace-warnings', '--no-deprecation'] },
  { name: 'require import', args: ['-r', './a.js', '--require=./a.js', '--import', './b.mjs'] },
  { name: 'underscores', args: ['--trace_warnings', '--no_deprecation'] },
  { name: 'conditions', args: ['--conditions=dev', '-C', 'prod'] },
  { name: 'inspect port', args: ['--inspect-port=0.0.0.0:9230'] },
  { name: 'inspect port host only', args: ['--inspect-port=[::1]'] },
  { name: 'debug port alias', args: ['--debug-port=9333'] },
  { name: 'inspect port low', args: ['--inspect-port=80'] },
  { name: 'inspect port junk', args: ['--inspect-port=a:b:c'] },
  { name: 'publish uid', args: ['--inspect-publish-uid=stderr,http'] },
  { name: 'publish uid bad', args: ['--inspect-publish-uid=stderr,ftp'] },
  { name: 'unknown', args: ['--unknown-flag'] },
  { name: 'unknown v8 style', args: ['--no-such-v8-flag=3'] },
  { name: 'missing value', args: ['--title'], tail: [] },
  { name: 'bad negation', args: ['--no-title'] },
  { name: 'negated bool', args: ['--no-experimental-require-module'] },
  { name: 'title', args: ['--title=foo bar'] },
  { name: 'per process', args: ['--v8-pool-size=4', '--zero-fill-buffers', '--secure-heap=0'] },
  { name: 'openssl ca both', args: ['--use-openssl-ca', '--use-bundled-ca'] },
  { name: 'secure heap', args: ['--secure-heap=3'] },
  { name: 'secure heap min', args: ['--secure-heap=64', '--secure-heap-min=3'] },
  { name: 'largepages', args: ['--use-largepages=maybe'] },
  { name: 'input type', args: ['--input-type=json'] },
  { name: 'security revert', args: ['--security-revert=CVE-2009-0000'] },
  { name: 'disable proto bad', args: ['--disable-proto=hide'] },
  { name: 'disable proto', args: ['--disable-proto=delete'] },
  { name: 'stack trace limit', args: ['--stack-trace-limit=5'] },
  { name: 'stack trace limit next arg', args: ['--stack-trace-limit', '7'] },
  { name: 'stack trace limit junk', args: ['--stack-trace-limit=lots'] },
  { name: 'v8 bool value', args: ['--expose-gc=maybe'] },
  { name: 'expose gc', args: ['--expose_gc'] },
  { name: 'max old space', args: ['--max-old-space-size=64', '--max-semi-space-size', '2'] },
  { name: 'abort on uncaught', args: ['--abort-on-uncaught-exception'] },
  { name: 'import attributes off', args: ['--no-harmony-import-attributes'] },
  { name: 'shadow realm', args: ['--experimental-shadow-realm'] },
  { name: 'transform types', args: ['--experimental-transform-types'] },
  { name: 'check watch', args: ['--check', '--watch'] },
  { name: 'eval', args: ['--expose-internals', '-e', "require('./probe.js')", 'y'], tail: [] },
  { name: 'print eval alias', args: ['--expose-internals', '-pe', "require('./probe.js')"], tail: [] },
  { name: 'terminator', args: ['--expose-internals', '--', 'probe.js', '--no-warnings'], tail: [] },
  { name: 'dash', args: ['--no-warnings', '-'], tail: [] },
  { name: 'version', args: ['--version'], tail: [] },
  { name: 'NODE_OPTIONS', args: [], env: { NODE_OPTIONS: '--require ./a.js --no-warnings  "--conditions=a b"' } },
  { name: 'NODE_OPTIONS v8', args: [], env: { NODE_OPTIONS: '--stack-trace-limit=3 --expose-gc' } },
  { name: 'NODE_OPTIONS per process', args: [], env: { NODE_OPTIONS: '--title=t --v8-pool-size=2' } },
  { name: 'NODE_OPTIONS eval', args: [], env: { NODE_OPTIONS: '--eval 1' } },
  { name: 'NODE_OPTIONS terminator', args: [], env: { NODE_OPTIONS: '--no-warnings -- x' } },
  { name: 'NODE_OPTIONS escape', args: [], env: { NODE_OPTIONS: '"--title=a\\' } },
  { name: 'NODE_OPTIONS quoted escape', args: [], env: { NODE_OPTIONS: '"--title=a\\"b"' } },
  { name: 'NODE_OPTIONS bad option', args: ['--no-warnings'], env: { NODE_OPTIONS: '--bogus' } },
  { name: 'NODE_OPTIONS and argv', args: ['--trace-warnings'], env: { NODE_OPTIONS: '--no-deprecation' } },
  { name: 'env options', args: [], env: { NODE_PENDING_DEPRECATION: '1', NODE_PRESERVE_SYMLINKS: '1', NODE_REDIRECT_WARNINGS: 'w.txt' } },
  { name: 'env options not 1', args: [], env: { NODE_PENDING_DEPRECATION: 'yes', NODE_PRESERVE_SYMLINKS_MAIN: '1' } },
  { name: 'redirect warnings wins', args: ['--redirect-warnings=r.txt'], env: { NODE_REDIRECT_WARNINGS: 'w.txt' } },
  {
    name: 'env file', args: ['--env-file=.env'],
    files: { '.env': 'FOO=bar\nNODE_OPTIONS="--no-warnings --stack-trace-limit=4"\n' },
  },
  {
    name: 'env files later wins', args: ['--env-file=one.env', '--env-file', 'two.env'],
    files: { 'one.env': 'FOO=one\nBAR=b\n', 'two.env': 'FOO=two\n' },
  },
  { name: 'env file env wins', args: ['--env-file=.env'], env: { FOO: 'env' }, files: { '.env': 'FOO=file\n' } },
  {
    name: 'env file NODE_OPTIONS env wins', args: ['--env-file=.env'], env: { NODE_OPTIONS: '--trace-warnings' },
    files: { '.env': 'NODE_OPTIONS=--no-warnings\n' },
  },
  { name: 'env file missing', args: ['--env-file=missing.env'] },
  { name: 'env file optional missing', args: ['--env-file-if-exists=missing.env'] },
  { name: 'env file after script', args: [], tail: ['probe.js', '--env-file=missing.env'] },
  // node 23.11.1 keeps --experimental-config-file=<path>'s path as a view of a freed string, so these
  // give the path as the next argument.
  {
    name: 'config', args: ['--experimental-config-file', 'cfg.json'],
    files: { 'cfg.json': '{"nodeOptions": {"warnings": false, "import": ["./b.mjs"], "conditions": "dev", "title": "t"}}' },
  },
  {
    name: 'config default', args: ['--experimental-default-config-file'],
    files: { 'node.config.json': '{"other": 1, "nodeOptions": {"trace-warnings": true, "conditions": ["a", "b"]}}' },
  },
  {
    name: 'config default and file', args: ['--experimental-default-config-file', '--experimental-config-file', 'cfg.json'],
    files: { 'cfg.json': '{"nodeOptions": {"trace-warnings": true}}' },
  },
  {
    name: 'config no nodeOptions', args: ['--experimental-config-file', 'cfg.json'],
    files: { 'cfg.json': '{"other": {"warnings": false}}' },
  },
  {
    name: 'config v8', args: ['--experimental-config-file', 'cfg.json'],
    files: { 'cfg.json': '{"nodeOptions": {"stack-trace-limit": 6}}' },
  },
  {
    name: 'config unknown', args: ['--experimental-config-file', 'cfg.json'],
    files: { 'cfg.json': '{"nodeOptions": {"warnings": true, "bogus": true}}' },
  },
  {
    name: 'config bad value', args: ['--experimental-config-file', 'cfg.json'],
    files: { 'cfg.json': '{"nodeOptions": {"warnings": "yes"}}' },
  },
  {
    name: 'config bad list', args: ['--experimental-config-file', 'cfg.json'],
    files: { 'cfg.json': '{"nodeOptions": {"conditions": [1]}}' },
  },
  {
    name: 'config nodeOptions not object', args: ['--experimental-config-file', 'cfg.json'],
    files: { 'cfg.json': '{"nodeOptions": [1]}' },
  },
  { name: 'config not object', args: ['--experimental-config-file', 'cfg.json'], files: { 'cfg.json': '[1]' } },
  { name: 'config bad json', args: ['--experimental-config-file', 'cfg.json'], files: { 'cfg.json': '{' } },
  { name: 'config missing', args: ['--experimental-config-file', 'nope.json'] },
  {
    name: 'config not allowed', args: ['--experimental-config-file', 'cfg.json'],
    files: { 'cfg.json': '{"nodeOptions": {"eval": "1"}}' },
  },
  {
    name: 'config value with space', args: ['--experimental-config-file', 'cfg.json'],
    files: { 'cfg.json': '{"nodeOptions": {"title": "a b"}}' },
  },
  {
    name: 'config NODE_OPTIONS wins', args: ['--experimental-config-file', 'cfg.json'], env: { NODE_OPTIONS: '--trace-warnings' },
    files: { 'cfg.json': '{"nodeOptions": {"warnings": false}}' },
  },
  {
    name: 'config and env file', args: ['--experimental-config-file', 'cfg.json', '--env-file=.env'],
    files: { 'cfg.json': '{"nodeOptions": {"trace-warnings": true}}', '.env': 'NODE_OPTIONS=--no-deprecation\n' },
  },
];

const node = process.execPath;
const out = { node: process.version, cases: [] };
let base;
for (const c of cases) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'cliargs-'));
  for (const [name, text] of Object.entries({ ...files, 'probe.js': probe, ...c.files })) {
    fs.writeFileSync(path.join(dir, name), text);
  }
  const args = [...c.args, ...(c.tail ?? run)];
  const r = spawnSync(node, args, {
    argv0: 'node', cwd: dir, encoding: 'utf8', input: '',
    env: { PATH: process.env.PATH, ...c.env },
  });
  fs.rmSync(dir, { recursive: true });
  const rec = { name: c.name, args, env: c.env ?? {}, files: c.files ?? {}, status: r.status, stderr: r.stderr };
  const line = r.stdout.split('\n').find((l) => l.startsWith('{"execArgv"'));
  if (line) {
    const p = JSON.parse(line);
    if (c.name === 'none') {
      base = p.options;
      rec.defaults = p.options;
    } else {
      rec.options = {};
      for (const [k, v] of Object.entries(p.options)) {
        if (JSON.stringify(v) !== JSON.stringify(base[k])) rec.options[k] = v;
      }
    }
    Object.assign(rec, { execArgv: p.execArgv, argv: p.argv, envVars: p.env, stackTraceLimit: p.stackTraceLimit, gc: p.gc });
  } else {
    rec.stdout = r.stdout;
  }
  out.cases.push(rec);
}
process.stdout.write(JSON.stringify(out, null, 1) + '\n');
