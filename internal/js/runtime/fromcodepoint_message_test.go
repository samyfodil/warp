package runtime

import "testing"

// String.fromCodePoint's RangeError names the number it refused, as V8's does (node 23.11's
// messages).
func TestFromCodePointMessage(t *testing.T) {
	for _, c := range []struct{ arg, want string }{
		{"0x110000", "1114112"}, {"-1", "-1"}, {"1.5", "1.5"}, {"NaN", "NaN"}, {"Infinity", "Infinity"},
		{"'1e9'", "1000000000"}, {"{valueOf() { return -5 }}", "-5"}, {"2 ** 53", "9007199254740992"},
	} {
		got := runBuiltinsStr(t, `var r; try { String.fromCodePoint(`+c.arg+`) } catch (e) { r = e.constructor.name + ": " + e.message } r`)
		if want := "RangeError: Invalid code point " + c.want; got != want {
			t.Errorf("%s: got %q, want %q", c.arg, got, want)
		}
	}
}
