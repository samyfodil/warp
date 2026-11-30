package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

// Two parts of the ISO 8601 grammar:
//
// (1) SEPARATOR CONSISTENCY. The extended format ("2025-01-01", "00:00:00") and the basic format
// ("20250101", "000000") cannot be mixed within a component: "2025-0101" and "00:0000" are invalid.
//
// (2) A UTC OFFSET — INCLUDING "Z" — MAY ONLY FOLLOW A TIME, so a date-only string carrying one is not a
// Temporal string ("2022-09-15Z[UTC]").
func TestISOStringGrammarShape(t *testing.T) {
	try := func(expr string) string {
		return `(function(){ try { ` + expr + `; return 1 }
			catch (e) { return e instanceof RangeError ? 0 : -1 } })()`
	}
	cases := []struct {
		name, src string
		want      value.Value
	}{
		// (1) Mixed date separators.
		{"a half-separated date is not a date", try(`Temporal.PlainDate.from("2020-0101")`), value.Number(0)},
		{"…nor the other half", try(`Temporal.PlainDate.from("202001-01")`), value.Number(0)},
		{"a half-separated date-time is not a date-time", try(
			`Temporal.PlainDateTime.from("2025-0101T00:00:00")`), value.Number(0)},
		{"…nor with the year run together", try(
			`Temporal.PlainDateTime.from("202501-01T00:00:00")`), value.Number(0)},

		// (1) Mixed TIME separators, in the date-time production.
		{"a half-separated time is not a time", try(
			`Temporal.PlainDateTime.from("2025-01-01T00:0000")`), value.Number(0)},
		{"…nor the other half", try(`Temporal.PlainDateTime.from("2025-01-01T0000:00")`), value.Number(0)},

		// (1) Controls: both PURE formats must keep working, in both components.
		{"the fully extended form parses", try(`Temporal.PlainDateTime.from("2025-01-01T00:00:00")`), value.Number(1)},
		{"the fully basic date parses", try(`Temporal.PlainDate.from("20250101")`), value.Number(1)},
		{"the fully basic time parses", try(`Temporal.PlainDateTime.from("2025-01-01T000000")`), value.Number(1)},
		{"a basic date with a basic time parses", try(`Temporal.PlainDateTime.from("20250101T000000")`), value.Number(1)},
		{"a basic time with a fraction parses", `(function(){
			return Temporal.PlainDateTime.from("19761001T152330.1+00:00").toString() ===
				"1976-10-01T15:23:30.1" ? 1 : 0 })()`, value.Number(1)},

		// (2) Z (and a numeric offset) require a time.
		{"a date with a Z is not a ZonedDateTime string", try(
			`Temporal.ZonedDateTime.from("2022-09-15Z[UTC]")`), value.Number(0)},
		{"…with a named zone either", try(
			`Temporal.ZonedDateTime.from("2022-09-15Z[Europe/Vienna]")`), value.Number(0)},
		{"a date with a numeric offset stays rejected", try(
			`Temporal.ZonedDateTime.from("2022-09-15+00:00[UTC]")`), value.Number(0)},
		{"a Z after a time is still fine", try(
			`Temporal.ZonedDateTime.from("1970-01-01T00Z[UTC]")`), value.Number(1)},
		{"a sub-minute offset after a time is still fine", try(
			`Temporal.ZonedDateTime.from("1970-01-01T00+00:00:00.000000000[UTC]")`), value.Number(1)},

		{"an ordinary string is unaffected", `(function(){
			return Temporal.PlainDateTime.from("2000-05-02T12:34:56").toString() === "2000-05-02T12:34:56" ? 1 : 0 })()`,
			value.Number(1)},
	}
	runTierCases(t, cases)
}
