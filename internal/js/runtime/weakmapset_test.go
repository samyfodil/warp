package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

// TestWeakCollectionsAreWeak: a WeakMap or WeakSet holds its keys weakly, and a WeakMap value only
// while its key is live. A collection drops the entries whose key the program let go, keeps a live
// key's value, collects a value that reaches only its own key, keeps a chain of entries alive from
// its first key and no further, and a table churned through many dead keys stays small.
//
// Ablate: return from MarkEphemerons at once — the live key's value and the chain lose their values
// ("value" reads undefined); drop ClearDeadWeak from collect — every dead entry survives.
func TestWeakCollectionsAreWeak(t *testing.T) {
	v := finRegVM(t, `
		var live = { k: "live" };
		var wm = new WeakMap(), ws = new WeakSet();
		wm.set(live, { v: "value" });
		ws.add(live);
		for (var i = 0; i < 100; i++) {
			var dead = { i: i };
			wm.set(dead, { v: i });
			ws.add(dead);
			var self = {};
			wm.set(self, { back: self });
		}
		var a = { n: "a" }, b = { n: "b" }, c = { n: "c" };
		var chain = new WeakMap();
		chain.set(a, b); chain.set(b, c); chain.set(c, { v: "end" });
		var lost = { n: "x" }, lost2 = { n: "y" };
		chain.set(lost, lost2); chain.set(lost2, { v: "lost" });
		lost = lost2 = b = c = dead = self = null;
	`)
	forceCollect(v)
	count := func(src string) int {
		res, err := v.EvalScript(src)
		if err != nil {
			t.Fatal(err)
		}
		e, _, _ := v.CollectionEntries(res)
		if !res.IsObjectLike() {
			t.Fatalf("%s is not a collection", src)
		}
		return len(e)
	}
	if n := count("wm"); n != 2 { // the live key's pair
		t.Errorf("WeakMap kept %d entries (pairs flattened), want 2", n)
	}
	if n := count("ws"); n != 1 {
		t.Errorf("WeakSet kept %d entries, want 1", n)
	}
	if n := count("chain"); n != 6 { // a -> b -> c -> {end}, three pairs
		t.Errorf("chain kept %d entries (pairs flattened), want 6", n)
	}
	if got := finRegProbe(t, v, `wm.get(live).v + "," + chain.get(chain.get(chain.get(a))).v`); got != "value,end" {
		t.Errorf("live values: got %q", got)
	}
	churn := `
		var keep = {};
		var big = new WeakMap();
		big.set(keep, 1);
		for (var r = 0; r < 50; r++) { for (var i = 0; i < 2000; i++) big.set({}, i); churn(); }
		big`
	res, err := v.EvalScript(finRegChurn + churn)
	if err != nil {
		t.Fatal(err)
	}
	forceCollect(v)
	table := v.objInternal(res.Ref())
	if c := v.readU32(table, value.HTDataCapOff); c > 8192 {
		t.Errorf("a WeakMap churned through 100,000 dead keys has capacity %d", c)
	}
	if got := finRegProbe(t, v, `big.get(keep)`); got != "1" {
		t.Errorf("churned table lost its live key: %q", got)
	}
}
