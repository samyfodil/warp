const out = [];
const top = (e) => { const l = e.stack.split('\n')[1].trim().slice(3); const i = l.lastIndexOf(' ('); return i < 0 ? '@' : l.slice(0, i); };
const t = (label, f) => { try { f(); out.push(label + ' -> none'); } catch (e) { out.push(label + ' -> ' + top(e)); } };
const o = {};
o.k1 = () => { return [function () { throw new Error('x'); }][0]; };
t('arrow-ret-arr', () => o.k1()());
o.k2 = (x) => { const f = [function () { throw new Error('x'); }][0]; return f; };
t('arrow-const', () => o.k2()());
o.k3 = (x) => [function () { throw new Error('x'); }][0];
t('concise-arr', () => o.k3()());
o.k4 = async (x) => { const g = [function () { throw new Error('x'); }][0]; return g; };
let k4;
o.k4().then((g) => { k4 = g; });
const K5 = (x) => { const h = [function () { throw new Error('x'); }][0]; return h; };
t('upper-arrow-const', () => K5()());
o.k6 = (x) => { o.k7 = (y) => { const j = [function () { throw new Error('x'); }][0]; return j; }; };
o.k6();
t('nested-arrows', () => o.k7()());
{
  o.k8 = () => { const m = [function () { throw new Error('x'); }][0]; return m; };
}
t('block-arrow', () => o.k8()());
o.k9 = ((x) => { const n = [function () { throw new Error('x'); }][0]; return n; });
t('paren-arrow', () => o.k9()());
o.k10 = (0, (x) => { const p = [function () { throw new Error('x'); }][0]; return p; });
t('comma-arrow', () => o.k10()());
o.k11 = id((x) => { const q = [function () { throw new Error('x'); }][0]; return q; });
function id(f) { return f; }
t('arg-arrow', () => o.k11()());
const { k12 = () => { const r = [function () { throw new Error('x'); }][0]; return r; } } = {};
t('default-arrow', () => k12()());
setTimeout(() => {
  t('async-arrow-const', () => k4());
  console.log(out.join('\n'));
}, 0);
