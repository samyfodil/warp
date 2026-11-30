package runtime

import "testing"

// TestArrayMutatorsHonourInheritedIndex: every Array.prototype mutator writes elements with Set(O, Pk, v, true)
// (push 23.1.3.23 step 4.c, unshift 4.e.iv, fill 23.1.3.6 step 8.c, splice 23.1.3.28 steps 13-15), so a non-writable
// inherited index must make the write throw a TypeError. Two leaks let it land: (1) idxSetResult finished the write with
// setWithReceiver, whose chain walk sees only named entries, while an index property on an array ancestor lives in its
// element vector (it now uses setArrayElem and arraySetInherited); (2) chainHasIndexed had no arm for an ancestor in
// sparse (dictionary) mode. fill/splice also dropped the [[Set]] result; idxSetThrow is the only store form left.
//
// Ablate: put `setWithReceiver` back in idxSetResult, drop the arrayDict arm from chainHasIndexed, or drop the ok in
// hostArrayFill.
func TestArrayMutatorsHonourInheritedIndex(t *testing.T) {
	// def/undef bracket each row: Array.prototype is realm-global state.
	const def = `Object.defineProperty(Array.prototype, "0", {value: "P", writable: false, configurable: true}); `
	for _, c := range []struct{ name, src, want string }{
		{"push_throws",
			def + `var a = [], r; try { a.push(1); r = "pushed:" + a.length + ":" + a[0] } catch (e) { r = e.constructor.name }
			 delete Array.prototype[0]; r`, "TypeError"},
		{"unshift_throws",
			def + `var a = [], r; try { a.unshift(1); r = "un:" + a.length + ":" + a[0] } catch (e) { r = e.constructor.name }
			 delete Array.prototype[0]; r`, "TypeError"},
		{"fill_throws",
			def + `var a = []; a.length = 1; var r; try { a.fill(1); r = "fill-ok:" + a[0] } catch (e) { r = e.constructor.name }
			 delete Array.prototype[0]; r`, "TypeError"},
		{"push_at_a_non_zero_index_throws",
			`Object.defineProperty(Array.prototype, "3", {value: "P", writable: false, configurable: true});
			 var a = [0, 1, 2], r; try { a.push(9); r = "ok:" + a.length + ":" + a[3] } catch (e) { r = e.constructor.name }
			 delete Array.prototype[3]; r`, "TypeError"},
		// splice's element shift is the same Set(..., true); the inherited "2" blocks the move into slot 2.
		{"splice_throws",
			`Object.defineProperty(Array.prototype, "2", {value: "P", writable: false, configurable: true});
			 var a = [1, 2], r; try { a.splice(0, 0, 9); r = "ok:" + a.join("|") } catch (e) { r = e.constructor.name }
			 delete Array.prototype[2]; r`, "TypeError"},
		// The chain check is memoized per receiver; a receiver warmed earlier must not keep answering "clean".
		{"a_warmed_receiver_sees_a_later_prototype_index",
			`var a = []; a.push(0);
			 Object.defineProperty(Array.prototype, "1", {value: "P", writable: false, configurable: true});
			 var r; try { a.push(1); r = "pushed:" + a.length + ":" + a[1] } catch (e) { r = e.constructor.name }
			 delete Array.prototype[1]; r`, "TypeError"},
		// The ancestor is a sparse array, so its index properties live in a dictionary.
		{"sparse_dict_ancestor_blocks_the_write",
			`var proto = []; proto[100000] = "far";
			 Object.defineProperty(proto, "1", {value: "P", writable: false, configurable: true});
			 var a = []; Object.setPrototypeOf(a, proto); a.push("x");
			 var r; try { a.push("y"); r = "ok:" + a.length + ":" + a[1] } catch (e) { r = e.constructor.name }
			 r`, "TypeError"},
		// The non-array ancestor case (a named entry) must keep working.
		{"non_array_ancestor_still_throws",
			`Object.defineProperty(Object.prototype, "0", {value: "P", writable: false, configurable: true});
			 var a = [], r; try { a.push(1); r = "pushed:" + a.length } catch (e) { r = e.constructor.name }
			 delete Object.prototype[0]; r`, "TypeError"},

		// NEGATIVE: an inherited index that does not block: a setter runs with this = the array and creates no own element,
		// and an inherited writable data property is merely shadowed.
		{"inherited_setter_runs_and_creates_no_element",
			`var seen = "";
			 Object.defineProperty(Array.prototype, "0", {set: function (v) { seen += "|" + v },
			                                              get: function () { return "G" }, configurable: true});
			 var a = []; a.push(7);
			 var r = "seen:" + seen + ":len:" + a.length + ":v:" + a[0] + ":own:" + a.hasOwnProperty("0");
			 delete Array.prototype[0]; r`, "seen:|7:len:1:v:G:own:false"},
		{"inherited_writable_index_is_shadowed",
			`Object.defineProperty(Array.prototype, "0", {value: "P", writable: true, configurable: true});
			 var a = []; a.push(1);
			 var r = "len:" + a.length + ":own:" + a.hasOwnProperty("0") + ":v:" + a[0] + ":proto:" + Array.prototype[0];
			 delete Array.prototype[0]; r`, "len:1:own:true:v:1:proto:P"},
		{"plain_assignment_is_unchanged",
			def + `var a = [], r; try { a[0] = 1; r = "assigned:" + a.length + ":" + a[0] } catch (e) { r = e.constructor.name }
			 delete Array.prototype[0]; r`, "assigned:0:P"},

		// ── NEGATIVE: the ordinary fast paths ──
		{"plain_push_and_unshift", `var a = [1, 2]; a.push(3, 4); a.unshift(0); a.join(",") + ":" + a.length`, "0,1,2,3,4:5"},
		{"plain_fill", `var a = [1, 2, 3, 4, 5]; a.fill(0, 1, 3); a.join(",")`, "1,0,0,4,5"},
		{"plain_splice", `var a = [1, 2, 3, 4]; var removed = a.splice(1, 2, "x", "y", "z");
			 [a.join(","), removed.join(","), a.length].join("|")`, "1,x,y,z,4|2,3|5"},
		{"frozen_array_push_throws", `var a = Object.freeze([1]); var r;
			 try { a.push(2); r = "ok:" + a.length } catch (e) { r = e.constructor.name } r`, "TypeError"},
		{"generic_array_like_push", `var o = {length: 2, 0: "a", 1: "b"}; Array.prototype.push.call(o, "c");
			 [o.length, o[2], Array.prototype.join.call(o, ",")].join("|")`, "3|c|a,b,c"},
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
