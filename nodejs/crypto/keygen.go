package crypto

import (
	"crypto/rand"
	"crypto/rsa"
	"hash"
	"io"
	"math/big"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/internal/ossl"
)

// Key pair generation as node's KeyPairGenJobs make it with OpenSSL 3.0's providers.

// jobFailed is a crypto job's failure: the errors OpenSSL raised, first to last, which node reports
// undecorated (CryptoErrorStore's); none for a key generation OpenSSL raised nothing for.
type jobFailed []string

func (e jobFailed) Error() string {
	if len(e) == 0 {
		return "Key generation job failed"
	}
	return e[0]
}

// keygenFailure is err, an *ossl.Error, as the failure of the job it ended.
func keygenFailure(err error) error {
	e, ok := err.(*ossl.Error)
	if !ok {
		return err
	}
	rs := e.Errors()
	f := make(jobFailed, len(rs))
	for i, r := range rs {
		f[i] = r.String()
	}
	return f
}

// signJobFailure is a sign or verify job's err as the job reports it.
func signJobFailure(err error) error {
	if err == nil || !opensslMessage.MatchString(err.Error()) {
		return err
	}
	return jobFailed(raisedMessages(err))
}

// The parameter encodings an EcKeyPairGenJob takes.
const (
	opensslECExplicitCurve = 0 // OPENSSL_EC_EXPLICIT_CURVE
	opensslECNamedCurve    = 1 // OPENSSL_EC_NAMED_CURVE
)

// keygenJob is a KeyPairGenJob's configuration, as its AdditionalConfig reads it.
type keygenJob struct {
	typ      string
	bits     int
	exponent uint64
	pss      *pssKeygen
	divisor  int // DSA's q bits, -1 for the context's default
	curve    string
	explicit bool     // the EC key's parameters encoded in full (OPENSSL_EC_EXPLICIT_CURVE)
	dh       *dhState // DH's group or prime and generator; nil for parameters of dhBits to generate
	dhBits   int
	dhGen    int
}

// pssKeygen are the restrictions an RSA-PSS key is generated with: nil digests and a negative
// salt length for those the job names none of.
type pssKeygen struct {
	md, mgf1   *digest
	saltLength int
}

// keygenJob reads the job (type, ...its configuration) of the first n arguments; a configuration
// node refuses throws as the job is made.
func (b *binding) keygenJob(a *args, n int) (*keygenJob, error) {
	j := &keygenJob{typ: a.Argument(0).String(), divisor: -1}
	switch j.typ {
	case "rsa", "rsa-pss":
		j.bits, j.exponent = a.int(1), uint64(a.int(2))
		if j.typ == "rsa" {
			break
		}
		j.pss = &pssKeygen{saltLength: -1}
		for i, d := range []**digest{&j.pss.md, &j.pss.mgf1} {
			v := a.Argument(3 + i)
			if v.IsUndefined() {
				continue
			}
			if *d = lookupDigest(v.String()); *d == nil {
				what := "Invalid digest: "
				if i == 1 {
					what = "Invalid MGF1 digest: "
				}
				return nil, nerrors.Coded(b.r, "TypeError", "ERR_CRYPTO_INVALID_DIGEST", what+v.String())
			}
		}
		if v := a.Argument(5); !v.IsUndefined() {
			j.pss.saltLength = a.int(5)
		}
	case "dsa":
		j.bits, j.divisor = a.int(1), a.int(2)
	case "ec":
		j.curve, j.explicit = a.Argument(1).String(), a.int(2) == opensslECExplicitCurve
	case "dh":
		switch v := a.Argument(1); {
		case v.IsString():
			g := findDHGroup(v.String())
			if g == nil {
				return nil, nerrors.Coded(b.r, "Error", "ERR_CRYPTO_UNKNOWN_DH_GROUP", "Unknown DH group")
			}
			j.dh = newDH(g.p, big.NewInt(2))
		case v.IsNumber():
			j.dhBits, j.dhGen = a.int(1), a.int(2)
		default:
			j.dh = newDH(new(big.Int).SetBytes(a.bytes(1)), big.NewInt(int64(a.int(2))))
		}
	}
	return j, a.err
}

