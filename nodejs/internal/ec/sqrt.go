package ec

import (
	"crypto/sha256"
	"math/big"
	"math/rand/v2"
)

// The BN reasons BN_mod_sqrt raises, which EC raises ERR_R_BN_LIB over, except a non-square.
const (
	ErrPNotPrime         Error = "p is not prime"
	ErrTooManyIterations Error = "too many iterations"
	errNotASquare        Error = "not a square"
)

// modSqrt is BN_mod_sqrt: a square root of a modulo p, an odd p > 1 here, by the cases OpenSSL
// takes, which also tell some composite p (ErrPNotPrime) and a non-square (errNotASquare).
func modSqrt(a, p *big.Int) (*big.Int, error) {
	if a.Sign() == 0 || a.Cmp(big.NewInt(1)) == 0 {
		return new(big.Int).Set(a), nil
	}
	A := new(big.Int).Mod(a, p)
	e := 1
	for p.Bit(e) == 0 {
		e++
	}
	var ret *big.Int
	switch e {
	case 1:
		q := new(big.Int).Rsh(p, 2)
		ret = new(big.Int).Exp(A, q.Add(q, big.NewInt(1)), p)
	case 2:
		t := new(big.Int).Lsh(A, 1)
		t.Mod(t, p)
		b := new(big.Int).Exp(t, new(big.Int).Rsh(p, 3), p)
		y := new(big.Int).Mul(b, b)
		t.Mul(t, y.Mod(y, p)).Mod(t, p).Sub(t, big.NewInt(1))
		x := new(big.Int).Mul(A, b)
		x.Mod(x, p).Mul(x, t)
		ret = x.Mod(x, p)
	default:
		var err error
		if ret, err = tonelliShanks(A, p, e); err != nil || ret.Sign() == 0 {
			return ret, err
		}
	}
	x := new(big.Int).Mul(ret, ret)
	if x.Mod(x, p).Cmp(A) != 0 {
		return nil, errNotASquare
	}
	return ret, nil
}

func tonelliShanks(A, p *big.Int, e int) (*big.Int, error) {
	y := new(big.Int)
	r := 0
	var g *rand.ChaCha8
	for i := 2; ; i++ {
		if i < 22 {
			y.SetInt64(int64(i))
		} else {
			// BN_priv_rand_ex of p's bits, less p when not below it. The draws only look for a
			// non-square modulo a public p, so a generator seeded by A and p makes them.
			if g == nil {
				g = rand.NewChaCha8(sha256.Sum256(append(A.Bytes(), p.Bytes()...)))
			}
			b := make([]byte, (p.BitLen()+7)/8)
			g.Read(b)
			if excess := uint(8*len(b) - p.BitLen()); excess > 0 {
				b[0] &= 0xff >> excess
			}
			y.SetBytes(b)
			if y.Cmp(p) >= 0 {
				y.Sub(y, p)
			}
			if y.Sign() == 0 {
				y.SetInt64(int64(i))
			}
		}
		if r = big.Jacobi(y, p); r == 0 {
			return nil, ErrPNotPrime
		}
		if r != 1 || i+1 >= 82 {
			break
		}
	}
	if r != -1 {
		return nil, ErrTooManyIterations
	}
	q := new(big.Int).Rsh(p, uint(e))
	y.Exp(y, q, p)
	if y.Cmp(big.NewInt(1)) == 0 {
		return nil, ErrPNotPrime
	}
	t := new(big.Int).Rsh(q, 1)
	x := new(big.Int)
	if t.Sign() == 0 {
		if A.Sign() == 0 {
			return new(big.Int), nil
		}
		x.SetInt64(1)
	} else if x.Exp(A, t, p); x.Sign() == 0 {
		return new(big.Int), nil
	}
	b := new(big.Int).Mul(x, x)
	b.Mod(b, p).Mul(b, A).Mod(b, p)
	x.Mul(x, A).Mod(x, p)
	one := big.NewInt(1)
	for b.Cmp(one) != 0 {
		i := 1
		t.Mul(b, b).Mod(t, p)
		for ; i < e && t.Cmp(one) != 0; i++ {
			t.Mul(t, t).Mod(t, p)
		}
		if i >= e {
			return nil, errNotASquare
		}
		t.Set(y)
		for j := e - i - 1; j > 0; j-- {
			t.Mul(t, t).Mod(t, p)
		}
		y.Mul(t, t).Mod(y, p)
		x.Mul(x, t).Mod(x, p)
		b.Mul(b, y).Mod(b, p)
		e = i
	}
	return x, nil
}
