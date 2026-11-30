package runtime

import "testing"

// TestArraySliceSetsResultLength: Array.prototype.slice (ES2024 23.1.3.25) finishes with step 15,
// `Perform ? Set(A, "length", n, true)`, where n counts the source slots walked, holes included. Without it: (1) a
// species constructor ignoring its length argument yields the non-hole count; (2) a non-Array species result has no
// "length"; (3) a species length setter never runs; (4) a frozen species result must raise a TypeError (the all-holes
// row pins the step in isolation). hostArraySplice and hostArrayConcat already called setSeqLengthThrow.
//
// Ablate: delete the `vm.setSeqLengthThrow(out.Ref(), n)` call at the end of hostArraySlice; the positive rows fail.
func TestArraySliceSetsResultLength(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		// A species constructor that drops its length argument: step 15 has to stretch the result back to 3.
		{"species_ignoring_length",
			`class M extends Array { constructor(n) { super() } }
			 var a = new M(); a.push(1); a.length = 3;
			 String(a.slice(0).length)`, "3"},
		{"non_array_species",
			`function C() {}
			 var a = [1, 2, 3]; a.constructor = C; C[Symbol.species] = C;
			 var r = a.slice(1);
			 r.length + "|" + r[0] + "|" + r[1] + "|" + Array.isArray(r)`, "2|2|3|false"},
		{"length_setter_runs",
			`var log = "";
			 function C(n) { Object.defineProperty(this, "length",
			     {set: function (v) { log += "setlen:" + v }, get: function () { return 99 }, configurable: true}) }
			 var a = [1, 2]; a.constructor = C; C[Symbol.species] = C;
			 var r = a.slice(0);
			 log + "|" + r.length`, "setlen:2|99"},
		// Throw=true. The source is all holes, so step 15 is the only thing that can fail.
		{"frozen_species_result_throws",
			`function C(n) { Object.freeze(this) }
			 var a = []; a.length = 2; a.constructor = C; C[Symbol.species] = C;
			 var r = "none"; try { a.slice(0) } catch (e) { r = e.constructor.name } r`, "TypeError"},
		{"throwing_length_setter_propagates",
			`function C(n) { Object.defineProperty(this, "length",
			     {set: function (v) { throw new RangeError("no") }, get: function () { return 7 }, configurable: true}) }
			 var a = [1, 2]; a.constructor = C; C[Symbol.species] = C;
			 var r = "none"; try { a.slice(0) } catch (e) { r = e.constructor.name } r`, "RangeError"},
		// A non-writable "length" whose value already matches still fails: OrdinarySetWithOwnDescriptor rejects on [[Writable]] alone.
		{"non_writable_matching_length_still_throws",
			`function C(n) { Object.defineProperty(this, "length", {value: 2, writable: false, configurable: true}) }
			 var a = [1, 2]; a.constructor = C; C[Symbol.species] = C;
			 var r = "none"; try { a.slice(0) } catch (e) { r = e.constructor.name } r`, "TypeError"},
		// The Set is proxy-aware and lands after the element defines: two defineProperty traps, then one set trap for "length".
		{"proxy_species_sees_the_length_set_last",
			`var log = "";
			 function C(n) {
			   return new Proxy({}, {
			     set: function (t, k, v) { log += "[set " + String(k) + "=" + v + "]"; t[k] = v; return true },
			     defineProperty: function (t, k, d) { log += "[def " + String(k) + "]"; Object.defineProperty(t, k, d); return true }})
			 }
			 var a = [1, 2]; a.constructor = C; C[Symbol.species] = C;
			 var r = a.slice(0);
			 log + "|" + r.length + "|" + r[0] + "|" + r[1]`, "[def 0][def 1][set length=2]|2|1|2"},
		{"holes_count_toward_n",
			`function C(n) {}
			 var a = [1]; a.length = 5; a.constructor = C; C[Symbol.species] = C;
			 var r = a.slice(1);
			 r.length + "|" + (0 in r)`, "4|false"},

		{"plain_slice", `var a = [1, 2, 3, 4, 5]; var r = a.slice(1, 4);
			 r.length + "|" + r.join(",") + "|" + a.join(",")`, "3|2,3,4|1,2,3,4,5"},
		{"holes_are_preserved", `var a = [1, , 3]; var r = a.slice(0);
			 r.length + "|" + (0 in r) + "|" + (1 in r) + "|" + (2 in r)`, "3|true|false|true"},
		{"empty_and_out_of_range_windows", `var a = [1, 2, 3];
			 a.slice(2, 1).length + "|" + a.slice(10).length + "|" + a.slice(-2).join(",")`, "0|0|2,3"},
		{"generic_array_like", `var o = {0: "a", 2: "c", length: 4};
			 var r = Array.prototype.slice.call(o, 0);
			 r.length + "|" + Array.isArray(r) + "|" + (1 in r) + "|" + r.join(",")`, "4|true|false|a,,c,"},
		{"boxed_string_receiver", `var r = Array.prototype.slice.call("hello", 1, 3);
			 r.length + "|" + r.join(",")`, "2|e,l"},
		// A subclass result is still an ordinary array: length must not be double-set and the species link must survive.
		{"array_subclass_result", `class M extends Array {}
			 var a = M.from([1, 2, 3]); var r = a.slice(1);
			 r.length + "|" + r.join(",") + "|" + (r instanceof M)`, "2|2,3|true"},
		// Slicing a frozen source gives a fresh, extensible array.
		{"frozen_source_yields_a_mutable_result", `var a = Object.freeze([1, 2, 3]); var r = a.slice(0);
			 r.push(4); r.length + "|" + r.join(",")`, "4|1,2,3,4"},
		{"splice_and_concat_are_unchanged", `var a = [1, 2, 3, 4];
			 var removed = a.splice(1, 2, "x"); var c = [1].concat([2, 3], 4);
			 removed.join(",") + "|" + a.join(",") + "|" + c.length + "|" + c.join(",")`, "2,3|1,x,4|4|1,2,3,4"},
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

// TestArrayFillAndSpliceThrowOnAnOwnReadOnlyIndex pins the own-property face of the same [[Set]] discipline: fill
// 23.1.3.7 step 8.c and splice 23.1.3.30 (15.b.iv, 17.b) use Set(..., true), so a non-writable own index must raise a
// TypeError. TestArrayMutatorsHonourInheritedIndex covers the inherited branch; this is the dense-store rejection in
// setArrayElem.
//
// Ablate: in hostArrayFill, spliceMove and hostArraySplice's insert loop, swap idxSetThrow for a bare vm.idxSetResult
// that drops the boolean.
//
// An abrupt Set aborts the method where it stands without rollback: fill on `[1,2,3]` with a read-only index 1 has
// already written index 0 (`9,2,3`), and splice's high-to-low shift lands `3` at index 3 before failing.
func TestArrayFillAndSpliceThrowOnAnOwnReadOnlyIndex(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		{"fill_on_a_frozen_array",
			`var a = Object.freeze([1]); var r = "none";
			 try { a.fill(0) } catch (e) { r = e.constructor.name }
			 r + "|" + a.join(",")`, "TypeError|1"},
		{"fill_stops_at_the_first_read_only_index",
			`var a = [1, 2]; Object.defineProperty(a, 0, {writable: false}); var r = "none";
			 try { a.fill(9) } catch (e) { r = e.constructor.name }
			 r + "|" + a.join(",")`, "TypeError|1,2"},
		{"fill_keeps_what_it_wrote_before_the_throw",
			`var a = [1, 2, 3]; Object.defineProperty(a, 1, {writable: false}); var r = "none";
			 try { a.fill(9) } catch (e) { r = e.constructor.name }
			 r + "|" + a.join(",")`, "TypeError|9,2,3"},
		// The shift: deleting index 0 moves index 1 down into it, which the read-only slot rejects before anything moves.
		{"splice_shift_aborts_before_it_corrupts_the_array",
			`var a = [1, 2, 3]; Object.defineProperty(a, 0, {writable: false}); var r = "none";
			 try { a.splice(0, 1) } catch (e) { r = e.constructor.name }
			 r + "|" + a.join(",") + "|" + a.length`, "TypeError|1,2,3|3"},
		{"splice_insert_throws",
			`var a = [1, 2, 3]; Object.defineProperty(a, 0, {writable: false}); var r = "none";
			 try { a.splice(0, 1, "x") } catch (e) { r = e.constructor.name }
			 r + "|" + a.join(",") + "|" + a.length`, "TypeError|1,2,3|3"},
		{"splice_growing_shift_throws_at_the_read_only_slot",
			`var a = [1, 2, 3]; Object.defineProperty(a, 2, {writable: false}); var r = "none";
			 try { a.splice(0, 0, "x") } catch (e) { r = e.constructor.name }
			 r + "|" + a.join(",") + "|" + a.length`, "TypeError|1,2,3,3|4"},
		{"fill_on_a_frozen_array_like",
			`var o = Object.freeze({0: "a", 1: "b", length: 2}); var r = "none";
			 try { Array.prototype.fill.call(o, "z") } catch (e) { r = e.constructor.name }
			 r + "|" + o[0] + "," + o[1]`, "TypeError|a,b"},

		{"plain_fill", `var a = [1, 2, 3, 4, 5]; a.fill(0, 1, 3);
			 a.join(",") + "|" + [1, 2, 3].fill(7).join(",")`, "1,0,0,4,5|7,7,7"},
		{"plain_splice", `var a = [1, 2, 3, 4]; var removed = a.splice(1, 2, "x", "y", "z");
			 a.join(",") + "|" + removed.join(",") + "|" + a.length`, "1,x,y,z,4|2,3|5"},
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
