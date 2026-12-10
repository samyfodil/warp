const out = [];
const top = (e) => { const l = e.stack.split('\n')[1].trim().slice(3); const i = l.lastIndexOf(' ('); return i < 0 ? '@' : l.slice(0, i); };
const t = (label, f) => { try { f(); out.push(label + ' -> none'); } catch (e) { out.push(label + ' -> ' + top(e)); } };
let held, held2, held3;
const o = {};
function run(f) { f(); }
[function () { throw new Error('x'); }].forEach((f) => { held = f; });
[function () { throw new Error('x'); }].forEach((f) => held2 = f);
[function () { throw new Error('x'); }].forEach(function (f) { held3 = f; });
run(() => { o.z = 1; });
t('leftover-block-arrow', () => held());
t('leftover-concise-arrow', () => held2());
t('leftover-function', () => held3());
console.log(out.join('\n'));
