package parser

import (
	"math"
	"testing"
)

// These cases exercise the four traps documented on parseNumberLiteral's doc comment
// (lexer.go) — each one is a place a naive "just call ParseInt then ParseFloat" rewrite
// gets the wrong answer:
//
//	T1: a 0x/0o/0b-prefixed literal must be tried as an integer FIRST, with base-0 inference
//	    ("0xE" is 14, not a float with an 'E' exponent marker).
//	T2: ParseInt overflow (ErrRange) on a HEX literal falls to manual hex-digit accumulation
//	    into a float64, NOT to ParseFloat (which requires a 'p' exponent for hex floats and
//	    rejects "0x8000000000000000" outright).
//	T3: ParseFloat overflow (ErrRange) is a valid result (+/-Inf), not a parse failure.
//	T4: a NonOctalDecimalIntegerLiteral ("08", "09") fails ParseInt's octal inference with
//	    ErrSyntax and falls through to ParseFloat, which accepts it as plain decimal.
func TestParseNumberLiteral(t *testing.T) {
	cases := []struct {
		name    string
		literal string
		kind    numKind
		i       int64
		f       float64
		big     string
	}{
		{"hex with trailing E digit", "0xE", numInt, 14, 0, ""},
		{"hex mixed case with e digit", "0Xe1", numInt, 0xe1, 0, ""},
		{"hex overflow falls to float accumulation", "0x8000000000000000", numFloat, 0, 9223372036854775808, ""},
		{"decimal overflow falls to +Inf", "1e400", numFloat, 0, math.Inf(1), ""},
		{"non-octal decimal 08", "08", numFloat, 0, 8, ""},
		{"non-octal decimal 09", "09", numFloat, 0, 9, ""},
		{"binary literal", "0b101", numInt, 5, 0, ""},
		{"octal literal", "0o17", numInt, 15, 0, ""},
		{"bigint suffix", "10n", numBig, 0, 0, "10"},
		{"bigint zero", "0n", numBig, 0, 0, "0"},
		{"plain float", "0.0", numFloat, 0, 0, ""},
		{"small int stays int", "255", numInt, 255, 0, ""},
		{"small int stays int (256)", "256", numInt, 256, 0, ""},
		{"leading-dot float", ".5", numFloat, 0, 0.5, ""},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := parseNumberLiteral(c.literal)
			if err != nil {
				t.Fatalf("parseNumberLiteral(%q) returned error: %v", c.literal, err)
			}
			if got.kind != c.kind {
				t.Fatalf("parseNumberLiteral(%q).kind = %v, want %v", c.literal, got.kind, c.kind)
			}
			switch c.kind {
			case numInt:
				if got.i != c.i {
					t.Errorf("parseNumberLiteral(%q).i = %d, want %d", c.literal, got.i, c.i)
				}
			case numFloat:
				if got.f != c.f {
					t.Errorf("parseNumberLiteral(%q).f = %v, want %v", c.literal, got.f, c.f)
				}
			case numBig:
				if got.big == nil || got.big.String() != c.big {
					t.Errorf("parseNumberLiteral(%q).big = %v, want %v", c.literal, got.big, c.big)
				}
			}
		})
	}
}

// TestParseNumberLiteralIllegal covers literals that must be rejected outright — a BigInt
// suffix on a NonOctalDecimalIntegerLiteral base is illegal even though the same base without
// the 'n' suffix is a legal (if quirky) decimal literal.
func TestParseNumberLiteralIllegal(t *testing.T) {
	for _, literal := range []string{"08n", "09n"} {
		t.Run(literal, func(t *testing.T) {
			if _, err := parseNumberLiteral(literal); err == nil {
				t.Fatalf("parseNumberLiteral(%q) = nil error, want errIllegalNumericLiteral", literal)
			}
		})
	}
}
