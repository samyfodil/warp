//go:build arm64 || amd64

package runtime

import "testing"

// TestInInternedKeys: `in` with an interned key answers from the key's ref (internedHasKey) as from
// its text: "length" of an array, a sparse array, a string wrapper and a typed array, a plain and an
// inherited name, a proxy's has trap, and the keys the fast path leaves to the text (an index, "-0",
// a key built at run time).
func TestInInternedKeys(t *testing.T) {
	src := `var log = []; var sparse = []; sparse[100000] = 1;
		var p = new Proxy({}, {has(t, k) { log.push(k); return k === "x"; }});
		var ta = new Uint8Array(2), proto = {inh: 1}, o = Object.create(proto); o.own = 1;
		function f() { return [
			"length" in [1], "length" in sparse, "length" in new String("ab"), "length" in ta, "length" in {},
			"own" in o, "inh" in o, "nope" in o, "x" in p, "y" in p,
			"0" in [1], "1" in [1], "-0" in ta, "0" in ta, "length" in function () {}, ("len" + "gth") in [1],
		].map(Number).join("") + log.join(); }
		var r; for (var i = 0; i < 3; i++) r = f(); r`
	const want = "1111011010100111x,y,x,y,x,y"
	p := compileProgram(t, src)
	for _, native := range []bool{false, true} {
		if got := runGetPropProgram(t, p, native); got != want {
			t.Fatalf("native=%v: %q, want %q", native, got, want)
		}
	}
}
