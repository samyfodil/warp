package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

// `base[prop]++` must evaluate the reference once: GetValue coerces [[ReferencedName]] and stores it
// back in the Reference Record, so a computed key's toString runs once for the whole read-modify-write.
// ToObject(base) precedes that coercion, so a null base throws before any user toString: the
// coercibility check comes first.
func TestUpdateMemberEvaluatesKeyOnce(t *testing.T) {
	// counter(k) declares a key object whose toString bumps `n` and returns k.
	const counter = `var n = 0; var base = {};
		var prop = { toString: function(){ n = n + 1; return "k" } };`
	cases := []struct {
		name, src string
		want      value.Value
	}{
		{"postfix ++ coerces once", `(function(){ ` + counter + ` base[prop]++; return n })()`, value.Number(1)},
		{"postfix -- coerces once", `(function(){ ` + counter + ` base[prop]--; return n })()`, value.Number(1)},
		{"prefix ++ coerces once", `(function(){ ` + counter + ` ++base[prop]; return n })()`, value.Number(1)},
		{"prefix -- coerces once", `(function(){ ` + counter + ` --base[prop]; return n })()`, value.Number(1)},

		{"writes the coerced key", `(function(){ ` + counter + ` base.k = 5; base[prop]++; return base.k })()`, value.Number(6)},
		{"postfix yields the old value", `(function(){ ` + counter + ` base.k = 5; return base[prop]++ })()`, value.Number(5)},
		{"prefix yields the new value", `(function(){ ` + counter + ` base.k = 5; return ++base[prop] })()`, value.Number(6)},
		// A non-idempotent key proves the set reused the coerced key: a second toString call would return "k2".
		{"the set reuses the first key", `(function(){ var i = 0; var base = {k1: 5};
			var prop = { toString: function(){ i = i + 1; return "k" + i } };
			base[prop]++; return base.k1 })()`, value.Number(6)},

		// ToObject before ToPropertyKey: a null/undefined base throws without running toString.
		{"null base throws before toString", `(function(){ var n = 0; var b = null;
			var prop = { toString: function(){ n = n + 1; return "k" } };
			try { b[prop]++ } catch (e) { return n === 0 && e instanceof TypeError ? 1 : 0 } return -1 })()`, value.Number(1)},

		// Controls: a number key must stay a number (the decimal string costs the dense-element fast
		// path, see lower_ops.go's OpToPropertyKey note).
		{"number key on a dense array", `(function(){ var a = [1,2,3]; var j = 1; a[j]++; return a[1] })()`, value.Number(3)},
		{"number key postfix result", `(function(){ var a = [1,2,3]; var j = 2; return a[j]-- })()`, value.Number(3)},
		{"string key literal", `(function(){ var o = {x: 4}; o["x"]++; return o.x })()`, value.Number(5)},
		{"static key is unaffected", `(function(){ var o = {x: 4}; o.x++; return o.x })()`, value.Number(5)},
	}
	runTierCases(t, cases)
}
