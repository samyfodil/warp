package runtime

import "testing"

// TestSpreadHonoursIteratorProtocol: array/call spread (`[...x]`, `f(...x)`) is GetIterator(spreadObj, sync)
// (13.2.4.1 step 2, 13.3.8.1 step 3), so it must observe whatever @@iterator the source currently resolves
// to, and produce each element with the [[Get]] %ArrayIteratorPrototype%.next performs (23.1.5.1 step 8.b).
//
// opAppendSpread's dense fast path is guarded by forOfArrayFastEligible (the pristine-protocol predicate the
// for-of indexed lowering uses) plus densePlainRun (no hole / attributed slot / sparse tail); anything else
// drives the real protocol, which arrayIteratorNext implements. Pinned failures:
//
//   - an overridden @@iterator (instance, subclass prototype, or Array.prototype) ignored;
//   - a patched %ArrayIteratorPrototype%.next ignored;
//   - `a[Symbol.iterator] = undefined` spreading the elements instead of throwing the TypeError
//     GetIterator step 4 requires;
//   - a hole or an own index accessor read as a raw slot, so the getter never ran and the hole never
//     picked up an inherited value.
//
// Ablate: drop either half of spreadDenseElems's guard; the custom-@@iterator rows fail on the
// forOfArrayFastEligible half, the hole/accessor rows on the densePlainRun half.
// Every row checked against node and bun, on all three tiers.
func TestSpreadHonoursIteratorProtocol(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		{"subclass_prototype_iterator",
			`class L extends Array { [Symbol.iterator]() { return [9, 9][Symbol.iterator]() } }
			 var l = new L(); l.push(1, 2, 3); [...l].join(",")`, "9,9"},
		{"own_iterator",
			`var a = [1, 2, 3]; a[Symbol.iterator] = function () { return [7, 8][Symbol.iterator]() };
			 [...a].join(",")`, "7,8"},
		{"array_prototype_iterator",
			`var a = [1, 2, 3]; var old = Array.prototype[Symbol.iterator];
			 Array.prototype[Symbol.iterator] = function () {
				var i = 0;
				return { next: function () { i++; return i <= 2 ? {value: i * 5, done: false} : {value: undefined, done: true} } }
			 };
			 var r = [...a].join(","); Array.prototype[Symbol.iterator] = old; r`, "5,10"},
		{"call_spread_honours_own_iterator",
			`var a = [1, 2, 3]; a[Symbol.iterator] = function () { return [7, 8][Symbol.iterator]() };
			 function f() { return Array.prototype.join.call(arguments, ",") } f(...a)`, "7,8"},
		// An accessor next on %ArrayIteratorPrototype% must deopt the fast path too, and be read once (GetIterator step 5).
		{"accessor_array_iterator_next_read_once",
			`var n = 0; var proto = Object.getPrototypeOf([][Symbol.iterator]()); var real = proto.next;
			 Object.defineProperty(proto, "next", {get: function () { n++; return real }, configurable: true});
			 var r = [...[1, 2, 3]].join(",");
			 Object.defineProperty(proto, "next", {value: real, writable: true, configurable: true});
			 r + " reads=" + n`, "1,2,3 reads=1"},
		{"patched_array_iterator_next",
			`var a = [1, 2, 3]; var proto = Object.getPrototypeOf([][Symbol.iterator]());
			 var old = proto.next, n = 0;
			 proto.next = function () { n++; return n <= 2 ? {value: n * 10, done: false} : {value: undefined, done: true} };
			 var r = [...a].join(","); proto.next = old; r + ";" + n`, "10,20;3"},

		{"undefined_iterator_throws",
			`var a = [1, 2]; a[Symbol.iterator] = undefined;
			 var r; try { r = String([...a]) } catch (e) { r = e.constructor.name } r`, "TypeError"},
		{"null_iterator_throws",
			`var a = [1, 2]; a[Symbol.iterator] = null;
			 var r; try { r = String([...a]) } catch (e) { r = e.constructor.name } r`, "TypeError"},
		{"detached_prototype_throws",
			`var a = [1, 2]; Object.setPrototypeOf(a, Object.prototype);
			 var r; try { r = String([...a]) } catch (e) { r = e.constructor.name } r`, "TypeError"},

		{"own_index_accessor_runs",
			`var a = [1, 2, 3]; var seen = [];
			 Object.defineProperty(a, "1", {get: function () { seen.push("g"); return 22 }, configurable: true});
			 [...a].join(",") + ";" + seen.length`, "1,22,3;1"},
		{"hole_reads_through_the_prototype",
			`var a = [1, , 3]; Array.prototype[1] = "P";
			 var r = [...a].join(","); delete Array.prototype[1]; r`, "1,P,3"},
		{"sparse_tail_is_iterated",
			`var a = [1, 2]; a.length = 4; [...a].length + ";" + String(3 in [...a])`, "4;true"},

		{"plain_spread", `[...[1, 2, 3]].join(",")`, "1,2,3"},
		{"spread_in_the_middle", `[0, ...[1, 2], 9].join(",")`, "0,1,2,9"},
		{"plain_call_spread", `function f(a, b, c) { return a + "," + b + "," + c } f(...[1, 2, 3])`, "1,2,3"},
		{"empty_spread", `[...[]].length + ";" + [0, ...[], 1].join(",")`, "0;0,1"},
		{"string_spread", `[..."ab"].join("|")`, "a|b"},
		{"set_spread", `[...new Set([3, 1, 3, 2])].join(",")`, "3,1,2"},
		{"generator_spread", `function* g() { yield 1; yield 2 } [...g()].join(",")`, "1,2"},
		{"arguments_spread", `function f() { return [...arguments].join(",") } f(1, 2, 3)`, "1,2,3"},
		{"typed_array_spread", `[...new Uint8Array([1, 2, 3])].join(",")`, "1,2,3"},
		// A hole with nothing on the chain still densifies to a PRESENT undefined element.
		{"plain_hole_densifies",
			`var b = [...[1, , 3]]; b.length + ";" + String(1 in b) + ";" + String(b[1])`, "3;true;undefined"},
		// A subclass that does NOT override @@iterator takes the slow path but must agree.
		{"subclass_without_override",
			`class L extends Array {} var l = new L(); l.push(4, 5); [...l].join(",")`, "4,5"},
		// A throwing next() still propagates its own error, not the fast path's silence.
		{"throwing_next_propagates",
			`var it = {[Symbol.iterator]() { return this }, next() { throw new RangeError("x") }};
			 var r; try { r = String([...it]) } catch (e) { r = e.constructor.name } r`, "RangeError"},
	} {
		for _, tr := range tierTable() {
			if got := evalStrTier(t, c.src, tr.opts...); got != c.want {
				t.Errorf("%s [%s]: got %q, want %q", c.name, tr.name, got, c.want)
			}
		}
	}
}
