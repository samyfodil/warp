package runtime

import "testing"

// TestStringWithNoArgument regresses the `String(x)` / `String(x).length` compiler folds: a ZERO-argument
// call is not ToString(undefined). String ( value ) step 1: if value is not present, s is the empty
// String, so `String()` is "" and `String().length` is 0; only `String(undefined)` is "undefined".
func TestStringWithNoArgument(t *testing.T) {
	got := runWithBuiltins(t, `var out = [
			JSON.stringify(String()),
			typeof String(),
			String().length,
			JSON.stringify(String(undefined)),
			String(undefined).length,
			JSON.stringify(String("ab")),
			String("ab").length,
		].join("|");
		// The .length fold also runs through the len-local scanner (a local bound to String(...)).
		var s0 = String();  var l0 = s0.length;
		var s1 = String(undefined); var l1 = s1.length;
		out += "|local:" + l0 + "," + l1;`, "out")
	want := `""|string|0|"undefined"|9|"ab"|2|local:0,9`
	if got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

// TestBoxedStringPropertyIsEnumerable regresses hostPropertyIsEnumerable: a String exotic object's
// indexed own properties live in [[StringData]], not in the entry chain, so the ordinary own-property
// lookup missed them and reported enumerable:false — contradicting for-in and
// getOwnPropertyDescriptor, which both consult StringGetOwnProperty ([[GetOwnProperty]] step 3).
func TestBoxedStringPropertyIsEnumerable(t *testing.T) {
	got := runWithBuiltins(t, `var s = new String("abc");
		var pie = Object.prototype.propertyIsEnumerable;
		var forIn = []; for (var k in s) forIn.push(k);
		var out = [
			pie.call(s, "0"), pie.call(s, "1"), pie.call(s, "2"),
			pie.call(s, "3"),      // past the end: not an own property
			pie.call(s, "length"), // an ordinary own property, non-enumerable
			pie.call(s, "-0"),     // not a canonical index
			Object.getOwnPropertyDescriptor(s, "0").enumerable,
			forIn.join("+"),
		].join("|");`, "out")
	if want := "true|true|true|false|false|false|true|0+1+2"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
