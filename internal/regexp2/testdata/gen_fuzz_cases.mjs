// Deterministic small-pattern generator: quantifiers over capture groups, the shapes where
// RepeatMatcher semantics show up.
let seed = 12345;
function rnd(n){ seed = (seed*1103515245 + 12345) & 0x7fffffff; return seed % n; }
const atoms = ['a','b','c','a?','b??','a*','b*?','a+','[ab]','(?:ab)','\\1','.','a{0,2}','(?=a)','(?!a)','(?<=a)','(?<!a)'];
const quants = ['*','+','?','*?','+?','??','{0,2}','{1,2}','{2,3}','{0,}','{1,}','{2,}','{0,2}?','{1,3}?','{2}'];
function group(depth){
  const k = rnd(10);
  const inner = seq(depth+1);
  if (k < 5) return '(' + inner + ')';
  if (k < 7) return '(?:' + inner + ')';
  if (k < 8) return '(?=' + inner + ')';
  if (k < 9) return '(?<name'+rnd(3)+'>' + inner + ')';
  return '(?:' + inner + ')';
}
function term(depth){
  if (depth < 2 && rnd(3) === 0) {
    let g = group(depth);
    if (rnd(2) === 0) g += quants[rnd(quants.length)];
    return g;
  }
  let a = atoms[rnd(atoms.length)];
  if (a === '\\1' && depth === 0) a = 'a';
  if (rnd(3) === 0 && !a.startsWith('(?')) a += quants[rnd(quants.length)];
  return a;
}
function seq(depth){
  let n = 1 + rnd(3), parts = [];
  for (let i=0;i<n;i++) parts.push(term(depth));
  let s = parts.join('');
  if (rnd(4) === 0) s += '|' + parts.reverse().join('');
  return s;
}
const inputs = ['', 'a', 'b', 'ab', 'ba', 'aab', 'abc', 'aaa', 'abab', 'cab', 'aabbcc', 'bbb'];
const out = [];
const seen = new Set();
for (let i=0;i<4000 && out.length<1500;i++){
  const p = seq(0);
  if (seen.has(p)) continue;
  seen.add(p);
  try { new RegExp(p, 'd'); } catch(e){ continue; }
  const inp = inputs[rnd(inputs.length)];
  if (p.includes('\t') || inp.includes('\t')) continue;
  out.push(p + '\t' + inp);
}
console.log(out.join('\n'));
