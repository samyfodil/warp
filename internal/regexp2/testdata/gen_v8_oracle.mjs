import { readFileSync } from 'fs';
const lines = readFileSync(process.argv[2],'utf8').replace(/\n$/,'').split('\n');
const out = [];
for (const line of lines) {
  const i = line.indexOf('\t');
  const pat = i < 0 ? line : line.slice(0,i);
  const input = i < 0 ? '' : line.slice(i+1);
  let s;
  try {
    const m = new RegExp(pat,'d').exec(input);
    if (m === null) s = 'null';
    else s = '[' + m.map((v,j) => v === undefined ? 'undefined' : (JSON.stringify(v) + '@' + m.indices[j][0])).join(', ') + ']';
  } catch (e) { s = 'ERR'; }
  out.push(s);
}
console.log(out.join('\n'));
