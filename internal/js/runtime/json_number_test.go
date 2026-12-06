package runtime

import (
	"errors"
	"math"
	"math/rand/v2"
	"strconv"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// A number token longer than pollBlock parses to what ParseFloat makes of all of it: the digits past
// jsonNumberDigits only round, through the 1 shortNumber puts in their place.
//
// Ablate: make shortNumber keep its digits but drop the sticky 1, and the halfway token past a run of
// zeros and a 1 rounds to even, down to 1.
func TestJSONParseLongNumbers(t *testing.T) {
	vm := New(mem.New(1<<20, 1<<16))
	rng := rand.New(rand.NewPCG(7, 8))
	digits := func(n int) string {
		b := make([]byte, n)
		for i := range b {
			b[i] = byte('0' + rng.IntN(10))
		}
		return string(b)
	}
	// The exact decimal of 1 + 2^-53, halfway between 1 and the next float64.
	const half = "1.00000000000000011102230246251565404236316680908203125"
	zeros := strings.Repeat("0", 2*pollBlock)
	toks := []string{
		half + zeros,
		half + zeros + "1",
		"-" + half + zeros + "1",
		"1" + digits(3*pollBlock),
		"-9" + digits(pollBlock) + "." + digits(pollBlock) + "e-300",
		"0." + zeros + "7" + digits(pollBlock),
		"0." + zeros + "e5",
		"-0." + zeros,
		"1" + digits(pollBlock) + "e99999999999999999999999",
		"1" + digits(pollBlock) + "E-99999999999999999999999",
		"4" + digits(jsonNumberDigits-1) + zeros + "e-600",
		"2" + digits(pollBlock) + "e+" + strings.Repeat("0", pollBlock) + "12",
	}
	for i := range 50 {
		toks = append(toks, "1"+digits(pollBlock+rng.IntN(pollBlock))+"."+digits(rng.IntN(pollBlock))+"e"+strconv.Itoa(rng.IntN(700)-350))
		if i%5 == 0 {
			toks = append(toks, "0."+strings.Repeat("0", rng.IntN(400))+digits(pollBlock+1))
		}
	}
	for _, tok := range toks {
		p := jsonParser{vm: vm, s: tok}
		v, err := p.number()
		if err != nil {
			t.Fatalf("%.40s…: %v", tok, err)
		}
		if p.pos != len(tok) {
			t.Fatalf("%.40s…: stopped at %d of %d", tok, p.pos, len(tok))
		}
		want, _ := strconv.ParseFloat(tok, 64)
		if got := v.Number(); math.Float64bits(got) != math.Float64bits(want) {
			t.Fatalf("%.40s… (%d bytes): %v, want %v", tok, len(tok), got, want)
		}
	}
}

// Each of shortNumber's scans polls: with an Interrupt waiting, a token whose run of 0s is long stops
// there. The scan of a token's digits in number polls before it, so the test calls shortNumber itself.
//
// Ablate: drop zeros' poll, and each token parses to a number.
func TestJSONShortNumberPolls(t *testing.T) {
	vm := New(mem.New(1<<20, 1<<16))
	zeros := strings.Repeat("0", 1<<20)
	for _, tc := range []struct {
		name, tok       string
		intEnd, mantEnd int
	}{
		{"fraction", "0." + zeros + "1", 1, len(zeros) + 3},
		{"sticky", "1" + zeros + "1", len(zeros) + 2, len(zeros) + 2},
		{"exponent", "1e" + zeros + "1", 1, 1},
	} {
		vm.Interrupt()
		p := jsonParser{vm: vm, s: tc.tok, pos: len(tc.tok)}
		got, err := p.shortNumber(0, tc.intEnd, tc.mantEnd)
		vm.ClearInterrupt()
		if !errors.Is(err, ErrInterrupted) {
			t.Errorf("%s: %.40q, %v; want ErrInterrupted", tc.name, got, err)
		}
	}
}
