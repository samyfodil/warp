//go:build amd64 || arm64

package runtime

import (
	"math"
	"strconv"
	"strings"
	"testing"
)

// Tier-agreement policy for implementation-approximated operations.
//
// Bytecode == native == emulator bit for bit is the engine's invariant, but ECMA-262 makes Number::exponentiate
// (**, Math.pow) and the transcendentals implementation-approximated, unlike +, -, *, / and Math.sqrt. This file
// declares a tolerance (maxApproxULP) and enforces it over broad sweeps instead of a hand-picked spot-check.
// The emulator is exact (it shares Go's math.Pow); both backends transcribe Go's math.Pow and measure 0 ULP. 8 ULP
// leaves a future backend headroom and still catches gross breakage (a wrong algorithm misses by thousands).
//
// The sweeps are not where a backend fails: see internal/js/runtime/zz_powulp_probe_test.go for the wide-region probes and
// internal/codegen/amd64/zz_powmodel_probe_test.go for bit-exactness (subnormal and overflow boundaries).
// The sweeps must not be selected for where the backends happen to pass.
//
// amd64 has two kernels: exp_amd64.s branches at runtime on cpu.X86.HasAVX && HasFMA and the emitter reads the same
// CPUID bits at codegen time (fpowUseFMA). GODEBUG masks the feature for both sides, so the non-FMA path runs on an
// FMA-capable box:
//
//	GODEBUG=cpu.fma=off scripts/cap -- go test ./internal/js/runtime/ -run 'TestPowTierULP'
//
// A ULP bound is not compositional: it bounds one operation, not a program, which is why it is kept tight.
const maxApproxULP = 8

// ulpDistance returns how many representable float64s separate a and b. A mismatch in kind is infinitely far.
func ulpDistance(a, b float64) int64 {
	if math.IsNaN(a) || math.IsNaN(b) {
		if math.IsNaN(a) && math.IsNaN(b) {
			return 0
		}
		return math.MaxInt64
	}
	if a == b {
		return 0
	}
	if math.IsInf(a, 0) || math.IsInf(b, 0) {
		return math.MaxInt64
	}
	ord := func(f float64) int64 {
		i := int64(math.Float64bits(f))
		if i < 0 {
			i = math.MinInt64 - i
		}
		return i
	}
	d := ord(a) - ord(b)
	if d < 0 {
		d = -d
	}
	return d
}

// assertTierULP runs src on both tiers and checks every point against the bytecode tier within maxApproxULP.
func assertTierULP(t *testing.T, name, src string) {
	t.Helper()
	bc, nat := runStringTiers(t, src)
	pb, pn := strings.Split(bc, ","), strings.Split(nat, ",")
	if len(pb) != len(pn) {
		t.Fatalf("%s: tier result COUNT differs (bytecode=%d native=%d) — not a precision issue",
			name, len(pb), len(pn))
	}
	var worstNat int64
	var worstAt, worstPair string
	nDiff := 0
	for i := range pb {
		x, err1 := strconv.ParseFloat(pb[i], 64)
		y, err2 := strconv.ParseFloat(pn[i], 64)
		if err1 != nil || err2 != nil {
			// A non-numeric rendering (NaN, Infinity) must match exactly across tiers.
			if pb[i] != pn[i] {
				t.Fatalf("%s[%d]: non-numeric result differs across tiers: bytecode=%q native=%q",
					name, i, pb[i], pn[i])
			}
			continue
		}
		if u := ulpDistance(x, y); u > worstNat {
			worstNat, worstAt, worstPair = u, pb[i], pb[i]+" (bytecode) vs "+pn[i]+" (native)"
		}
		if pb[i] != pn[i] {
			nDiff++
		}
	}
	t.Logf("%s: %d points, native differs on %d (%.1f%%), max %d ULP (limit %d)",
		name, len(pb), nDiff, 100*float64(nDiff)/float64(len(pb)), worstNat, maxApproxULP)
	if worstNat > maxApproxULP {
		t.Fatalf("%s: native tier is %d ULP from bytecode, over the %d ULP limit — worst at %s: %s",
			name, worstNat, maxApproxULP, worstAt, worstPair)
	}
}

// TestPowTierULP is the broad-sweep guard for the approximate branch: every exponent is fractional, so none takes
// fpowCore's exact-integer path (pinned by TestPowOrdinaryValues).
func TestPowTierULP(t *testing.T) {
	assertTierULP(t, "pow/frac", `(function(){
		var out=[];
		for (var b=1; b<=40; b++) for (var k=1; k<=40; k++) out.push((b/3) ** (k/7));
		return out.join(",");
	})()`)
	assertTierULP(t, "pow/negfrac", `(function(){
		var out=[];
		for (var b=1; b<=20; b++) for (var k=1; k<=20; k++) out.push((b*7.3) ** (-k/3));
		return out.join(",");
	})()`)
	assertTierULP(t, "pow/near-one", `(function(){
		var out=[];
		for (var i=-30; i<=30; i++) for (var k=1; k<=12; k++) out.push((1 + i/64) ** (k/5));
		return out.join(",");
	})()`)
	assertTierULP(t, "pow/extreme", `(function(){
		var out=[];
		for (var b=2; b<=12; b++) for (var k=1; k<=25; k++) out.push(b ** (k*4.5));
		return out.join(",");
	})()`)
}
