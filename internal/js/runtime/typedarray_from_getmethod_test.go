package runtime

import "testing"

// %TypedArray%.from step 5 is `? GetMethod(source, %Symbol.iterator%)`; GetMethod (7.3.11) step 3
// makes a present, non-nullish, non-callable @@iterator a TypeError, not "no iterator". The read goes
// through vm.iteratorMethod, which is GetMethod. The negative rows pin the neighbouring call sites.
//
// ABLATION: make hostTAfrom read @@iterator raw again and the first row fails with "no-throw".
func TestTypedArrayFromRejectsNonCallableIterator(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"a non-callable @@iterator throws instead of falling back to array-like", `
			var out = "";
			var shapes = [5, true, "s", {}, Symbol("s")];
			for (var i = 0; i < shapes.length; i++) {
				var src = { length: 1, 0: 7 };
				src[Symbol.iterator] = shapes[i];
				try { Uint8Array.from(src); out += "no-throw"; } catch (e) { out += e.constructor.name; }
				out += i === shapes.length - 1 ? "" : ",";
			}
			out;`, "TypeError,TypeError,TypeError,TypeError,TypeError"},

		// Negative rows: a nullish @@iterator takes the array-like branch; a callable one iterates.
		{"real iterables and array-likes are unchanged", `
			var out = "";
			out += Uint8Array.from([1, 2, 3]).join("") + ",";
			out += Uint8Array.from("123").join("") + ",";
			out += Uint8Array.from({ length: 2, 0: 7, 1: 8 }).join("") + ",";
			out += Uint8Array.from({ [Symbol.iterator]: undefined, length: 1, 0: 9 }).join("") + ",";
			out += Uint8Array.from({ [Symbol.iterator]: null, length: 1, 0: 6 }).join("") + ",";
			out += Uint8Array.from(new Set([4, 5])).join("") + ",";
			out += Uint8Array.from([1, 2], function (x) { return x * 2; }).join("");
			out;`, "123,123,78,9,6,45,24"},
		{"Array.from and the TypedArray constructor already threw and still do", `
			var out = "";
			try { Array.from({ [Symbol.iterator]: 5, length: 1, 0: 7 }); out += "no-throw"; }
			catch (e) { out += e.constructor.name; }
			out += ",";
			try { new Uint8Array({ [Symbol.iterator]: 5, length: 1, 0: 7 }); out += "no-throw"; }
			catch (e) { out += e.constructor.name; }
			out += "," + Array.from({ length: 2, 0: 1, 1: 2 }).join("");
			out;`, "TypeError,TypeError,12"},
		{"from's own argument validation is unchanged", `
			var out = "";
			try { Uint8Array.from(null); out += "no-throw"; } catch (e) { out += e.constructor.name; }
			out += ",";
			try { Uint8Array.from([1], 5); out += "no-throw"; } catch (e) { out += e.constructor.name; }
			out;`, "TypeError,TypeError"},
	})
}
