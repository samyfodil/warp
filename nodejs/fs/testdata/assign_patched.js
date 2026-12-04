// The option spreads of fs ({ ...defaults, ...options }) are syntax in node: replacing
// Object.assign does not reach them.
const fs = require('fs');
const path = require('path');

const realAssign = Object.assign;
Object.assign = () => { throw new Error('Object.assign was called'); };
const d = path.join(TMP, 'd');
fs.mkdirSync(path.join(d, 'sub'), { recursive: true });
fs.writeFileSync(path.join(d, 'f'), 'hello');
print('read', fs.readFileSync(path.join(d, 'f'), 'utf8'));
fs.rmSync(d, { recursive: true, force: true });
print('rm', fs.existsSync(d));
fs.mkdirSync(d);
fs.rmdirSync(d, { maxRetries: 1 });
print('rmdir', fs.existsSync(d));
fs.writeFileSync(path.join(TMP, 'g'), 'from a handle');
(async () => {
  const fh = await fs.promises.open(path.join(TMP, 'g'));
  const chunks = [];
  for await (const c of fh.createReadStream({ encoding: 'utf8' })) chunks.push(c);
  print('handle stream', chunks.join(''));
  Object.assign = realAssign;
  print('done');
})();