// run generates the job's key pair from the providers p: under fips=yes, none has the key type's
// management.
func (j *keygenJob) run(rnd io.Reader, p ossl.Providers) (*keyData, error) {
	if p.Props.FIPS() {
		return nil, keygenFailure(&ossl.Error{Lib: ossl.LibEVP, Reason: "unsupported"})
	}
	var priv any
	var err error
	switch j.typ {
	case "rsa":
		priv, err = generateRSA(rnd, j.bits, j.exponent)
	case "rsa-pss":
		priv, err = j.rsaPSS(rnd, p)
	case "dsa":
		priv, err = dsaKeygen(rnd, j.bits, j.divisor)
	case "dh":
		priv, err = j.dhKeygen(rnd)
	case "ec":
		return ecKeygen(rnd, j.curve, j.explicit)
	default:
		return generateKeyPair(rnd, j.typ)
	}
	if err != nil {
		return nil, keygenFailure(err)
	}
	return privateKeyData(priv), nil
}

// ── RSA ──────────────────────────────────────────────────────────────────────────────────────────

// rsaKeygenParams are the checks of an RSA key generation context's settings, as node makes them:
// the size, then an exponent other than 65537, whose translation to a parameter allocates its
// bytes (none for 0).
func rsaKeygenParams(bits int, e uint64) error {
	if bits < 512 {
		return &ossl.Error{Lib: ossl.LibProv, Reason: "key size too small"}
	}
	if e == 0 {
		return &ossl.Error{Lib: ossl.LibEVP, Reason: "malloc failure"}
	}
	return nil
}

// generateRSA is an RSA key from a generation context of bits and e.
func generateRSA(rnd io.Reader, bits int, e uint64) (*rsa.PrivateKey, error) {
	if err := rsaKeygenParams(bits, e); err != nil {
		return nil, err
	}
	return rsaKeygen(rnd, bits, e)
}

func (j *keygenJob) rsaPSS(rnd io.Reader, p ossl.Providers) (*ossl.RSAPSSPrivateKey, error) {
	if err := rsaKeygenParams(j.bits, j.exponent); err != nil {
		return nil, err
	}
	params, err := j.pss.params(p)
	if err != nil {
		return nil, err
	}
	k, err := rsaKeygen(rnd, j.bits, j.exponent)
	if err != nil {
		return nil, err
	}
	return &ossl.RSAPSSPrivateKey{Key: k, Params: params}, nil
}

// params are the restrictions as node sets them on the context (MGF1's digest the key's, and the
// salt as long as its digest, unless named) and OpenSSL keeps them: any of them makes all of them
// restricted, at RFC 4055's defaults, and a digest outside OAEPPSSDigests is NID_undef's.
func (o *pssKeygen) params(pr ossl.Providers) (*ossl.PSSParams, error) {
	mgf1, salt := o.mgf1, o.saltLength
	if mgf1 == nil {
		mgf1 = o.md
	}
	if salt < 0 && o.md != nil {
		salt = o.md.size
	}
	if mgf1 == nil && salt < 0 {
		return nil, nil
	}
	p := &ossl.PSSParams{Hash: "sha1", MGF1Hash: "sha1", SaltLength: 20, Trailer: 1}
	for _, f := range []struct {
		d    *digest
		name *string
	}{{o.md, &p.Hash}, {mgf1, &p.MGF1Hash}} {
		if f.d == nil {
			continue
		}
		if !pr.Fetch(f.d.legacy) {
			return nil, &ossl.Error{Lib: ossl.LibEVP, Reason: "unsupported"}
		}
		*f.name = "undefined"
		if _, ok := ossl.OAEPPSSDigests[f.d.name]; ok {
			*f.name = f.d.name
		}
	}
	if salt >= 0 {
		p.SaltLength = salt
	}
	return p, nil
}

