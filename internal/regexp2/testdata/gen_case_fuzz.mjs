// Generates `flags<TAB>pattern<TAB>input` cases for the CASE-FOLDING campaign (see
// case_v8diff_test.go). Not committed as a suite — it is a campaign to re-run.
//
// The interesting pairs are not random: two code points can only be case-equivalent if some case
// operation maps them together, so the candidate generator buckets every BMP code point by its
// toUpperCase() and toLowerCase() images and emits pairs from every bucket with 2+ members. That
// bucketing catches the pairs the naive toLower model gets wrong in BOTH directions: ones it wrongly
// joins (U+212A KELVIN vs 'k' without /u) and ones it wrongly separates (U+1FD3 vs U+0390, U+FB05 vs
// U+FB06 — same uppercase "ST", but neither is the other's toLowerCase).
const esc = (c) => '\\u' + c.toString(16).padStart(4, '0');
const out = [];
// escIn writes the SUBJECT column with \uXXXX for everything outside printable ASCII, so a case file
// stays plain ASCII and readable; gen_case_oracle.mjs and the Go replay both expand it again.
const escIn = (s) => [...s].map(c => {
  const n = c.codePointAt(0);
  return (n >= 0x20 && n < 0x7f && c !== '\\') ? c : '\\u' + n.toString(16).padStart(4, '0');
}).join('');
const push = (flags, pat, input) => {
  if (pat.includes('\t') || input.includes('\t')) return;
  try { new RegExp(pat, flags); } catch (e) { return; }
  out.push(flags + '\t' + pat + '\t' + escIn(input));
};

// --- section 1: case-equivalence candidate pairs -------------------------------------------------
const byUpper = new Map(), byLower = new Map();
for (let c = 0; c <= 0xffff; c++) {
  if (c >= 0xd800 && c <= 0xdfff) continue; // lone surrogates are not meaningful subjects
  const s = String.fromCharCode(c);
  for (const [m, k] of [[byUpper, s.toUpperCase()], [byLower, s.toLowerCase()]]) {
    if (!m.has(k)) m.set(k, []);
    m.get(k).push(c);
  }
}
const pairs = new Set();
for (const m of [byUpper, byLower]) {
  for (const members of m.values()) {
    if (members.length < 2 || members.length > 6) continue;
    for (const a of members) for (const b of members) if (a !== b) pairs.add(a + ',' + b);
  }
}
for (const p of pairs) {
  const [a, b] = p.split(',').map(Number);
  for (const flags of ['i', 'iu', 'iv', '']) {
    push(flags, esc(a), String.fromCharCode(b));
    push(flags, '[' + esc(a) + ']', String.fromCharCode(b));
  }
}

// --- section 2: ranges in classes, where folding must expand a whole interval --------------------
const rangeStarts = [0x41, 0x61, 0xc0, 0xe0, 0x100, 0x130, 0x178, 0x186, 0x1c4, 0x391, 0x3b1, 0x3d0,
  0x400, 0x410, 0x430, 0x1e00, 0x1f00, 0x1fd0, 0x2126, 0x212a, 0x2160, 0x2170, 0x24b6, 0x2c00,
  0xa640, 0xff21, 0xff41, 0xfb00];
for (const s of rangeStarts) {
  for (const len of [1, 5, 32]) {
    for (const flags of ['i', 'iu', '']) {
      for (const probe of [s, s + 1, s + len, s + 0x20, s - 0x20, s + 0x1000]) {
        if (probe < 0 || probe > 0xffff || (probe >= 0xd800 && probe <= 0xdfff)) continue;
        push(flags, '[' + esc(s) + '-' + esc(s + len) + ']', String.fromCharCode(probe));
      }
    }
  }
}

// --- section 3: the class escapes, whose membership depends on the modifiers in scope ------------
const classEscapes = ['\\w', '\\W', '\\d', '\\D', '\\s', '\\S', '\\p{Lu}', '\\P{Lu}', '\\p{Ll}',
  '\\p{L}', '\\p{Alphabetic}'];
const boundaryProbes = [0x41, 0x5a, 0x61, 0x7a, 0x30, 0x5f, 0x20, 0xdf, 0x17f, 0x212a, 0x2126, 0x3c2,
  0x3c3, 0x1e9e, 0x130, 0x131, 0xb5, 0x3bc, 0x345, 0x399];
for (const e of classEscapes) {
  for (const flags of ['', 'i', 'u', 'iu', 'v', 'iv']) {
    for (const p of boundaryProbes) push(flags, e, String.fromCharCode(p));
    for (const p of boundaryProbes) push(flags, '[' + e + ']', String.fromCharCode(p));
  }
}

// --- section 4: inline modifier groups, where the effective modifiers change mid-pattern ---------
const mods = ['(?i:X)', '(?-i:X)', '(?i-m:X)', '(?m-i:X)', 'a(?i:X)b', '(?i:(?-i:X))', '(?-i:(?i:X))'];
for (const shape of mods) {
  for (const inner of ['\\w', '\\W', '\\b', '\\B', '\\d', '[a-z]', 'k', 'K', '\\p{Lu}', '\\P{Lu}']) {
    const pat = shape.replace('X', inner);
    for (const flags of ['', 'i', 'u', 'iu']) {
      for (const p of boundaryProbes) {
        push(flags, pat, String.fromCharCode(p));
        push(flags, pat, 'a' + String.fromCharCode(p) + 'b');
      }
    }
  }
}

// --- section 5: word boundaries and backreferences, the two matcher-side case consumers ----------
for (const pat of ['\\b.', '.\\b', '\\B.', '(.)\\1', '(.)(.)\\2\\1', '(?<x>.)\\k<x>', '(a)\\1',
  '\\b\\w+\\b', '(?i:\\b)\\w', '(?-i:\\b)\\w']) {
  for (const flags of ['', 'i', 'u', 'iu']) {
    for (const p of boundaryProbes) {
      const c = String.fromCharCode(p);
      push(flags, pat, c);
      push(flags, pat, c + c);
      push(flags, pat, c + c.toUpperCase());
      push(flags, pat, c.toUpperCase() + c);
      push(flags, pat, 'a' + c + 'b');
    }
  }
}

// --- section 6: multi-char literals, which take the string (ntMulti) path, not the char path -----
for (const [a, b] of [['ss', 'SS'], ['straße', 'STRASSE'], ['kelvin', 'KELVIN'], ['ﬅ', 'ﬆ'],
  ['ΐ', 'ΐ'], ['µ', 'μ'], ['ı', 'I'], ['İ', 'i'], ['ς', 'Σ'], ['σ', 'ς']]) {
  for (const flags of ['', 'i', 'u', 'iu']) {
    push(flags, a, b);
    push(flags, b, a);
    push(flags, '^' + a + '$', b);
  }
}

console.log(out.join('\n'));
