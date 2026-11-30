package runtime

import "testing"

// TestDateToGMTStringIsToUTCString: Annex B B.2.3.3 says "The initial value of the "toGMTString"
// property is %Date.prototype.toUTCString%" — the identical function object, which is also what
// test262 annexB/built-ins/Date/prototype/toGMTString/value.js asserts.
//
// Both `want`s are what node 23.11 and bun 1.3.13 produce. The descriptor row is the NEGATIVE half —
// aliasing must leave a writable, non-enumerable, configurable data property behind, exactly as
// defineMethods produced, and must not disturb name/length (which come from toUTCString now).
func TestDateToGMTStringIsToUTCString(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		{"identity_and_name",
			`[Date.prototype.toGMTString===Date.prototype.toUTCString,
			  Date.prototype.toGMTString.name, Date.prototype.toGMTString.length].join('|')`,
			"true|toUTCString|0"},
		{"descriptor_and_behaviour",
			`var d=Object.getOwnPropertyDescriptor(Date.prototype,'toGMTString');
			 [d.writable,d.enumerable,d.configurable,new Date(0).toGMTString()].join('|')`,
			"true|false|true|Thu, 01 Jan 1970 00:00:00 GMT"},
	} {
		if got := evalStr(t, c.src); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
