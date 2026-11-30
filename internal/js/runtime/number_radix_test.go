package runtime

import "testing"

// TestNumberToStringRadixInteger: an integral Number below 2^53 formats on the stack; the others
// (negative, 2^53 and up, fractions, NaN) take numberToRadixString. The want is what node v26.0.0
// prints.
func TestNumberToStringRadixInteger(t *testing.T) {
	runTierStringCases(t, []tierStringCase{{"radix", `[(255).toString(16), (-255).toString(16), (-0).toString(2), (2**53).toString(36), (2**53-1).toString(36), (0.5).toString(2), (1e21).toString(16), NaN.toString(16), (35).toString(36), (7919*41).toString(32)].join()`,
		`ff,-ff,0,2gosa7pa2gw,2gosa7pa2gv,0.1,3635c9adc5dea00000,NaN,z,9t27`}})
}