// rsaKeygen is rsa_keygen: a key of bits with public exponent e, by SP 800-56B for one of 2048 bits
// and up whose exponent passes 16 bits, else rsa_multiprime_keygen's two primes.
func rsaKeygen(rnd io.Reader, bits int, e uint64) (*rsa.PrivateKey, error) {
	if e&1 == 0 || e == 1 {
		return nil, &ossl.Error{Lib: ossl.LibRSA, Reason: "pub exponent out of range"}
	}
	E := new(big.Int).SetUint64(e)
	var p, q, d *big.Int
	var err error
	if bits >= 2048 && E.BitLen() > 16 {
		p, q, d, err = rsaSP80056B(rnd, bits, E)
	} else {
		p, q, d, err = rsaMultiprime(rnd, bits, E)
	}
	if err != nil {
		return nil, err
	}
	one := big.NewInt(1)
	k := &rsa.PrivateKey{
		PublicKey: rsa.PublicKey{N: new(big.Int).Mul(p, q), E: int(e)},
		D:         d,
		Primes:    []*big.Int{p, q},
		Precomputed: rsa.PrecomputedValues{
			Dp:   new(big.Int).Mod(d, new(big.Int).Sub(p, one)),
			Dq:   new(big.Int).Mod(d, new(big.Int).Sub(q, one)),
			Qinv: new(big.Int).ModInverse(q, p),
		},
	}
	// Go's precomputation takes no exponent past 2^31-1; rawRSA's CRT takes the values above.
	k.Precompute()
	return k, nil
}

// rsaMultiprime is rsa_multiprime_keygen of two primes: p of (bits+1)/2 bits and q of bits/2, each
// distinct and coprime with e less one, n's top four bits between 9 and 15, p the larger, and
// d = e^-1 mod (p-1)(q-1).
func rsaMultiprime(rnd io.Reader, bits int, e *big.Int) (p, q, d *big.Int, err error) {
	one := big.NewInt(1)
	var t, g big.Int
	prime := func(b int, prev *big.Int) (*big.Int, error) {
		for {
			x, err := generatePrime(rnd, b, false, nil, nil)
			if err != nil {
				return nil, err
			}
			if prev != nil && x.Cmp(prev) == 0 {
				continue
			}
			if g.GCD(nil, nil, t.Sub(x, one), e).Cmp(one) == 0 {
				return x, nil
			}
		}
	}
	for p == nil {
		if p, err = prime((bits+1)/2, nil); err != nil {
			return nil, nil, nil, err
		}
		for retries := 0; ; retries++ {
			if q, err = prime(bits/2, p); err != nil {
				return nil, nil, nil, err
			}
			if top := word(t.Rsh(t.Mul(p, q), uint(bits-4))); top >= 9 && top <= 15 {
				break
			}
			if retries == 4 {
				p = nil
				break
			}
		}
	}
	if p.Cmp(q) < 0 {
		p, q = q, p
	}
	phi := new(big.Int).Mul(new(big.Int).Sub(p, one), new(big.Int).Sub(q, one))
	return p, q, new(big.Int).ModInverse(e, phi), nil
}

// rsaSP80056B is ossl_rsa_sp800_56b_generate_key: FIPS 186-4 probable primes p and q, of nbits/2
// bits each, far enough apart (as their X are), p the larger, and d = e^-1 mod lcm(p-1, q-1),
// generating again a d of half the bits or fewer.
func rsaSP80056B(rnd io.Reader, nbits int, e *big.Int) (p, q, d *big.Int, err error) {
	one := big.NewInt(1)
	for {
		var xp, xq *big.Int
		if p, xp, err = fips186Prime(rnd, nbits, e); err != nil {
			return nil, nil, nil, err
		}
		for {
			if q, xq, err = fips186Prime(rnd, nbits, e); err != nil {
				return nil, nil, nil, err
			}
			if pMinusQDiff(xp, xq, nbits) && pMinusQDiff(p, q, nbits) {
				break
			}
		}
		if p.Cmp(q) < 0 {
			p, q = q, p
		}
		p1, q1 := new(big.Int).Sub(p, one), new(big.Int).Sub(q, one)
		lcm := new(big.Int).Mul(p1, q1)
		lcm.Div(lcm, new(big.Int).GCD(nil, nil, p1, q1))
		if d = new(big.Int).ModInverse(e, lcm); d.BitLen() > nbits>>1 {
			return p, q, d, nil
		}
	}
}

