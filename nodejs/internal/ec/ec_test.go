package ec

import (
	"bytes"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"math/big"
	"testing"
)

// mulRef is k·P by affine double-and-add.
func mulRef(c *Curve, p Point, k *big.Int) Point {
	var r Point
	for i := k.BitLen() - 1; i >= 0; i-- {
		r = c.Add(r, r)
		if k.Bit(i) == 1 {
			r = c.Add(r, p)
		}
	}
	return r
}

func samePoint(p, q Point) bool {
	if p.Infinity() || q.Infinity() {
		return p.Infinity() == q.Infinity()
	}
	return p.X.Cmp(q.X) == 0 && p.Y.Cmp(q.Y) == 0
}

func TestCurves(t *testing.T) {
	if n := len(Curves()); n != 82 {
		t.Fatalf("%d curves", n)
	}
	for _, c := range Curves() {
		if !c.IsOnCurve(c.G()) {
			t.Errorf("%s: G not on the curve", c.Name)
		}
		if ByName(c.Name) != c || ByNID(c.NID) != c || c.OID != "" && ByOID(c.OID) != c {
			t.Errorf("%s: lookups", c.Name)
		}
	}
}

// The ladder's k·P against double-and-add, on every curve, for k at the edges of [0, h·n] and at
// random; k·G of order n is infinity.
func TestMul(t *testing.T) {
	for _, c := range Curves() {
		ks := []*big.Int{big.NewInt(0), big.NewInt(1), big.NewInt(2), big.NewInt(3),
			new(big.Int).Sub(c.N, big.NewInt(1)), new(big.Int).Set(c.N), new(big.Int).Add(c.N, big.NewInt(1))}
		for range 3 {
			k, err := rand.Int(rand.Reader, c.N)
			if err != nil {
				t.Fatal(err)
			}
			ks = append(ks, k)
		}
		for _, k := range ks {
			got, err := c.BaseMul(k.Bytes())
			if err != nil {
				t.Fatalf("%s: %v·G: %v", c.Name, k, err)
			}
			if want := mulRef(c, c.G(), k); !samePoint(got, want) {
				t.Fatalf("%s: %v·G = %v, want %v", c.Name, k, got, want)
			}
		}
		// k·(j·G) = (kj)·G
		j, _ := rand.Int(rand.Reader, c.N)
		k, _ := rand.Int(rand.Reader, c.N)
		jg, _ := c.BaseMul(j.Bytes())
		got, err := c.Mul(jg, k.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		kj := new(big.Int).Mul(k, j)
		if want, _ := c.BaseMul(kj.Mod(kj, c.N).Bytes()); !samePoint(got, want) {
			t.Fatalf("%s: k·(j·G)", c.Name)
		}
	}
}

// The NIST curves' k·G and k·P agree with crypto/elliptic's.
func TestNIST(t *testing.T) {
	for name, std := range map[string]elliptic.Curve{"secp224r1": elliptic.P224(), "prime256v1": elliptic.P256(),
		"secp384r1": elliptic.P384(), "secp521r1": elliptic.P521()} {
		c := ByName(name)
		for range 5 {
			k, _ := rand.Int(rand.Reader, c.N)
			got, err := c.BaseMul(k.Bytes())
			if err != nil {
				t.Fatal(err)
			}
			x, y := std.ScalarBaseMult(k.Bytes())
			if got.X.Cmp(x) != 0 || got.Y.Cmp(y) != 0 {
				t.Fatalf("%s: k·G", name)
			}
			j, _ := rand.Int(rand.Reader, c.N)
			got, err = c.Mul(got, j.Bytes())
			if err != nil {
				t.Fatal(err)
			}
			x, y = std.ScalarMult(x, y, j.Bytes())
			if got.X.Cmp(x) != 0 || got.Y.Cmp(y) != 0 {
				t.Fatalf("%s: j·(k·G)", name)
			}
		}
	}
}

// Every form encodes and decodes the same point, and the encodings' refusals.
func TestEncoding(t *testing.T) {
	for _, c := range Curves() {
		k, _ := rand.Int(rand.Reader, c.N)
		p, _ := c.BaseMul(k.Bytes())
		for _, form := range []int{Compressed, Uncompressed, Hybrid} {
			b := c.Encode(p, form)
			q, err := c.Decode(b)
			if err != nil || !samePoint(p, q) {
				t.Fatalf("%s: form %d: %v", c.Name, form, err)
			}
		}
		g := c.Encode(c.G(), Uncompressed)
		bad := bytes.Clone(g)
		bad[len(bad)-1] ^= 1
		if _, err := c.Decode(bad); err != ErrNotOnCurve {
			t.Errorf("%s: off the curve: %v", c.Name, err)
		}
		if _, err := c.Decode(g[:len(g)-1]); err != ErrInvalidEncoding {
			t.Errorf("%s: short: %v", c.Name, err)
		}
		if q, err := c.Decode([]byte{0}); err != nil || !q.Infinity() {
			t.Errorf("%s: infinity: %v", c.Name, err)
		}
	}
}

func TestECDSA(t *testing.T) {
	digest := sha256.Sum256([]byte("hello"))
	for _, c := range Curves() {
		d, err := c.RandomScalar(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		q, _ := c.BaseMul(d)
		r, s, err := c.Sign(rand.Reader, d, digest[:])
		if c.N.Bit(0) == 0 {
			// The Oakley curves: an even order, which OpenSSL cannot invert modulo.
			if err != ErrBNLib {
				t.Fatalf("%s: %v", c.Name, err)
			}
			continue
		}
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		if ok, err := c.Verify(q, digest[:], r, s); !ok || err != nil {
			t.Fatalf("%s: verify: %v %v", c.Name, ok, err)
		}
		other := sha256.Sum256([]byte("other"))
		if ok, _ := c.Verify(q, other[:], r, s); ok {
			t.Fatalf("%s: verifies another digest", c.Name)
		}
	}
}

func TestECDH(t *testing.T) {
	for _, c := range Curves() {
		a, _ := c.RandomScalar(rand.Reader)
		b, _ := c.RandomScalar(rand.Reader)
		ag, _ := c.BaseMul(a)
		bg, _ := c.BaseMul(b)
		x, err := c.Mul(bg, a)
		if err != nil {
			t.Fatal(err)
		}
		y, err := c.Mul(ag, b)
		if err != nil || !samePoint(x, y) {
			t.Fatalf("%s: shared points differ", c.Name)
		}
	}
}

// A curve made from a built-in curve's parameters, its cofactor guessed, is the first built-in
// curve of those parameters.
func TestBuiltin(t *testing.T) {
	for _, c := range Curves() {
		e, err := NewCurve(c.Binary, c.P, c.A, c.B)
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		if err := e.SetGenerator(c.G(), c.N, nil); err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		var first *Curve
		for _, b := range Curves() {
			if b.Binary == c.Binary && b.P.Cmp(c.P) == 0 && b.A.Cmp(c.A) == 0 && b.B.Cmp(c.B) == 0 &&
				b.Gx.Cmp(c.Gx) == 0 && b.N.Cmp(c.N) == 0 {
				first = b
				break
			}
		}
		if got := e.Builtin(); got != first {
			t.Errorf("%s: matched %v, want %s", c.Name, got, first.Name)
		}
		if e.H.Sign() != 0 && e.H.Cmp(c.H) != 0 {
			t.Errorf("%s: guessed cofactor %v, want %v", c.Name, e.H, c.H)
		}
	}
}

func TestModSqrt(t *testing.T) {
	for _, c := range Curves() {
		if c.Binary {
			continue
		}
		for range 5 {
			x, _ := rand.Int(rand.Reader, c.P)
			got, err := modSqrt(x, c.P)
			want := new(big.Int).ModSqrt(x, c.P)
			if want == nil {
				if err != errNotASquare {
					t.Fatalf("%s: %v of a non-square", c.Name, err)
				}
				continue
			}
			if err != nil || new(big.Int).Exp(got, big.NewInt(2), c.P).Cmp(x) != 0 {
				t.Fatalf("%s: √%v = %v, %v", c.Name, x, got, err)
			}
		}
	}
	// A square modulus has no non-residue.
	if _, err := modSqrt(big.NewInt(5), big.NewInt(17*17)); err != ErrPNotPrime && err != errNotASquare {
		t.Fatalf("composite: %v", err)
	}
}

// A binary field whose polynomial has a term within a word of its degree reduces as one whose
// terms are far below it.
func TestNearReduction(t *testing.T) {
	poly := new(big.Int).SetBit(new(big.Int).SetBit(new(big.Int).SetBit(new(big.Int), 163, 1), 150, 1), 0, 1)
	f := newBinaryField(poly)
	if !f.near {
		t.Fatal("not near")
	}
	g := gf2{f}
	for range 50 {
		x, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 163))
		y, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 163))
		p := new(big.Int)
		for i := range y.BitLen() {
			if y.Bit(i) == 1 {
				p.Xor(p, new(big.Int).Lsh(x, uint(i)))
			}
		}
		if got, want := g.mul(x, y), g.mod(p); got.Cmp(want) != 0 {
			t.Fatalf("%x·%x = %x, want %x", x, y, got, want)
		}
	}
}
