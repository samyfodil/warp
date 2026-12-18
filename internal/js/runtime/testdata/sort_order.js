var out = [];
// The calls Array.prototype.sort and toSorted make, as V8's TimSort makes them: the comparator's
// arguments in order, the default comparison's ToStrings, what a comparator that answers at random
// leaves (which every step of the algorithm decides), throws, and the undefineds and holes.
let seed = 1;
const rand = () => (seed = (seed * 1103515245 + 12345) % 2147483648) / 2147483648;
const ints = (n, f) => Array.from({ length: n }, (_, i) => f(i));
const hash = (calls) => calls.reduce((h, c) => (h * 31 + c) % 1000000007, 7);

const logged = (arr, cmp = (a, b) => a - b) => {
  const calls = [];
  arr.sort((a, b) => {
    calls.push(a, b);
    return cmp(a, b);
  });
  return calls;
};
const show = (label, arr, cmp) => {
  const calls = logged(arr, cmp);
  out.push(label + ' ' + (calls.length <= 40 ? calls.join(',') : calls.length / 2 + ' calls #' + hash(calls)) + ' -> ' +
    (arr.length <= 20 ? arr.join(',') : '#' + hash(arr.map((v) => (typeof v === 'number' ? v : -1)))));
};

for (let n = 0; n <= 8; n++) show('asc' + n, ints(n, (i) => i));
for (let n = 2; n <= 8; n++) show('desc' + n, ints(n, (i) => n - i));
show('mixed', [5, 1, 4, 2, 8, 0, 9, 3, 7, 6]);
show('dups', [3, 1, 3, 2, 1, 3, 2, 2, 1]);
for (const n of [31, 32, 33, 63, 64, 65, 100, 127, 128, 129, 200, 1000, 2000]) {
  seed = n;
  show('rand' + n, ints(n, () => Math.floor(rand() * n)));
  show('runs' + n, ints(n, (i) => (i % 2 ? i : n + i)));
  show('saw' + n, ints(n, (i) => i % 37));
  show('desc' + n, ints(n, (i) => n - i));
  show('blocks' + n, ints(n, (i) => (i < n / 2 ? 2 * i : 2 * (i - n / 2) + 1)));
  show('gallop' + n, ints(n, (i) => (i < n >> 2 ? i * 1000 : i - (n >> 2))));
  seed = n + 7;
  show('random answers' + n, ints(n, (i) => i), () => (rand() < 0.5 ? -1 : 1));
  seed = n + 11;
  show('random ties' + n, ints(n, (i) => i), () => Math.floor(rand() * 3) - 1);
}
show('NaN answers', ints(12, (i) => 12 - i), () => NaN);
show('object answers', [3, 1, 2], (a, b) => ({ valueOf: () => (out.push('valueOf ' + a + ' ' + b), a - b) }));
show('string answers', [3, 1, 2, 5, 4], (a, b) => String(a - b));

const undef = [3, undefined, 1, , 2, undefined, , 0];
show('undefined and holes', undef);
out.push('kept ' + undef.length + ' ' + Object.keys(undef).join(','));
const sorted = [3, undefined, 1, , 2].toSorted((a, b) => (out.push('toSorted ' + a + ' ' + b), a - b));
out.push('toSorted -> ' + sorted.map(String).join(',') + ' ' + Object.keys(sorted).join(','));

let k = 0;
const thrown = ints(40, (i) => (i * 7) % 40);
try {
  thrown.sort((a, b) => {
    if (++k === 50) throw new Error('at ' + a + ' ' + b);
    return a - b;
  });
} catch (e) {
  out.push('threw ' + e.message + ' calls ' + k + ' array #' + hash(thrown));
}

const mutated = ints(20, (i) => 20 - i);
show('mutating', mutated, (a, b) => {
  mutated[0] = 99;
  mutated.length = 25;
  return a - b;
});

const loud = (s) => ({ s, toString: () => (out.push('toString ' + s), s) });
const text = (v) => (v && typeof v === 'object' ? v.s : String(v));
const objs = [loud('d'), loud('b'), 3, loud('a'), undefined, loud('c'), 'b', 10, 9];
objs.sort();
out.push('default -> ' + objs.map(text).join(','));
const many = ints(40, (i) => loud(String.fromCharCode(97 + ((i * 11) % 26)) + i));
const orig = out.length;
many.sort();
const logs = out.splice(orig);
out.push('default many ' + logs.length + ' #' + hash([...logs.join('|')].map((c) => c.charCodeAt(0))));
out.push('default many -> ' + many.map(text).join(','));
const two = [loud('y'), loud('x')].toSorted();
out.push('toSorted default -> ' + two.map(text).join(','));
try {
  [loud('a'), Symbol('s'), loud('b')].sort();
} catch (e) {
  out.push('symbol ' + e.constructor.name + ' ' + e.message);
}
try {
  [loud('a'), { toString() { throw new Error('ts'); } }, loud('b')].sort();
} catch (e) {
  out.push('throwing toString ' + e.message);
}
out.push('supplementary ' + ['\u{1F600}', '\uFFFF', loud('\uE000'), 'a'].sort().map((s) => text(s).codePointAt(0).toString(16)).join(','));