// pMinusQDiff is ossl_rsa_check_pminusq_diff: whether |a - b| - 1 has more than nbits/2 - 100 bits.
func pMinusQDiff(a, b *big.Int, nbits int) bool {
	diff := new(big.Int).Sub(a, b)
	diff.Abs(diff)
	if diff.Sign() == 0 {
		return false
	}
	return diff.Sub(diff, big.NewInt(1)).BitLen() > nbits>>1-100
}

// invSqrt2 is 2^256 / sqrt(2), rounded up (ossl_bn_inv_sqrt_2).
var invSqrt2, _ = new(big.Int).SetString("B504F333F9DE6484597D89B3754ABE9F1D6F60BA893BA84CED17AC8583339916", 16)

// fips186Prime is ossl_bn_rsa_fips186_4_gen_prob_primes: a probable prime for a key of nlen bits,
// derived from two auxiliary primes, and the X it was derived from.
func fips186Prime(rnd io.Reader, nlen int, e *big.Int) (p, x *big.Int, err error) {
	bitlen, maxSum := 141, 1007
	switch {
	case nlen >= 4096:
		bitlen, maxSum = 201, 2030
	case nlen >= 3072:
		bitlen, maxSum = 171, 1518
	}
	var aux [2]*big.Int
	for i := range aux {
		if aux[i], err = randBits(rnd, bitlen, randTopOne, true); err != nil {
			return nil, nil, err
		}
	}
	for _, a := range aux {
		for {
			ok, err := bnCheckPrime(rnd, a, 0, true)
			if err != nil {
				return nil, nil, err
			}
			if ok {
				break
			}
			a.Add(a, big.NewInt(2))
		}
	}
	if aux[0].BitLen()+aux[1].BitLen() >= maxSum {
		return nil, nil, &ossl.Error{}
	}
	return derivePrime(rnd, nlen, aux[0], aux[1], e)
}

// derivePrime is ossl_bn_rsa_fips186_4_derive_prime (FIPS 186-4 C.9): a prime Y of nlen/2 bits
// with Y-1 a multiple of r1 and coprime with e, Y+1 a multiple of r2, from a random X of at least
// 2^(nlen/2 - 1/2).
func derivePrime(rnd io.Reader, nlen int, r1, r2, e *big.Int) (y, x *big.Int, err error) {
	bits := nlen >> 1
	one := big.NewInt(1)
	base := new(big.Int).Lsh(invSqrt2, uint(bits-invSqrt2.BitLen()))
	rng := new(big.Int).Lsh(one, uint(bits))
	rng.Sub(rng, base)
	r1x2 := new(big.Int).Lsh(r1, 1)
	var t big.Int
	if t.GCD(nil, nil, r1x2, r2).Cmp(one) != 0 {
		return nil, nil, &ossl.Error{}
	}
	R := new(big.Int).ModInverse(r2, r1x2)
	R.Mul(R, r2)
	R.Sub(R, t.Mul(t.ModInverse(r1x2, r2), r1x2))
	r1r2x2 := new(big.Int).Mul(r1x2, r2)
	if R.Sign() < 0 {
		R.Add(R, r1r2x2)
	}
	imax := 20 * bits
	for {
		if x, err = rand.Int(rnd, rng); err != nil {
			return nil, nil, err
		}
		x.Add(x, base)
		y = new(big.Int).Sub(R, x)
		y.Mod(y, r1r2x2).Add(y, x)
		for i := 0; y.BitLen() <= bits; {
			if t.GCD(nil, nil, t.Sub(y, one), e).Cmp(one) == 0 {
				ok, err := bnCheckPrime(rnd, y, 0, true)
				if err != nil {
					return nil, nil, err
				}
				if ok {
					return y, x, nil
				}
			}
			if i++; i >= imax {
				return nil, nil, &ossl.Error{Lib: ossl.LibBN, Reason: "no prime candidate"}
			}
			y.Add(y, r1r2x2)
		}
	}
}

