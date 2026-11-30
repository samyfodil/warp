package runtime

import (
	"fmt"
	"math"
	"math/big"
	"strings"
	"testing"
)

// TestNumberToStringRadixShortest: Number::toString(x, radix) (6.1.6.1.20) is fully specified for
// every radix since ES2023 — step 5 asks for the integers n, k, s with radix^(k-1) ≤ s < radix^k and
// 𝔽(s × radix^(n-k)) = x, "and k is as small as possible": the shortest digit string that reads back
// as x, the base-radix analogue of what strconv gives for base 10.
//
// shortestRadixDigits grows k from 1 and stops at the first k whose nearest grid point reads back as x,
// in exact big.Rat/big.Int arithmetic. It terminates by construction: one more digit divides the grid by
// radix, and once the grid is finer than an ULP of x the nearest point is inside x's round-to-nearest
// interval. Integers below 2^53 skip it — their interval is narrower than 1, so no coarser grid can land
// in it and the exact digits already ARE the answer.
//
// Two rows below deliberately disagree with the reference engines, which disagree with each other here
// (on a 2940-row sweep of 2^50..2^70 across all radices, node and bun differ on 1477 rows):
//
//   - radix_pow2_60_base36: bun 1.3.13 prints the exact value "8rc4kbdvss1s" (k=12); the shortest that
//     round-trips is node's "8rc4kbdvss00" (k=10), which is what step 5 asks for.
//   - integer_above_2p53_is_shortest: both engines print the exact 34-digit base-3 form of 2^53; a
//     33-digit s followed by one zero also reads back as 2^53, so step 5's minimal k rules the exact
//     form out. V8 applies the same shortening only once the integer exceeds ~2^53 × radix.
//
// Ablate: restore the `for i := 0; i < 1100 && frac > 0; i++ { frac *= r }` loop — fraction_length,
// odd_radix_lengths, no_digit_blowup and fraction_is_shortest_roundtrip all fail.
// Every other row checked against node 23.11 and bun 1.3.13, which agree on all of them.
func TestNumberToStringRadixShortest(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		// ── the fraction is the shortest round-tripping digit string, not a 1100-digit expansion ──
		{"fraction_is_shortest_roundtrip", `(123456.789).toString(36)`, "2n9c.sejl0v4"},
		{"fraction_length_is_bounded",
			`[(0.1).toString(3).length, (0.1).toString(3)].join(":")`,
			"36:0.0022002200220022002200220022002201"},
		// A fixed-iteration expansion would give 1100+ digits for every radix that does not divide a power of two.
		{"no_digit_blowup",
			`var m = 0; for (var r = 2; r <= 36; r++) m = Math.max(m, (0.1).toString(r).length); String(m)`,
			"57"}, // radix 2 is the longest: 0.1 needs its full 53-bit significand
		{"odd_radix_lengths",
			`var a = []; [3,7,11,13,15,17,19,21,23,27,29,33,35].forEach(function (r) { a.push((0.1).toString(r).length) }); a.join(",")`,
			"36,22,19,17,17,16,15,15,15,14,13,13,13"},
		{"thirds", `[(1/3).toString(3), (2/3).toString(9), (1/7).toString(7)].join(",")`, "0.1,0.6,0.1"},

		// ── an exactly representable fraction is exact, with no invented trailing digits ──
		{"exact_dyadic_fractions",
			`[(0.5).toString(2), (0.25).toString(2), (255.5).toString(16), (-255.5).toString(16)].join(",")`,
			"0.1,0.01,ff.8,-ff.8"},

		// ── integers below 2^53 take the fast path and must be byte-for-byte the exact digits ──
		{"small_integers_exact",
			`[(255).toString(16), (0).toString(2), (1).toString(36), (35).toString(36), (-255).toString(16)].join(",")`,
			"ff,0,1,z,-ff"},
		{"specials",
			`[NaN.toString(2), Infinity.toString(2), (-Infinity).toString(2), (-0).toString(2)].join(",")`,
			"NaN,Infinity,-Infinity,0"}, // -0 renders "0": step 2 fires before the sign test
		{"lengths_of_big_powers",
			`[(1e21).toString(2).length, (1e100).toString(36).length].join(",")`, "70,65"},

		// ── the two documented step-5 divergences (see the doc comment) ──
		{"pow2_60_base36", `Math.pow(2,60).toString(36)`, "8rc4kbdvss00"},
		{"integer_above_2p53_is_shortest",
			`Math.pow(2,53).toString(3)`, "1121202011211211122211100012101120"},

		// NEGATIVE row: radix 10 is a different algorithm (ToString) and must not have moved.
		{"radix_10_untouched",
			`[(123456.789).toString(10), (0.1).toString(10), (1e21).toString(10)].join(",")`,
			"123456.789,0.1,1e+21"},
	} {
		if got := evalStr(t, c.src); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

// TestNumberToStringRadixRoundTrips is the property behind step 5 that the table above can only sample,
// checked over 35 radices × 40 magnitudes × 6 shapes = 8400 values against an EXACT oracle.
//
// The read-back is exact big.Rat arithmetic in Go, not JS, so the engine's own rounding cannot be
// laundered through the builtins under test. Every one of step 5's three requirements is asserted on
// the exact value of the digits:
//
//	round-trip  𝔽(s × radix^(n−k)) = x, bit for bit
//	minimal k   no (k−1)-digit string on the coarser grid reads back as x
//	closest     of the k-digit grid points that DO name x, s is one of the nearest
func TestNumberToStringRadixRoundTrips(t *testing.T) {
	shapes := func(i int) []float64 {
		f := float64(i)
		return []float64{f, f / 7, f / 1024, f * 1e9, 1 / f, -f / 3}
	}
	checked := 0
	for radix := 2; radix <= 36; radix++ {
		// One eval per radix keeps every joined batch small; the JS shapes must match shapes() exactly.
		src := fmt.Sprintf(`var out = [];
			for (var i = 1; i <= 40; i++) {
				var xs = [i, i / 7, i / 1024, i * 1e9, 1 / i, -i / 3];
				for (var j = 0; j < xs.length; j++) out.push(xs[j].toString(%d));
			}
			out.join("|")`, radix)
		got := strings.Split(evalStr(t, src), "|")
		if want := 40 * len(shapes(1)); len(got) != want {
			t.Fatalf("radix %d: got %d strings, want %d", radix, len(got), want)
		}
		k := 0
		for i := 1; i <= 40; i++ {
			for _, x := range shapes(i) {
				checkRadixStep5(t, got[k], x, radix)
				k++
				checked++
			}
		}
	}
	t.Logf("%d (value, radix) pairs satisfy round-trip + minimal-k + closest", checked)
}

// oracleRatPow is radix^e as an exact rational. Deliberately NOT the production ratPow: an oracle
// that borrows from the code it judges cannot be ablated (restoring the old stdlib_methods.go would
// stop the test compiling instead of failing it) and shares any bug in the borrowed helper.
func oracleRatPow(radix, e int) *big.Rat {
	n := e
	if n < 0 {
		n = -n
	}
	p := new(big.Int).Exp(big.NewInt(int64(radix)), big.NewInt(int64(n)), nil)
	if e < 0 {
		return new(big.Rat).SetFrac(big.NewInt(1), p)
	}
	return new(big.Rat).SetInt(p)
}

// checkRadixStep5 holds one emitted digit string to ECMA-262 6.1.6.1.20 step 5, using only exact
// rational arithmetic: it must name x, with as few significant digits as any string can, and be the
// nearer of the two candidates at that width.
func checkRadixStep5(t *testing.T, s string, x float64, radix int) {
	t.Helper()
	neg := strings.HasPrefix(s, "-")
	body := strings.TrimPrefix(s, "-")
	if neg != math.Signbit(x) {
		t.Fatalf("radix %d, %v: sign of %q", radix, x, s)
	}
	ip, fp := body, ""
	if d := strings.IndexByte(body, '.'); d >= 0 {
		ip, fp = body[:d], body[d+1:]
	}
	sig, ok := new(big.Int).SetString(ip+fp, radix)
	if !ok {
		t.Fatalf("radix %d, %v: %q is not a radix-%d numeral", radix, x, s, radix)
	}
	// Normalise to step 5's s and n: EVERY trailing zero belongs to the exponent, not to k — including
	// an integer's, which is why frac is allowed to go negative ((36).toString(36) is s=1, n=2, k=1).
	frac, r, br := len(fp), new(big.Int), big.NewInt(int64(radix))
	for sig.Sign() != 0 {
		q, _ := new(big.Int).QuoRem(sig, br, r)
		if r.Sign() != 0 {
			break
		}
		sig, frac = q, frac-1
	}
	// (1) round-trip: the exact value of the digits must round back to x.
	scale := oracleRatPow(radix, -frac)
	back, _ := new(big.Rat).Mul(new(big.Rat).SetInt(sig), scale).Float64()
	if neg {
		back = -back
	}
	if math.Float64bits(back) != math.Float64bits(x) {
		t.Errorf("radix %d: (%v).toString(%d) = %q reads back as %v", radix, x, radix, s, back)
		return
	}
	if sig.Sign() == 0 {
		return
	}
	ax := new(big.Rat).SetFloat64(math.Abs(x))
	// (2) minimal k: sig has no trailing zero, so the two neighbours one digit shorter are sig/radix
	// and sig/radix+1 on the radix-times-coarser grid. Neither may read back as x.
	if sig.CmpAbs(br) >= 0 {
		coarse, m := oracleRatPow(radix, 1-frac), new(big.Int).Quo(sig, br)
		for _, cand := range []*big.Int{m, new(big.Int).Add(m, big.NewInt(1))} {
			if v, _ := new(big.Rat).Mul(new(big.Rat).SetInt(cand), coarse).Float64(); v == math.Abs(x) {
				t.Errorf("radix %d: (%v).toString(%d) = %q is not minimal — %s×%d^%d also names it",
					radix, x, radix, s, cand.Text(radix), radix, 1-frac)
				return
			}
		}
	}
	// (3) closest: among the k-digit significands that DO read back as x, s must be one of the nearest.
	// The two grid points bracketing x are the only candidates — rounding back to x is an interval
	// condition, so anything farther out that round-trips has one of these two between it and x.
	//
	// An exact tie is left open on purpose: step 5 says outright that "the least significant digit of s
	// is not necessarily uniquely determined by these criteria", and the round-to-even preference is
	// only in the NOTE's recommended variant. (0.5).toString(3) is exactly halfway, and warp and node
	// both take the upper one where the NOTE would take the even lower one; pinning the NOTE here would
	// be inventing a requirement and would diverge from both reference engines.
	q := new(big.Rat).Quo(ax, scale)
	lo := new(big.Int).Quo(q.Num(), q.Denom())
	hi := new(big.Int).Add(lo, big.NewInt(1))
	best, bestD := (*big.Int)(nil), (*big.Rat)(nil)
	for _, m := range []*big.Int{lo, hi} {
		mv := new(big.Rat).Mul(new(big.Rat).SetInt(m), scale)
		if v, _ := mv.Float64(); v != math.Abs(x) {
			continue // not a candidate: it does not read back as x
		}
		d := new(big.Rat).Abs(new(big.Rat).Sub(mv, ax))
		if bestD == nil || d.Cmp(bestD) < 0 {
			best, bestD = m, d
		}
	}
	if best == nil {
		t.Fatalf("radix %d, %v: neither grid point around %q reads back as x", radix, x, s)
	}
	if sigD := new(big.Rat).Abs(new(big.Rat).Sub(new(big.Rat).Mul(new(big.Rat).SetInt(sig), scale), ax)); sigD.Cmp(bestD) > 0 {
		t.Errorf("radix %d: (%v).toString(%d) = %q has significand %s, but %s reads back as x too and is closer",
			radix, x, radix, s, sig.Text(radix), best.Text(radix))
	}
}
