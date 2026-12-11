//go:build amd64 || arm64

package runtime

import "testing"

// TestCoreGetOrInsert: Map.prototype.getOrInsert and WeakMap.prototype.getOrInsert answer the value
// a key holds, or store theirs under it and answer that, growing the table as set does; a receiver
// of another brand and a key a WeakMap cannot hold throw.
func TestCoreGetOrInsert(t *testing.T) {
	runCoreCases(t, []coreCase{
		{`var m = new Map([[1, 'a']]);
			[m.getOrInsert(1, 'z'), m.getOrInsert(2, 'b'), m.get(2), m.size, m.getOrInsert(-0, 'zero'), m.get(0), Object.is(m.keys().next().value, 1),
				m.getOrInsert(NaN, 5), m.getOrInsert(NaN, 6), m.getOrInsert(), m.has(undefined), m.size, m.getOrInsert(7, 8.5) + 1].join()`,
			"a,b,b,2,zero,zero,true,5,5,,true,5,9.5", 0, false},
		{`var m = new Map(); for (var i = 0; i < 10000; i++) { m.getOrInsert(i, i * 2); if (i % 3 == 0) m.delete(i - 1) }
			var s = 0; for (var [k, v] of m) s += v; s + ',' + m.size + ',' + m.getOrInsert(9999, 0)`, "66660000,6667,19998", 0, false},
		{`var w = new WeakMap(), o = {}, p = {}, s = Symbol('s');
			[w.getOrInsert(o, 1), w.getOrInsert(o, 2), w.get(o), w.getOrInsert(p, o) === o, w.has(p), w.getOrInsert(s, 3), w.get(s)].join()`, "1,1,1,true,true,3,3", 0, false},
		{`var r = [], w = new WeakMap();
			for (var f of [() => w.getOrInsert(1, 2), () => w.getOrInsert(Symbol.for('x')), () => w.getOrInsert(), () => Map.prototype.getOrInsert.call(new Set(), 1),
				() => Map.prototype.getOrInsert.call(w, {}), () => WeakMap.prototype.getOrInsert.call(new Map(), {})])
				try { f(); r.push('ok') } catch (e) { r.push(e.constructor.name + ':' + e.message) }
			r.join('|')`, "TypeError:Invalid value used as weak map key|TypeError:Invalid value used as weak map key|TypeError:Invalid value used as weak map key|" +
			"TypeError:Method Map.prototype.getOrInsert called on incompatible receiver #<Set>|" +
			"TypeError:Method Map.prototype.getOrInsert called on incompatible receiver #<WeakMap>|" +
			"TypeError:Method WeakMap.prototype.getOrInsert called on incompatible receiver #<Map>", 0, false},
	})
}
