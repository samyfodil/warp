package runtime

import "testing"

// TestSetOpsReadLiveSetData: the seven Set composition methods must read O.[[SetData]] after the user
// code their argument runs, and, for union and symmetricDifference, after GetKeysIterator too.
//
//	var s = new Set([1, 2, 3, 4]);
//	var other = { get size() { s.add(5); s.add(6); return 0; }, has(){...}, keys(){...} };
//	[...s.union(other)]   // 1,2,3,4,5,6
//
// GetSetRecord (step 3) runs arbitrary JS. If it adds past the table's data capacity, htInsert grows
// and htGrow allocates a new cell, abandoning the one captured at entry; so the receiver's table must
// be re-read at each point the spec says "O.[[SetData]]". Below the grow threshold nothing diverges:
// the pinning variable is the capacity, not the mutation.
//
// union and symmetricDifference order their steps 3 GetSetRecord, 4 GetKeysIterator, 5 copy of
// O.[[SetData]], so a keys() that mutates the receiver is part of the copy.
//
// Oracle note for union_keys_mutates_receiver: bun and engine262 order it as the spec does; node/V8
// copies first and answers "1-2" there. Every other row is agreed by node and bun.
func TestSetOpsReadLiveSetData(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		{"union_size_getter_grows",
			`var s = new Set([1, 2, 3, 4]);` +
				` var other = { get size() { s.add(5); s.add(6); return 0; },` +
				` has: function () { return false; }, keys: function () { return [][Symbol.iterator](); } };` +
				` Array.from(s.union(other)).join("-");`,
			"1-2-3-4-5-6"},
		{"difference_size_getter_grows",
			`var s = new Set([1, 2, 3, 4]);` +
				` var other = { get size() { s.add(5); s.add(6); return 99; },` +
				` has: function () { return false; }, keys: function () { return [1][Symbol.iterator](); } };` +
				` Array.from(s.difference(other)).join("-");`,
			"1-2-3-4-5-6"},
		// The getter grows the receiver to 5 while `size` reports 4, so the keys() branch must run, not has().
		{"intersection_branch_flip",
			`var s = new Set([1, 2, 3, 4]);` +
				` var other = { get size() { s.add(5); return 4; },` +
				` has: function () { return true; }, keys: function () { return [1][Symbol.iterator](); } };` +
				` Array.from(s.intersection(other)).join("-");`,
			"1"},
		{"isSubsetOf_branch_flip",
			`var s = new Set([1, 2, 3, 4]);` +
				` var other = { get size() { s.add(5); s.add(6); return 5; },` +
				` has: function () { return true; }, keys: function () { return [][Symbol.iterator](); } };` +
				` "" + s.isSubsetOf(other);`,
			"false"},
		{"isSupersetOf_branch_flip",
			`var s = new Set([1, 2, 3, 4]);` +
				` var other = { get size() { s.add(5); s.add(6); return 6; },` +
				` has: function () { return true; }, keys: function () { return [1, 2][Symbol.iterator](); } };` +
				` "" + s.isSupersetOf(other);`,
			"true"},
		{"isDisjointFrom_branch_flip",
			`var s = new Set([1, 2, 3, 4]);` +
				` var other = { get size() { s.add(5); return 4; },` +
				` has: function () { return false; }, keys: function () { return [5][Symbol.iterator](); } };` +
				` "" + s.isDisjointFrom(other);`,
			"false"},
		{"symmetricDifference_size_getter_grows",
			`var s = new Set([1, 2, 3, 4]);` +
				` var other = { get size() { s.add(5); s.add(6); return 1; },` +
				` has: function () { return false; }, keys: function () { return [7][Symbol.iterator](); } };` +
				` Array.from(s.symmetricDifference(other)).join("-");`,
			"1-2-3-4-5-6-7"},
		// The `has` getter is also step 3 (test262 Set/prototype/union/set-like-class-mutation.js), sized
		// here to cross the capacity boundary that test does not.
		{"union_has_getter_grows",
			`var base = new Set(["a", "b", "c", "d", "e", "f", "g", "h"]);` +
				` var evil = { size: 2, get has() { base.add("q"); return function () { return false; }; },` +
				` keys: function () { return ["x", "y"][Symbol.iterator](); } };` +
				` Array.from(base.union(evil)).join("-");`,
			"a-b-c-d-e-f-g-h-q-x-y"},

		{"symmetricDifference_keys_mutates_receiver",
			`var s = new Set([1, 2]);` +
				` var other = { size: 1, has: function () { return false; },` +
				` keys: function () { s.add(9); return [3][Symbol.iterator](); } };` +
				` Array.from(s.symmetricDifference(other)).join("-");`,
			"1-2-9-3"},
		// Oracle split: bun and engine262 answer "1-2-9"; node/V8 answers "1-2".
		{"union_keys_mutates_receiver",
			`var s = new Set([1, 2]);` +
				` var other = { size: 0, has: function () { return false; },` +
				` keys: function () { s.add(9); return [][Symbol.iterator](); } };` +
				` Array.from(s.union(other)).join("-");`,
			"1-2-9"},

		{"plain_composition",
			`var a = new Set([1, 2, 3]); var b = new Set([2, 3, 4]); var out = [];` +
				` out.push(Array.from(a.union(b)).join("-"));` +
				` out.push(Array.from(a.intersection(b)).join("-"));` +
				` out.push(Array.from(a.difference(b)).join("-"));` +
				` out.push(Array.from(a.symmetricDifference(b)).join("-"));` +
				` out.push("" + a.isSubsetOf(new Set([1, 2, 3, 4])));` +
				` out.push("" + a.isSupersetOf(new Set([1, 2])));` +
				` out.push("" + a.isDisjointFrom(new Set([9])));` +
				` out.push(Array.from(a).join("-") + "/" + Array.from(b).join("-"));` +
				` out.join("|");`,
			"1-2-3-4|2-3|1|1-4|true|true|true|1-2-3/2-3-4"},
		// A receiver that does not cross the capacity boundary pins the mechanism as the grow.
		{"small_receiver_no_grow",
			`var s = new Set([1, 2]);` +
				` var other = { get size() { s.add(3); return 0; },` +
				` has: function () { return false; }, keys: function () { return [][Symbol.iterator](); } };` +
				` Array.from(s.union(other)).join("-");`,
			"1-2-3"},
		{"getSetRecord_order_and_errors",
			`var log = ""; var out = [];` +
				` var probe = { get size() { log += "s"; return 1; }, get has() { log += "h"; return function () { return true; }; },` +
				` get keys() { log += "k"; return function () { return [1][Symbol.iterator](); }; } };` +
				` out.push(Array.from(new Set([1]).intersection(probe)).join("-") + ":" + log);` +
				` function t(o) { try { new Set([1]).union(o); return "no"; } catch (e) { return e.constructor.name; } }` +
				` out.push(t(null)); out.push(t({ size: NaN, has: function () {}, keys: function () {} }));` +
				` out.push(t({ size: -1, has: function () {}, keys: function () {} }));` +
				` out.push(t({ size: 1, has: 1, keys: function () {} }));` +
				` out.push(t({ size: 1, has: function () {}, keys: 1 }));` +
				` out.join("|");`,
			"1:shk|TypeError|TypeError|RangeError|TypeError|TypeError"},
		// The brand check rejects a non-Set receiver before GetSetRecord runs (the size getter must not fire).
		{"brand_check_precedes_argument",
			`var fired = false; var o = { get size() { fired = true; return 0; }, has: function () {}, keys: function () {} };` +
				` var r; try { Set.prototype.union.call(new Map(), o); r = "no"; } catch (e) { r = e.constructor.name; }` +
				` r + ",fired=" + fired;`,
			"TypeError,fired=false"},
	} {
		for _, tr := range []struct {
			name string
			opts []Option
		}{{"bytecode", nil}, {"native", []Option{WithNative()}}} {
			if got := evalStrTier(t, c.src, tr.opts...); got != c.want {
				t.Errorf("%s [%s]: got %q, want %q", c.name, tr.name, got, c.want)
			}
		}
	}
}
