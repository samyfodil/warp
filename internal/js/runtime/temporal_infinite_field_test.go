package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

// A Temporal property-bag field of ±Infinity is a RangeError, and so is NaN
// (TestToIntegerWithTruncationRejectsNaN): ToIntegerWithTruncation rejects it (test262
// infinity-throws-rangeerror). The throw comes AFTER the value is fetched and coerced, which falls out
// of rejecting in ToIntegerWithTruncation rather than pre-screening the property.
func TestTemporalInfiniteFieldThrows(t *testing.T) {
	const base = `{ year: 2000, month: 5, day: 2 }`
	cases := []struct {
		name, src string
		want      value.Value
	}{
		// Each field and both signs.
		{"month Infinity throws", `(function(){
			try { new Temporal.PlainDate(2000,5,2).since({ year: 2000, month: Infinity, day: 2 }) }
			catch (e) { return e instanceof RangeError ? 1 : -1 } return 0 })()`, value.Number(1)},
		{"day -Infinity throws", `(function(){
			try { new Temporal.PlainDate(2000,5,2).since({ year: 2000, month: 5, day: -Infinity }) }
			catch (e) { return e instanceof RangeError ? 1 : -1 } return 0 })()`, value.Number(1)},
		{"year Infinity throws", `(function(){
			try { new Temporal.PlainDate(2000,5,2).since({ year: Infinity, month: 5, day: 2 }) }
			catch (e) { return e instanceof RangeError ? 1 : -1 } return 0 })()`, value.Number(1)},
		// It reaches every entry point that reads a property bag, not just the difference methods.
		{"with() rejects an infinite field", `(function(){
			try { new Temporal.PlainDate(2000,5,2).with({ month: Infinity }) }
			catch (e) { return e instanceof RangeError ? 1 : -1 } return 0 })()`, value.Number(1)},
		{"from() rejects an infinite field", `(function(){
			try { Temporal.PlainDate.from({ year: 2000, month: Infinity, day: 2 }) }
			catch (e) { return e instanceof RangeError ? 1 : -1 } return 0 })()`, value.Number(1)},

		// The throw happens AFTER coercion: an object field is still asked for its primitive first.
		{"it throws only after fetching the primitive", `(function(){
			var calls = [];
			var obj = {};
			Object.defineProperty(obj, "valueOf", { get: function(){ calls.push("get valueOf");
				return function(){ calls.push("call valueOf"); return Infinity } } });
			try { new Temporal.PlainDate(2000,5,2).since({ year: 2000, month: obj, day: 2 }) }
			catch (e) { return e instanceof RangeError && calls.join(",") === "get valueOf,call valueOf" ? 1 : -1 }
			return 0 })()`, value.Number(1)},

		// NaN is rejected by the SAME step.
		{"NaN throws as well", `(function(){
			try { new Temporal.PlainDate(2000,5,2).with({ year: NaN }) }
			catch (e) { return e instanceof RangeError ? 1 : -1 } return 0 })()`, value.Number(1)},
		{"a finite field still works", `(function(){
			return new Temporal.PlainDate(2000,5,2).since(` + base + `).days })()`, value.Number(0)},
		{"a large finite field still works", `(function(){
			return new Temporal.PlainDate(2000,5,2).with({ day: 1 }).day })()`, value.Number(1)},
		{"a non-integral field still truncates", `(function(){
			return new Temporal.PlainDate(2000,5,2).with({ day: 3.9 }).day })()`, value.Number(3)},
	}
	runTierCases(t, cases)
}
