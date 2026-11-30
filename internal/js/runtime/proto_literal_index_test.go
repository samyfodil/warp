//go:build amd64 || arm64

package runtime

import "testing"

// TestProtoLiteralIndexIsSeen pins the producer side of value.ObjHasIndexedEntry.
//
// The bit's only producer is objHashAfterAppend, but the native and emulator tiers append a fresh
// object literal's properties with inline stores that bypass it (internal/compile/lower_ops.go), so
// an index-like literal key left the bit clear and forEach over a chain carrying it skipped the
// entry. An index-like key is routed to SvcDefineIndex, which funnels to the choke point, keeping
// one producer. Ablate: drop the idxLikeKey test in lowerSetProp's fresh-literal append.
func TestProtoLiteralIndexIsSeen(t *testing.T) {
	const mk = `function mk(){ var proto = {1:"P"}; Object.setPrototypeOf(proto, Array.prototype); ` +
		`var a=[0]; a.length=3; Object.setPrototypeOf(a, proto); return a; } `
	for _, c := range []struct{ name, src, want string }{
		// The load-bearing row: a hole-skipping iterator must SEE the inherited index.
		{"forEach_sees_inherited_index",
			mk + `var a=mk(); var seen=[]; a.forEach(function(v,i){ seen.push(i+":"+v); }); seen.join(",")`, "0:0,1:P"},
		{"in_operator", mk + `var a=mk(); "" + (1 in a)`, "true"},
		{"read_inherited", mk + `var a=mk(); "" + a[1]`, "P"},
		{"join_sees_it", mk + `var a=mk(); a.join("|")`, "0|P|"},
		// Same shape with the constant pools out of step: a non-string constant before the literal makes
		// OpDefineProp's key operand (a constant-pool index) differ from the key's string-pool index, so
		// the lowering's index-key test must read the right pool.
		{"pools_diverge_float",
			`function mk(){ var n=1.5e300; var proto = {1:"P"}; Object.setPrototypeOf(proto, Array.prototype); ` +
				`var a=[0]; a.length=3; Object.setPrototypeOf(a, proto); return a; } ` +
				`var a=mk(); var seen=[]; a.forEach(function(v,i){ seen.push(i+":"+v); }); seen.join(",")`, "0:0,1:P"},
		{"pools_diverge_two_floats",
			`function mk(){ var n=0.1; var m=0.2; var proto = {1:"P"}; Object.setPrototypeOf(proto, Array.prototype); ` +
				`var a=[0]; a.length=3; Object.setPrototypeOf(a, proto); return a; } ` +
				`var a=mk(); var seen=[]; a.forEach(function(v,i){ seen.push(i+":"+v); }); seen.join(",")`, "0:0,1:P"},
		// A non-index key on the same shape must still take the fast inline append and behave.
		{"named_key_control",
			`function m2(){ var proto={x:"P"}; Object.setPrototypeOf(proto, Array.prototype); var a=[0]; Object.setPrototypeOf(a, proto); return a; } var a=m2(); a.x + ":" + a.length`, "P:1"},
	} {
		for _, tr := range []struct {
			name string
			opts []Option
		}{{"bytecode", nil}, {"native", []Option{WithNative()}}} {
			if got := evalStrTier(t, c.src, tr.opts...); got != c.want {
				t.Errorf("%s [%s]: got %q, want %q (node v23.11.1)", c.name, tr.name, got, c.want)
			}
		}
	}
}
