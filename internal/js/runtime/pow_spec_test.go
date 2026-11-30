package runtime

import "testing"

// TestPowSpecialValues covers Number::exponentiate (ECMA-262) steps 1–12: the whole grid of bases ×
// exponents whose answer is a SPECIAL value (NaN, ±0, ±Inf, ±1) and is therefore decided entirely by
// memFPow's guards, not by the x87 core's approximation — so the three tiers must agree EXACTLY and
// match the spec. Both operands are read out of arrays so the operation is a dynamic OpPow (the arm
// lowerNumericDyn takes); a constant-folded `**` would not exercise the native emitter at all.
//
// The want string is generated from the spec (cross-checked against V8) — one entry per grid cell,
// in row-major order over bases then exponents.
func TestPowSpecialValues(t *testing.T) {
	const src = `(function(){
		var bases = [NaN, 0, -0, 1, -1, 0.5, -0.5, 2, -2, Infinity, -Infinity];
		var exps  = [NaN, 0, -0, 1, -1, 2, -2, 3, -3, 0.5, -0.5, Infinity, -Infinity,
		             1e19, -1e19, 9007199254740993];
		var special = {"NaN":1, "0":1, "-0":1, "Infinity":1, "-Infinity":1, "1":1, "-1":1};
		var out = [];
		for (var i = 0; i < bases.length; i++) {
			for (var j = 0; j < exps.length; j++) {
				var v = bases[i] ** exps[j];
				var s = (v === 0 && 1/v < 0) ? "-0" : String(v);
				if (special[s]) { out.push(s); }
			}
		}
		return out.join(",");
	})()`
	const want = "NaN,1,1,NaN,NaN,NaN,NaN,NaN,NaN,NaN,NaN,NaN,NaN,NaN,NaN,NaN,NaN,1,1,0,Infinity,0," +
		"Infinity,0,Infinity,0,Infinity,0,Infinity,0,Infinity,0,NaN,1,1,-0,-Infinity,0,Infinity,-0," +
		"-Infinity,0,Infinity,0,Infinity,0,Infinity,0,NaN,1,1,1,1,1,1,1,1,1,1,NaN,NaN,1,1,1,NaN,1,1," +
		"-1,-1,1,1,-1,-1,NaN,NaN,NaN,NaN,1,1,1,NaN,1,1,0,Infinity,0,Infinity,0,NaN,1,1,NaN,NaN,0," +
		"Infinity,0,Infinity,0,NaN,1,1,Infinity,0,Infinity,0,Infinity,NaN,1,1,NaN,NaN,Infinity,0," +
		"Infinity,0,Infinity,NaN,1,1,Infinity,0,Infinity,0,Infinity,0,Infinity,0,Infinity,0,Infinity," +
		"0,Infinity,NaN,1,1,-Infinity,-0,Infinity,0,-Infinity,-0,Infinity,0,Infinity,0,Infinity,0,Infinity"

	bc, nat := runStringTiers(t, src)
	if bc != nat {
		t.Fatalf("tier divergence:\n bytecode=%s\n   native=%s", bc, nat)
	}
	if bc != want {
		t.Fatalf("got  %s\nwant %s", bc, want)
	}
}

// TestPowOrdinaryValues spot-checks step 13 (the x87 core) on exactly-representable results. Native
// ** is only ULP-close to math.Pow in general, so this stays on values every algorithm nails; the
// point is that the reordered guards still route ordinary inputs — including a negative base with an
// odd/even integer exponent, whose sign comes from the shared flip — into the core.
func TestPowOrdinaryValues(t *testing.T) {
	const src = `(function(){
		var b = [2, -2, 3, -3, 10, 0.5, -0.5, 1, -1];
		var e = [1, 2, 3, -1, -2, 0.5, 4];
		var out = [];
		for (var i = 0; i < b.length; i++) {
			for (var j = 0; j < e.length; j++) { out.push(b[i] ** e[j]); }
		}
		return out.join(",");
	})()`
	bc, nat := runStringTiers(t, src)
	if bc != nat {
		t.Fatalf("tier divergence:\n bytecode=%s\n   native=%s", bc, nat)
	}
	const want = "2,4,8,0.5,0.25,1.4142135623730951,16," +
		"-2,4,-8,-0.5,0.25,NaN,16," +
		"3,9,27,0.3333333333333333,0.1111111111111111,1.7320508075688772,81," +
		"-3,9,-27,-0.3333333333333333,0.1111111111111111,NaN,81," +
		"10,100,1000,0.1,0.01,3.1622776601683795,10000," +
		"0.5,0.25,0.125,2,4,0.7071067811865476,0.0625," +
		"-0.5,0.25,-0.125,-2,4,NaN,0.0625," +
		"1,1,1,1,1,1,1," +
		"-1,1,-1,-1,1,NaN,1"
	if bc != want {
		t.Fatalf("got  %s\nwant %s", bc, want)
	}
}
