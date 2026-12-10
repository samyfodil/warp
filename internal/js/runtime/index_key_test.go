package runtime

import "testing"

// A number key on an object with no element store reads, writes and deletes the property named by
// its canonical text on both tiers, past the cached index keys and at the index boundary, through
// an inherited accessor, a frozen object, a proxy, a function, a sparse array, a String box and a
// dictionary array.
// The want is node's output.
func TestNumberKeyOrdinaryObject(t *testing.T) {
	const src = `(() => {
  'use strict';
  const out = [];
  const m = Object.create(null);
  for (const k of [0, 255, 256, 1000, 1023, 1024, 5000, 4294967294, 4294967295, 1.5, -0, -1, 1e21, NaN]) m[k] = 'v' + String(k);
  out.push(Object.keys(m).join(','));
  out.push([m[1000], m['1000'], m[4294967294], m[4294967295], m[0], m['-0'], m[1e21], m['1e+21'], m[5000.5]].join(','));
  delete m[1000]; delete m[5000]; delete m[0];
  out.push(1000 in m, '5000' in m, Object.keys(m).length);
  const proto = { get 7000() { return 'getter' }, set 7001(v) { out.push('set7001=' + v) } };
  const c = Object.create(proto);
  c[7001] = 'x';
  out.push(c[7000], Object.keys(c).length);
  const f = Object.freeze({ 2000: 'frozen' });
  try { f[2000] = 'no'; out.push('no throw') } catch (e) { out.push(e.constructor.name) }
  try { delete f[2000]; out.push('no throw') } catch (e) { out.push(e.constructor.name) }
  out.push(f[2000]);
  const p = new Proxy({}, { get(t, k) { return typeof k + ':' + k }, set(t, k, v) { out.push('pset ' + typeof k + ':' + k); return true }, deleteProperty(t, k) { out.push('pdel ' + typeof k + ':' + k); return true } });
  p[3000] = 1; delete p[3001]; out.push(p[3002]);
  const fn = function () {}; fn[4000] = 'fn'; out.push(fn[4000], Object.keys(fn).join());
  const arr = []; arr[3000] = 'a'; out.push(arr.length, arr[3000]);
  const s = new String('abc');
  try { s[1] = 'z' } catch (e) { out.push(e.constructor.name) }
  s[5000] = 'q'; out.push(s[1], s[5000]);
  const sp = []; sp[5000000] = 'd'; sp[7] = 'e'; out.push(sp.length, sp[5000000], sp[7], sp[8]);
  const o = {}; for (let i = 0; i < 3000; i += 7) o[i] = i; let sum = 0; for (let i = 0; i < 3000; i += 7) sum += o[i]; out.push(sum, o[3001]);
  return out.join(' ');
})()`
	const want = "0,255,256,1000,1023,1024,5000,4294967294,4294967295,1.5,-1,1e+21,NaN v1000,v1000,v4294967294,v4294967295,v0,,v1e+21,v1e+21, " +
		"false false 10 set7001=x getter 0 TypeError TypeError frozen pset string:3000 pdel string:3001 string:3002 fn 4000 3001 a TypeError b q 5000001 d e  642642 "
	bc, nat := runStringTiers(t, src)
	if bc != want {
		t.Errorf("bytecode:\ngot  %s\nwant %s", bc, want)
	}
	if nat != want {
		t.Errorf("baseline:\ngot  %s\nwant %s", nat, want)
	}
}
