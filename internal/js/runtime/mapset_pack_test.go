package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

// TestMapGrowPacksTombstones: a Map or Set that churns (set and delete) keeps a table the size of what
// it holds, and every walk holding a data index across the grows that pack it -- an iterator, forEach,
// a set method's walk -- resumes at the entry it would have. A for-of over the Map itself (the fast
// path, whose index is a bare register) keeps the table's indices instead.
//
// Ablate: pack in htGrow whatever the table's HTFastIterated -- the fast for-of revisits or skips;
// drop remapMapCursors -- the iterator and forEach resume at the wrong entries; never pack -- the
// churned tables hold every key they ever had.
func TestMapGrowPacksTombstones(t *testing.T) {
	v := finRegVM(t, `
		var m = new Map(), s = new Set();
		for (var i = 0; i < 100000; i++) { m.set(i, i); m.delete(i - 3); s.add(i); s.delete(i - 3); }
		function churn(c) { for (var j = 10; j < 40; j++) { c.set ? c.set(j, j) : c.add(j); c.delete(j); } }

		var im = new Map([[1, 1], [2, 2], [3, 3], [4, 4]]);
		var iter = im.keys(); iter.next(); iter.next();
		im.delete(1); churn(im);
		var rest = []; for (var k of iter) rest.push(k);

		var fm = new Map([[1, 1], [2, 2], [3, 3]]), seen = [];
		fm.forEach(function (v, k) { seen.push(k); if (k === 2) { fm.delete(1); churn(fm); fm.set(99, 99); } });

		var sm = new Set([1, 2, 3]), other = { size: 10, has: function (x) { if (x === 2) { sm.delete(1); churn(sm); sm.add(99); } return true; }, keys: function () { return [].values(); } };
		var kept = []; sm.intersection(other).forEach(function (x) { kept.push(x); });

		var looped = (function () {
			const lm = new Map([[1, 1], [2, 2], [3, 3]]), out = [];
			for (const [k] of lm) { out.push(k); if (k === 2) { lm.delete(1); churn(lm); lm.set(99, 99); } }
			return out;
		})();
	`)
	for _, name := range []string{"m", "s"} {
		res, err := v.EvalScript(name)
		if err != nil {
			t.Fatal(err)
		}
		if c := v.readU32(v.objInternal(res.Ref()), value.HTDataCapOff); c > 16 {
			t.Errorf("%s, churned through 100,000 keys holding 3, has a table of %d entries", name, c)
		}
	}
	for src, want := range map[string]string{
		"rest.join()":   "3,4",
		"seen.join()":   "1,2,3,99",
		"kept.join()":   "1,2,3,99",
		"looped.join()": "1,2,3,99",
	} {
		if got := finRegProbe(t, v, src); got != want {
			t.Errorf("%s = %q, want %q", src, got, want)
		}
	}
}
