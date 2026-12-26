package js

import "testing"

// TestOperandPrimitiveSurvivesCollection applies operators whose left operand converts to a string
// or BigInt it makes fresh, and whose right operand converts through a valueOf that allocates
// enough to collect: the left primitive, held by the operator alone while the right one converts,
// must live through it.
func TestOperandPrimitiveSurvivesCollection(t *testing.T) {
	for _, tc := range []struct{ name, expr, want string }{
		{"add", `(strLeft + right('!')).slice(0, 12)`, "left-side-xx"},
		{"less", `String(strLeft < right('m')) + String(strLeft > right('m'))`, "truefalse"},
		{"mul", `String(bigLeft * right(3n))`, "30000000000000000000000000000000000000021"},
		{"pow", `String(bigLeft ** right(1n))`, "10000000000000000000000000000000000000007"},
		{"or", `String(bigLeft | right(0n))`, "10000000000000000000000000000000000000007"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, err := New()
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			v, err := r.RunScript("operands.js", `
function churn() {
	for (let round = 0; round < 6; round++) {
		let a = [];
		for (let k = 0; k < 20000; k++) a.push({ s: ['junk', k, 'x'.repeat(40)].join('-'), b: 10n ** 40n + BigInt(k) });
	}
}
const strLeft = { valueOf() { return ['left', 'side', 'x'.repeat(40)].join('-'); } };
const bigLeft = { valueOf() { return 10n ** 40n + 7n; } };
const right = (v) => ({ valueOf() { churn(); return v; } });
`+tc.expr)
			if err != nil {
				t.Fatal(err)
			}
			if got := v.String(); got != tc.want {
				t.Fatalf("got %q\nwant %q", got, tc.want)
			}
		})
	}
}