// ── DSA ──────────────────────────────────────────────────────────────────────────────────────────

// dsaKeygen is a DSA key as node's job makes one: parameters of L and N bits (N -1 for the
// context's 224) by FIPS 186-2 below 2048 bits and FIPS 186-4 from there, then a key from a
// context that checks them by FIPS 186-4's rules (its default size clears the legacy flag).
func dsaKeygen(rnd io.Reader, L, N int) (*ossl.DSAPrivateKey, error) {
	if N < 0 {
		N = 224
	}
	gen := ffcParams186_4
	if L < 2048 {
		gen = ffcParams186_2
	}
	p, q, g, err := gen(rnd, L, N)
	if err != nil {
		return nil, err
	}
	L, N = p.BitLen(), q.BitLen()
	if ffcDigest(N) == nil || L <= N {
		return nil, &ossl.Error{}
	}
	if !dsaValidLN(L, N) {
		return nil, &ossl.Error{Lib: ossl.LibDSA, Reason: "bad ffc parameters"}
	}
	x, err := ffcPrivateKey(rnd, q, N, 80)
	if err != nil {
		return nil, err
	}
	y, _ := ossl.ModExp(g, x, p)
	return &ossl.DSAPrivateKey{DSAPublicKey: ossl.DSAPublicKey{P: p, Q: q, G: g, Y: y}, X: x}, nil
}

// dsaValidLN is ffc_validate_LN for DSA outside FIPS mode.
func dsaValidLN(L, N int) bool {
	return L >= 3072 && N >= 256 || L >= 2048 && N >= 224 || L >= 1024 && N >= 160
}

// ffcDigest is default_mdname's digest for a q of N bits.
func ffcDigest(N int) *digest {
	switch N {
	case 160:
		return digests["sha1"]
	case 224:
		return digests["sha224"]
	case 256:
		return digests["sha256"]
	}
	return nil
}

// ffcParams186_2 is ossl_ffc_params_FIPS186_2_generate: q of N bits from a random seed, H(seed) xor
// H(seed+1), p of L bits (rounded up to 64) from the seed's following hashes, and g.
func ffcParams186_2(rnd io.Reader, L, N int) (p, q, g *big.Int, err error) {
	if N == 0 {
		N = 160
		if L >= 2048 {
			N = 256
		}
	}
	md := ffcDigest(N)
	if md == nil || L < 512 {
		return nil, nil, nil, &ossl.Error{}
	}
	L = (L + 63) / 64 * 64
	qsize := N >> 3
	h := md.new()
	seed, buf := make([]byte, qsize), make([]byte, qsize)
	for {
		for {
			if _, err := io.ReadFull(rnd, seed); err != nil {
				return nil, nil, nil, err
			}
			copy(buf, seed)
			increment(buf)
			u := digestOf(h, seed)
			for i, c := range digestOf(h, buf)[:qsize] {
				u[i] ^= c
			}
			u[0] |= 0x80
			u[qsize-1] |= 1
			q = new(big.Int).SetBytes(u[:qsize])
			ok, err := bnCheckPrime(rnd, q, 0, true)
			if err != nil {
				return nil, nil, nil, err
			}
			if ok {
				break
			}
		}
		if p, err = ffcGenerateP(rnd, h, 4*L-1, (L-1)/160, buf, q, L); err != nil || p != nil {
			break
		}
	}
	if err != nil {
		return nil, nil, nil, err
	}
	g, err = unverifiableG(p, q)
	return p, q, g, err
}

