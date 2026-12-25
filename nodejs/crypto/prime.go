package crypto

import (
	"crypto/rand"
	"io"
	"math"
	"math/big"
	"sync"
)

// Primes as OpenSSL 3.0's bn_prime.c finds and tests them: generatePrime, checkPrime and the safe
// primes of Diffie-Hellman parameters.

var errBitsTooSmall = opensslPlain("error:01800076:bignum routines::bits too small")

// smallPrimes is bn_prime.h's table, the first 2048 primes.
var smallPrimes = sync.OnceValue(func() []uint64 {
	const limit = 17864 // past the 2048th prime, 17863
	composite := make([]bool, limit)
	primes := make([]uint64, 0, 2048)
	for i := 2; i < limit; i++ {
		if composite[i] {
			continue
		}
		primes = append(primes, uint64(i))
		for j := i * i; j < limit; j += i {
			composite[j] = true
		}
	}
	return primes
})

// trialDivisions is calc_trial_divisions: how many of smallPrimes a candidate of bits is sieved by.
func trialDivisions(bits int) int {
	switch {
	case bits <= 512:
		return 64
	case bits <= 1024:
		return 128
	case bits <= 2048:
		return 384
	case bits <= 4096:
		return 1024
	}
	return len(smallPrimes())
}

// mrMinChecks is bn_mr_min_checks: the Miller-Rabin rounds for a false positive rate of 2^-128, or
// 2^-256 past 2048 bits.
func mrMinChecks(bits int) int {
	if bits > 2048 {
		return 128
	}
	return 64
}

const (
	randTopAny = -1
	randTopOne = 0
	randTopTwo = 1
)

// randBits is bnrand: a random number of bits bits, with its top one or two bits set as top asks,
// and odd when odd is.
func randBits(rnd io.Reader, bits, top int, odd bool) (*big.Int, error) {
	if bits == 0 {
		return new(big.Int), nil
	}
	nbytes := (bits + 7) / 8
	bit := (bits - 1) % 8
	buf := make([]byte, nbytes)
	if _, err := io.ReadFull(rnd, buf); err != nil {
		return nil, err
	}
	switch {
	case top == randTopTwo && bit == 0:
		buf[0] = 1
		buf[1] |= 0x80
	case top == randTopTwo:
		buf[0] |= 3 << (bit - 1)
	case top == randTopOne:
		buf[0] |= 1 << bit
	}
	buf[0] &^= byte(0xff << (bit + 1))
	if odd {
		buf[nbytes-1] |= 1
	}
	return new(big.Int).SetBytes(buf), nil
}

// word is BN_get_word: x, or all ones when it does not fit 64 bits.
func word(x *big.Int) uint64 {
	if x.BitLen() > 64 {
		return math.MaxUint64
	}
	return x.Uint64()
}

// isPrime is bn_is_prime_int: whether w is probably prime after checks rounds of Miller-Rabin,
// first dividing by small primes when trial is.
func isPrime(rnd io.Reader, w *big.Int, checks int, trial bool) (bool, error) {
	if w.Cmp(big.NewInt(1)) <= 0 {
		return false, nil
	}
	if w.Bit(0) == 0 {
		return w.BitLen() == 2 && w.Uint64() == 2, nil
	}
	if w.BitLen() <= 2 && w.Uint64() == 3 {
		return true, nil
	}
	if trial {
		var m big.Int
		primes := smallPrimes()
		for _, p := range primes[1:trialDivisions(w.BitLen())] {
			if m.Mod(w, m.SetUint64(p)).Sign() == 0 {
				return w.BitLen() <= 64 && w.Uint64() == p, nil
			}
		}
	}
	return millerRabin(rnd, w, checks)
}

// bnCheckPrime is ossl_bn_check_prime: isPrime with at least mrMinChecks rounds.
func bnCheckPrime(rnd io.Reader, w *big.Int, checks int, trial bool) (bool, error) {
	return isPrime(rnd, w, max(checks, mrMinChecks(w.BitLen())), trial)
}

// millerRabin is ossl_bn_miller_rabin_is_prime (FIPS 186-4 C.3.1) on an odd w > 3.
func millerRabin(rnd io.Reader, w *big.Int, iterations int) (bool, error) {
	one := big.NewInt(1)
	w1 := new(big.Int).Sub(w, one)
	w3 := new(big.Int).Sub(w, big.NewInt(3))
	a := uint(1)
	for w1.Bit(int(a)) == 0 {
		a++
	}
	m := new(big.Int).Rsh(w1, a)
	if iterations == 0 {
		iterations = mrMinChecks(w.BitLen())
	}
	var z big.Int
	for range iterations {
		b, err := rand.Int(rnd, w3)
		if err != nil {
			return false, err
		}
		b.Add(b, big.NewInt(2))
		z.Exp(b, m, w)
		if z.Cmp(one) == 0 || z.Cmp(w1) == 0 {
			continue
		}
		passed := false
		for j := uint(1); j < a; j++ {
			z.Mul(&z, &z).Mod(&z, w)
			if z.Cmp(w1) == 0 {
				passed = true
				break
			}
			if z.Cmp(one) == 0 {
				return false, nil
			}
		}
		if !passed {
			return false, nil
		}
	}
	return true, nil
}

