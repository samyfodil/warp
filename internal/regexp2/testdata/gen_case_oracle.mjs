// Reads `flags<TAB>pattern<TAB>input` lines and prints `flags<TAB>pattern<TAB>input<TAB>expected`,
// where expected is what V8 (this node) produces. The `d` flag is added so group indices are available;
// it does not change matching. Companion of gen_v8_oracle.mjs, which does the same for the flagless
// repeat oracle.
import { readFileSync } from 'fs';

// q renders a matched substring the way quoteASCII does on the Go side. JSON.stringify only escapes
// control characters below U+0020, so it and Go's %q disagree on exactly the characters this campaign
// is about; both sides therefore escape everything outside printable ASCII as \uXXXX (per UTF-16 code
// unit, so an astral character comes out as its surrogate pair on both sides).
const q = (s) => '"' + [...s].map(c => {
  const n = c.codePointAt(0);
  if (c === '"' || c === '\\') return '\\' + c;
  if (n >= 0x20 && n < 0x7f) return c;
  if (n > 0xffff) {
    const hi = 0xd800 + ((n - 0x10000) >> 10), lo = 0xdc00 + ((n - 0x10000) & 0x3ff);
    return '\\u' + hi.toString(16).padStart(4,'0') + '\\u' + lo.toString(16).padStart(4,'0');
  }
  return '\\u' + n.toString(16).padStart(4,'0');
}).join('') + '"';
const lines = readFileSync(process.argv[2],'utf8').replace(/\n$/,'').split('\n');
const out = [];
for (const line of lines) {
  if (line === '' || line.startsWith('#')) { out.push(line); continue; }
  const f = line.split('\t');
  const flags = f[0] ?? '', pat = f[1] ?? '';
  // The SUBJECT column carries \uXXXX escapes so the oracle file stays plain ASCII; the PATTERN
  // column keeps its escapes, they are regex syntax. Mirrors unescapeInput on the Go side.
  const raw = f[2] ?? '';
  const input = raw.replace(/\\u([0-9a-fA-F]{4})/g, (_, h) => String.fromCharCode(parseInt(h, 16)));
  let s;
  try {
    const m = new RegExp(pat, flags.replace(/d/g,'') + 'd').exec(input);
    if (m === null) s = 'null';
    else s = '[' + m.map((v,j) => v === undefined ? 'undefined' : (q(v) + '@' + m.indices[j][0])).join(', ') + ']';
  } catch (e) { s = 'ERR'; }
  out.push(flags + '\t' + pat + '\t' + raw + '\t' + s); // echo the column verbatim, escapes intact
}
console.log(out.join('\n'));