// ffcParams186_4 is ossl_ffc_params_FIPS186_4_generate (FIPS 186-4 A.1.1.2): q of N bits from
// H(seed), p of L bits from the seed's following hashes, and g.
func ffcParams186_4(rnd io.Reader, L, N int) (p, q, g *big.Int, err error) {
	if N == 0 {
		N = 160
		if L >= 2048 {
			N = 256
		}
	}
	md := ffcDigest(N)
	if md == nil || L <= N {
		return nil, nil, nil, &ossl.Error{}
	}
	if !dsaValidLN(L, N) {
		return nil, nil, nil, &ossl.Error{Lib: ossl.LibDSA, Reason: "bad ffc parameters"}
	}
	h := md.new()
	mdsize, qsize := h.Size(), N>>3
	seed, buf := make([]byte, mdsize), make([]byte, mdsize)
	for {
		for {
			if _, err := io.ReadFull(rnd, seed); err != nil {
				return nil, nil, nil, err
			}
			u := digestOf(h, seed)[mdsize-qsize:]
			u[0] |= 0x80
			u[qsize-1] |= 1
			q = new(big.Int).SetBytes(u)
			ok, err := bnCheckPrime(rnd, q, 0, true)
			if err != nil {
				return nil, nil, nil, err
			}
			if ok {
				break
			}
		}
		copy(buf, seed)
		if p, err = ffcGenerateP(rnd, h, 4*L-1, (L-1)/(mdsize*8), buf, q, L); err != nil || p != nil {
			break
		}
	}
	if err != nil {
		return nil, nil, nil, err
	}
	g, err = unverifiableG(p, q)
	return p, q, g, err
}

// ffcGenerateP is generate_p: for counters up to maxCounter, W of n+1 hashes of buf, incremented
// before each, X = W mod 2^(L-1) + 2^(L-1) and p = X - (X mod 2q - 1), the first p of L bits that
// is prime; nil when none is.
func ffcGenerateP(rnd io.Reader, h hash.Hash, maxCounter, n int, buf []byte, q *big.Int, L int) (*big.Int, error) {
	one := big.NewInt(1)
	test := new(big.Int).Lsh(one, uint(L-1))
	q2 := new(big.Int).Lsh(q, 1)
	mdbits := uint(h.Size() * 8)
	var w, t, c big.Int
	for i := 0; i <= maxCounter; i++ {
		w.SetInt64(0)
		for j := 0; j <= n; j++ {
			increment(buf)
			w.Add(&w, t.Lsh(t.SetBytes(digestOf(h, buf)), mdbits*uint(j)))
		}
		x := w.Add(w.Mod(&w, test), test)
		p := new(big.Int).Sub(x, c.Sub(c.Mod(x, q2), one))
		if p.Cmp(test) < 0 {
			continue
		}
		ok, err := bnCheckPrime(rnd, p, 0, true)
		if err != nil || ok {
			return p, err
		}
	}
	return nil, nil
}

// unverifiableG is generate_unverifiable_g (FIPS 186-4 A.2.1): h^((p-1)/q) mod p for the least
// h from 2 that makes it more than 1.
func unverifiableG(p, q *big.Int) (*big.Int, error) {
	one := big.NewInt(1)
	pm1 := new(big.Int).Sub(p, one)
	e := new(big.Int).Div(pm1, q)
	for h := big.NewInt(2); h.Cmp(pm1) < 0; h.Add(h, one) {
		if g, _ := ossl.ModExp(h, e, p); g.Cmp(one) > 0 {
			return g, nil
		}
	}
	return nil, &ossl.Error{}
}

