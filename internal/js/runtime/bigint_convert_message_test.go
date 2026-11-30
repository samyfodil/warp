package runtime

import "testing"

// ToBigInt's TypeError names the primitive it could not convert, as V8's does: BigInt.asIntN and a
// BigInt64Array store refuse a Number, and every ToBigInt refuses undefined, null and a symbol.
// Each row is node 23.11's message.
func TestBigIntConvertMessage(t *testing.T) {
	cases := []struct{ src, want string }{
		{`BigInt.asIntN(64, 1)`, "Cannot convert 1 to a BigInt"},
		{`BigInt.asUintN(8, -0)`, "Cannot convert 0 to a BigInt"},
		{`BigInt.asIntN(64, {valueOf() { return 1.5 }})`, "Cannot convert 1.5 to a BigInt"},
		{`new BigInt64Array(1)[0] = NaN`, "Cannot convert NaN to a BigInt"},
		{`BigInt.asIntN(64, undefined)`, "Cannot convert undefined to a BigInt"},
		{`BigInt(null)`, "Cannot convert null to a BigInt"},
		{`BigInt(Symbol("a"))`, "Cannot convert Symbol(a) to a BigInt"},
	}
	for _, c := range cases {
		got := runBuiltinsStr(t, `var r; try { `+c.src+` } catch (e) { r = e.constructor.name + ": " + e.message } r`)
		if got != "TypeError: "+c.want {
			t.Errorf("%s: got %q, want %q", c.src, got, "TypeError: "+c.want)
		}
	}
}