// generatePrime is BN_generate_prime_ex2: a random prime of bits bits, safe ((p-1)/2 prime too) when
// safe is, and with p % add == rem when add is given (rem defaulting to 1, or 3 for a safe prime).
func generatePrime(rnd io.Reader, bits int, safe bool, add, rem *big.Int) (*big.Int, error) {
	if bits < 2 || (add == nil && safe && bits < 6 && bits != 3) {
		return nil, errBitsTooSmall
	}
	checks := mrMinChecks(bits)
	for {
		var p *big.Int
		var err error
		if add == nil {
			p, err = probablePrime(rnd, bits, safe)
		} else {
			p, err = probablePrimeDH(rnd, bits, safe, add, rem)
		}
		if err != nil {
			return nil, err
		}
		ok, err := primeCandidate(rnd, p, checks, safe)
		if err != nil {
			return nil, err
		}
		if ok {
			return p, nil
		}
	}
}

func primeCandidate(rnd io.Reader, p *big.Int, checks int, safe bool) (bool, error) {
	if !safe {
		return isPrime(rnd, p, checks, false)
	}
	q := new(big.Int).Rsh(p, 1)
	for range checks {
		for _, x := range []*big.Int{p, q} {
			if ok, err := isPrime(rnd, x, 1, false); err != nil || !ok {
				return false, err
			}
		}
	}
	return true, nil
}

// sieve is the trial loop of probable_prime and probable_prime_dh: the smallest delta, a multiple of
// step, for which p + delta has no small factor (and, for a safe prime, (p + delta - 1)/2 none),
// and false when delta passes maxDelta first.
func sieve(p *big.Int, bits int, safe bool, step, maxDelta uint64) (uint64, bool) {
	primes := smallPrimes()
	n := trialDivisions(bits)
	mods := make([]uint64, n)
	var m big.Int
	for i := 1; i < n; i++ {
		mods[i] = m.Mod(p, m.SetUint64(primes[i])).Uint64()
	}
	var delta uint64
loop:
	for i := 1; i < n; i++ {
		if bits <= 31 && delta <= 0x7fffffff && primes[i]*primes[i] > word(p)+delta {
			break
		}
		r := (mods[i] + delta) % primes[i]
		if (safe && r <= 1) || (!safe && r == 0) {
			delta += step
			if delta > maxDelta {
				return 0, false
			}
			goto loop
		}
	}
	return delta, true
}

// probablePrime is probable_prime: a random odd number of bits bits, its top two bits set, with no
// small factor.
func probablePrime(rnd io.Reader, bits int, safe bool) (*big.Int, error) {
	step := uint64(2)
	if safe {
		step = 4
	}
	maxDelta := math.MaxUint64 - smallPrimes()[trialDivisions(bits)-1]
	for {
		p, err := randBits(rnd, bits, randTopTwo, true)
		if err != nil {
			return nil, err
		}
		if safe {
			p.SetBit(p, 1, 1)
		}
		delta, ok := sieve(p, bits, safe, step, maxDelta)
		if !ok {
			continue
		}
		p.Add(p, new(big.Int).SetUint64(delta))
		if p.BitLen() == bits {
			return p, nil
		}
	}
}

// probablePrimeDH is probable_prime_dh: probablePrime with p % add == rem.
func probablePrimeDH(rnd io.Reader, bits int, safe bool, add, rem *big.Int) (*big.Int, error) {
	maxDelta := math.MaxUint64 - smallPrimes()[trialDivisions(bits)-1]
	if a := word(add); maxDelta > math.MaxUint64-a {
		maxDelta = math.MaxUint64 - a
	}
	for {
		p, err := randBits(rnd, bits, randTopOne, true)
		if err != nil {
			return nil, err
		}
		p.Sub(p, new(big.Int).Mod(p, add))
		switch {
		case rem != nil:
			p.Add(p, rem)
		case safe:
			p.Add(p, big.NewInt(3))
		default:
			p.Add(p, big.NewInt(1))
		}
		least := uint64(3)
		if safe {
			least = 5
		}
		if p.BitLen() < bits || word(p) < least {
			p.Add(p, add)
		}
		delta, ok := sieve(p, bits, safe, word(add), maxDelta)
		if !ok {
			continue
		}
		return p.Add(p, new(big.Int).SetUint64(delta)), nil
	}
}