// ffcPrivateKey is ossl_ffc_generate_private_key: 1 + a random number of n bits, below q, for a
// security strength of s; errFFCPrivateKey when n does not suit s and q.
func ffcPrivateKey(rnd io.Reader, q *big.Int, n, s int) (*big.Int, error) {
	if s == 0 || n < 2*s || n > q.BitLen() {
		return nil, errFFCPrivateKey
	}
	twoN := new(big.Int).Lsh(big.NewInt(1), uint(n))
	m := twoN
	if twoN.Cmp(q) > 0 {
		m = q
	}
	for {
		x, err := rand.Int(rnd, twoN)
		if err != nil {
			return nil, err
		}
		if x.Add(x, big.NewInt(1)).Cmp(m) < 0 {
			return x, nil
		}
	}
}

var errFFCPrivateKey = &ossl.Error{}

// increment adds one to b, a big-endian number, wrapping around.
func increment(b []byte) {
	for i := len(b) - 1; i >= 0; i-- {
		if b[i]++; b[i] != 0 {
			return
		}
	}
}

func digestOf(h hash.Hash, b []byte) []byte {
	h.Reset()
	h.Write(b)
	return h.Sum(nil)
}

// ── DH ───────────────────────────────────────────────────────────────────────────────────────────

// dhKeygen is a DH key as node's job makes one: from the group or prime it names, or parameters it
// generates, as DH_generate_key makes it, which raises a BN lib error after any failure past its
// checks of p's size.
func (j *keygenJob) dhKeygen(rnd io.Reader) (*ossl.DHPrivateKey, error) {
	d := j.dh
	if d == nil {
		var err error
		if d, err = generateDH(rnd, j.dhBits, j.dhGen); err != nil {
			return nil, err
		}
	}
	switch bits := d.p.BitLen(); {
	case bits > dhMaxModulusBits:
		return nil, &ossl.Error{Lib: ossl.LibDH, Reason: "modulus too large"}
	case bits < dhMinModulusBits:
		return nil, &ossl.Error{Lib: ossl.LibDH, Reason: "modulus too small"}
	}
	bnLib := ossl.Raised{Lib: ossl.LibDH, Reason: "BN lib"}
	x, err := d.newPrivateKey(rnd)
	if err == errDHKeyGen {
		return nil, &ossl.Error{Lib: bnLib.Lib, Reason: bnLib.Reason}
	}
	if err != nil {
		return nil, err
	}
	y, ok := ossl.ModExp(d.g, x, d.p)
	if !ok {
		// The Montgomery context of an even p: R = 2^64 has no inverse modulo its low word.
		return nil, &ossl.Error{Lib: ossl.LibBN, Reason: "no inverse", Then: []ossl.Raised{bnLib}}
	}
	return &ossl.DHPrivateKey{DHPublicKey: ossl.DHPublicKey{DHGroup: ossl.DHGroup{P: d.p, G: d.g, Counter: -1}, Y: y}, X: x}, nil
}

// ── the binding ──────────────────────────────────────────────────────────────────────────────────

// generateKeyPair is the KeyPairGenJobs: (type, ...its configuration[, callback]) → [public,
// private], the callback's for a job run on the pool.
func (b *binding) generateKeyPair(a *args) (js.Value, error) {
	n := len(a.Arguments)
	cb := a.Argument(n - 1)
	async := n > 1 && cb.IsFunction()
	if async {
		n--
	}
	j, err := b.keygenJob(a, n)
	if err != nil {
		return js.Value{}, err
	}
	pair := func(k *keyData) (js.Value, error) {
		pub, err := b.newHandle(k.publicHalf())
		if err != nil {
			return js.Value{}, err
		}
		priv, err := b.newHandle(k)
		if err != nil {
			return js.Value{}, err
		}
		return b.r.NewArray(pub, priv)
	}
	p := b.q.P
	if async {
		return js.Value{}, b.async(cb, func() (func() (js.Value, error), error) {
			k, err := j.run(b.rnd, p)
			return func() (js.Value, error) { return pair(k) }, err
		})
	}
	b.syncJob()
	k, err := j.run(b.rnd, p)
	if err != nil {
		return js.Value{}, b.throw(err)
	}
	return pair(k)
}
