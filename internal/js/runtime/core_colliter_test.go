//go:build amd64 || arm64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/coreout"
)

// TestCoreCollectionIteratorNext: a Map or Set Iterator steps in machine code over its table's live
// entries in order, past deleted ones, seeing ones added while it runs, and stays done once done; a
// receiver of the other brand or none is Go's, which throws.
func TestCoreCollectionIteratorNext(t *testing.T) {
	mn, sn := uint64(coreout.WholeMapIteratorNext), uint64(coreout.WholeSetIteratorNext)
	runCoreCases(t, []coreCase{
		{`var m = new Map([['a', 1], ['b', 2], ['c', 3]]); var r = [];
			var it = m.entries(); r.push(it.next().value.join(':')); m.delete('b'); m.set('d', 4.5);
			for (var s = it.next(); !s.done; s = it.next()) r.push(s.value.join(':'));
			m.set('e', 5); r.push(it.next().done, [...m.keys()].join(), [...m.values()].join(), [...m].length, [...m.entries()][0][1] + 1);
			r.join('|')`, "a:1|c:3|d:4.5|true|a,c,d,e|1,3,4.5,5|4|2", mn, false},
		{`var s = new Set([1, 'x', 2]); var r = [...s.values()].join() + '|' + [...s.entries()].map(e => e.join(':')).join() + '|' + [...s.keys()].length;
			var it = s.values(); it.next(); s.clear(); s.add(9); r + '|' + it.next().value + '|' + it.next().done`, "1,x,2|1:1,x:x,2:2|3|9|true", sn, false},
		{`var m = new Map(); for (var i = 0; i < 100000; i++) m.set(i, i); for (var i = 0; i < 99999; i++) m.delete(i);
			var it = m.keys(); it.next().value + ',' + it.next().done`, "99999,true", mn, false},
		{`var m = new Map([[1, {v: 1}], [2, {v: 2}]]), sum = 0;
			for (var i = 0; i < 40000; i++) { for (var e of m.entries()) sum += e[1].v + e[0] } sum`, "240000", mn, false},
		{`var r = []; var ms = new Map().values(), ss = new Set().values();
			for (var f of [() => ms.next.call(ss), () => ms.next.call({}), () => ms.next.call(Object.create(Object.getPrototypeOf(ms)))])
				try { f() } catch (e) { r.push(e.constructor.name) }
			r.join()`, "TypeError,TypeError,TypeError", mn, true},
		{`var r = []; try { new Set().values().next.call(new Map().keys()) } catch (e) { r.push(e.constructor.name) } r.join()`, "TypeError", sn, true},
	})
}
