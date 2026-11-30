package js

import "testing"

// taSortSrc checks sort() and toSorted() with no comparator against the default order applied through a
// comparator (the generic path), for every element type, -0 and +0, infinities and NaN, and a subarray.
// Under node v26 it prints "ok 5,1,3,9,7".
const taSortSrc = `(function () {
var kinds = [Int8Array, Uint8Array, Uint8ClampedArray, Int16Array, Uint16Array, Int32Array, Uint32Array,
  Float32Array, Float64Array, BigInt64Array, BigUint64Array];
function ref(a, b) {
  if (typeof a === "bigint") return a < b ? -1 : a > b ? 1 : 0;
  if (a !== a) return b !== b ? 0 : 1;
  if (b !== b) return -1;
  if (a < b) return -1;
  if (a > b) return 1;
  if (a === 0 && Object.is(a, -0) !== Object.is(b, -0)) return Object.is(a, -0) ? -1 : 1;
  return 0;
}
var seed = 7;
function rnd() { seed = (seed * 1103515245 + 12345) % 2147483648; return seed; }
var bad = [];
for (var K of kinds) {
  for (var n of [0, 1, 2, 3, 17, 1000]) {
    for (var withNaN of [false, true]) {
      var t = new K(n);
      for (var i = 0; i < n; i++) {
        var r = rnd();
        if (K === BigInt64Array) t[i] = BigInt(r) - 1073741824n;
        else if (K === BigUint64Array) t[i] = BigInt(r) * 4294967296n + BigInt(r % 1000);
        else if (K === Float32Array || K === Float64Array) {
          var c = r % 9;
          t[i] = c === 0 ? -0 : c === 1 ? 0 : c === 2 ? Infinity : c === 3 ? -Infinity : c === 4 && withNaN ? NaN : (r % 2001 - 1000) / 7;
        } else t[i] = r % 600 - 300;
      }
      var want = Array.from(t).sort(ref), sorted = t.toSorted(), inPlace = t.slice().sort();
      for (var i = 0; i < n; i++) {
        if (!Object.is(sorted[i], want[i]) || !Object.is(inPlace[i], want[i])) {
          bad.push(K.name + " n=" + n + " nan=" + withNaN + " i=" + i + ": " + sorted[i] + " " + inPlace[i] + ", want " + want[i]);
          break;
        }
      }
    }
  }
}
var u = new Int32Array([5, 3, 9, 1, 7]);
u.subarray(1, 4).sort();
return (bad.length ? bad.join("; ") : "ok") + " " + u.join();
})()`

func TestTypedArraySortDefaultOrder(t *testing.T) {
	for _, tier := range []struct {
		name string
		opts []Option
	}{{"native", nil}, {"bytecode", []Option{WithInterpreterOnly()}}} {
		t.Run(tier.name, func(t *testing.T) {
			r := newRT(t, tier.opts...)
			got, err := r.RunString(taSortSrc)
			if err != nil {
				t.Fatal(err)
			}
			if got.String() != "ok 5,1,3,9,7" {
				t.Fatalf("got %s", got.String())
			}
		})
	}
}
