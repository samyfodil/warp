package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

// Rounding an epoch instant is RoundNumberToIncrementAsIfPositive: the mode is applied as though the
// value were POSITIVE, so `trunc` goes toward -infinity like `floor` and `expand` toward +infinity like
// `ceil`, whatever the sign ("down" is earlier in time, "towards the Big Bang" per test262).
func TestInstantRoundsAsIfPositive(t *testing.T) {
	// -000099-12-15T12:00:00.5Z — half a second past the second, and negative.
	const neg = `new Temporal.Instant(-65261246399500000000n)`
	str := func(mode string) string {
		return `(function(){ return ` + neg + `.toString({ smallestUnit: "second", roundingMode: "` + mode + `" })
			=== "-000099-12-15T12:00:00Z" ? 0 : 1 })()` // 0 = rounded down (earlier), 1 = rounded up
	}
	cases := []struct {
		name, src string
		want      value.Value
	}{
		// trunc and expand for a negative instant.
		{"floor rounds earlier", str("floor"), value.Number(0)},
		{"trunc rounds earlier too", str("trunc"), value.Number(0)},
		{"ceil rounds later", str("ceil"), value.Number(1)},
		{"expand rounds later too", str("expand"), value.Number(1)},
		{"halfExpand rounds later", str("halfExpand"), value.Number(1)},

		// Instant.round takes the same path (RoundTemporalInstant).
		{"round() truncates earlier for a negative instant", `(function(){
			var i = new Temporal.Instant(-65000000001n);
			return i.round({ smallestUnit: "second", roundingMode: "trunc" }).epochNanoseconds === -66000000000n ? 1 : 0 })()`,
			value.Number(1)},
		{"round() expands later for a negative instant", `(function(){
			var i = new Temporal.Instant(-65000000001n);
			return i.round({ smallestUnit: "second", roundingMode: "expand" }).epochNanoseconds === -65000000000n ? 1 : 0 })()`,
			value.Number(1)},

		// Controls: a POSITIVE instant is untouched, since there trunc already IS floor and expand IS ceil.
		{"positive trunc is unchanged", `(function(){
			var i = new Temporal.Instant(65000000001n);
			return i.round({ smallestUnit: "second", roundingMode: "trunc" }).epochNanoseconds === 65000000000n ? 1 : 0 })()`,
			value.Number(1)},
		{"positive expand is unchanged", `(function(){
			var i = new Temporal.Instant(65000000001n);
			return i.round({ smallestUnit: "second", roundingMode: "expand" }).epochNanoseconds === 66000000000n ? 1 : 0 })()`,
			value.Number(1)},
		// 65261246399500000000ns is 4038-01-17T11:59:59.5Z — trunc drops the half second.
		{"positive toString is unchanged", `(function(){
			return new Temporal.Instant(65261246399500000000n).toString({ smallestUnit: "second",
				roundingMode: "trunc" }) === "4038-01-17T11:59:59Z" ? 1 : 0 })()`, value.Number(1)},
		{"an exact second needs no rounding", `(function(){
			var i = new Temporal.Instant(-65000000000n);
			return i.round({ smallestUnit: "second", roundingMode: "trunc" }).epochNanoseconds === -65000000000n ? 1 : 0 })()`,
			value.Number(1)},
	}
	runTierCases(t, cases)
}
