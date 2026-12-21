package crypto

import (
	"crypto/rand"
	_ "embed"
	"errors"
	"io"
	"math/big"
	"strings"
	"sync"

	"filippo.io/bigmod"

	"github.com/samyfodil/warp/nodejs/internal/ossl"
)

// Finite field Diffie-Hellman as OpenSSL 3.0's DH does it (crypto/dh, crypto/ffc), for node's
// DiffieHellman and DiffieHellmanGroup.

const (
	dhMinModulusBits      = 512   // DH_MIN_MODULUS_BITS
	dhMaxModulusBits      = 10000 // OPENSSL_DH_MAX_MODULUS_BITS
	dhCheckMaxModulusBits = 32768 // OPENSSL_DH_CHECK_MAX_MODULUS_BITS

	dhCheckPNotPrime       = 0x01
	dhCheckPNotSafePrime   = 0x02
	dhNotSuitableGenerator = 0x08
	dhModulusTooSmall      = 0x80
	dhModulusTooLarge      = 0x100
	dhCheckPubkeyTooSmall  = 0x01
	dhCheckPubkeyTooLarge  = 0x02
	dhCheckPubkeyInvalid   = 0x04
)

var (
	errDHCheck   = errors.New("DH_check failed")
	errDHKeyGen  = errors.New("DH key generation failed")
	errDHCompute = errors.New("DH_compute_key failed")
)

// dh_groups.txt holds the groups' numbers, from OpenSSL's bn_dh.c and bn_const.c: a line a group,
// its name and p, then q and g for a group whose q is not (p-1)/2 and g not 2.
//
//go:embed dh_groups.txt
var dhGroupTable string

// dhGroup is one of OpenSSL's known groups.
type dhGroup struct {
	name      string
	p, q, g   *big.Int
	keyLength int  // the private key's bits, 0 for twice the group's security strength
	named     bool // in dh_named_groups, which DH_set0_pqg recognizes
}

// dhGroups are node's groups by name (DHPointer::FindGroup: modp1 and modp2 too, which are no named
// group to OpenSSL) and dh_named_groups' in their order.
var dhGroups = sync.OnceValues(func() (map[string]*dhGroup, []*dhGroup) {
	keyLengths := map[string]int{"ffdhe2048": 225, "ffdhe3072": 275, "ffdhe4096": 325, "ffdhe6144": 375,
		"ffdhe8192": 400, "modp5": 200, "modp14": 225, "modp15": 275, "modp16": 325, "modp17": 375, "modp18": 400}
	byName := map[string]*dhGroup{}
	for _, line := range strings.Split(strings.TrimSpace(dhGroupTable), "\n") {
		f := strings.Fields(line)
		num := func(i int) *big.Int {
			n, _ := new(big.Int).SetString(f[i], 16)
			return n
		}
		g := &dhGroup{name: f[0], p: num(1), g: big.NewInt(2), keyLength: keyLengths[f[0]]}
		g.named = g.name != "modp1" && g.name != "modp2"
		if len(f) == 4 {
			g.q, g.g = num(2), num(3)
		} else {
			g.q = new(big.Int).Rsh(g.p, 1)
		}
		byName[g.name] = g
	}
	var named []*dhGroup
	for _, n := range []string{"ffdhe2048", "ffdhe3072", "ffdhe4096", "ffdhe6144", "ffdhe8192", "modp5", "modp14",
		"modp15", "modp16", "modp17", "modp18", "dh_1024_160", "dh_2048_224", "dh_2048_256"} {
		named = append(named, byName[n])
	}
	return byName, named
})

// findDHGroup is DHPointer::FindGroup: node's modp groups, by name in any case.
func findDHGroup(name string) *dhGroup {
	n := strings.ToLower(name)
	if !strings.HasPrefix(n, "modp") {
		return nil
	}
	byName, _ := dhGroups()
	return byName[n]
}

// dhState is an OpenSSL DH: its parameters and keys, any of the keys unset (nil).
type dhState struct {
	p, g      *big.Int
	group     *dhGroup // the named group p and g are, which gives q and the key length
	pub, priv *big.Int
}

// newDH is DH_set0_pqg on a new DH, which recognizes a named group (ossl_dh_cache_named_group).
func newDH(p, g *big.Int) *dhState {
	d := &dhState{p: p, g: g}
	_, named := dhGroups()
	for _, n := range named {
		if p.Cmp(n.p) == 0 && g.Cmp(n.g) == 0 {
			d.group = n
			break
		}
	}
	return d
}

// generateDH is DH_generate_parameters_ex (dh_builtin_genparams): a safe prime of bits bits, which
// p % 24 == 23 makes 2 a generator of, p % 60 == 59 5, and p % 12 == 11 others.
func generateDH(rnd io.Reader, bits, generator int) (*dhState, error) {
	switch {
	case bits > dhMaxModulusBits:
		return nil, &ossl.Error{Lib: ossl.LibDH, Reason: "modulus too large"}
	case bits < dhMinModulusBits:
		return nil, &ossl.Error{Lib: ossl.LibDH, Reason: "modulus too small"}
	case generator <= 1:
		return nil, &ossl.Error{Lib: ossl.LibDH, Reason: "bad generator"}
	}
	add, rem := int64(12), int64(11)
	switch generator {
	case 2:
		add, rem = 24, 23
	case 5:
		add, rem = 60, 59
	}
	p, err := generatePrime(rnd, bits, true, big.NewInt(add), big.NewInt(rem))
	if err != nil {
		return nil, err
	}
	return &dhState{p: p, g: big.NewInt(int64(generator))}, nil
}

// check is DH_check: the DH_CHECK_* flags of what is wrong with the parameters, errDHCheck when p
// is too large to check.
func (d *dhState) check(rnd io.Reader) (int, error) {
	if d.group != nil {
		return 0, nil
	}
	bits := d.p.BitLen()
	if bits > dhCheckMaxModulusBits {
		return 0, errDHCheck
	}
	codes := 0
	if d.p.Bit(0) == 0 {
		codes |= dhCheckPNotPrime
	}
	if d.g.Cmp(big.NewInt(1)) <= 0 || d.g.Cmp(new(big.Int).Sub(d.p, big.NewInt(1))) >= 0 {
		codes |= dhNotSuitableGenerator
	}
	if bits < dhMinModulusBits {
		codes |= dhModulusTooSmall
	}
	if bits > dhMaxModulusBits {
		codes |= dhModulusTooLarge
	}
	prime, err := bnCheckPrime(rnd, d.p, 0, true)
	if err != nil {
		return 0, err
	}
	if !prime {
		return codes | dhCheckPNotPrime, nil
	}
	prime, err = bnCheckPrime(rnd, new(big.Int).Rsh(d.p, 1), 0, true)
	if err != nil {
		return 0, err
	}
	if !prime {
		codes |= dhCheckPNotSafePrime
	}
	return codes, nil
}

// checkPublicKey is DH_check_pub_key: the DH_CHECK_PUBKEY_* flags of what is wrong with pub as a
// peer's key, errDHCheck when p is too large to check.
func (d *dhState) checkPublicKey(pub *big.Int) (int, error) {
	if d.p.BitLen() > dhCheckMaxModulusBits {
		return 0, errDHCheck
	}
	codes := 0
	if pub.Cmp(big.NewInt(1)) <= 0 {
		codes |= dhCheckPubkeyTooSmall
	}
	if pub.Cmp(new(big.Int).Sub(d.p, big.NewInt(1))) >= 0 {
		codes |= dhCheckPubkeyTooLarge
	}
	if codes == 0 && d.group != nil && new(big.Int).Exp(pub, d.group.q, d.p).Cmp(big.NewInt(1)) != 0 {
		codes |= dhCheckPubkeyInvalid
	}
	return codes, nil
}

// modExp is x^e mod p in constant time for the secret e, as BN_mod_exp_mont_consttime: an error for
// an even p.
func modExp(x, e, p *big.Int) (*big.Int, error) {
	if p.Bit(0) == 0 {
		return nil, errDHCompute
	}
	m, err := bigmod.NewModulus(p.Bytes())
	if err != nil {
		return nil, err
	}
	base, err := bigmod.NewNat().SetBytes(new(big.Int).Mod(x, p).Bytes(), m)
	if err != nil {
		return nil, err
	}
	return new(big.Int).SetBytes(bigmod.NewNat().Exp(base, e.Bytes(), m).Bytes(m)), nil
}

// generateKeys is DH_generate_key: a private key if there is none, and the public key of the private
// one.
func (d *dhState) generateKeys(rnd io.Reader) error {
	bits := d.p.BitLen()
	if bits > dhMaxModulusBits || bits < dhMinModulusBits {
		return errDHKeyGen
	}
	priv := d.priv
	if priv == nil {
		var err error
		if priv, err = d.newPrivateKey(rnd); err != nil {
			return err
		}
	}
	pub, err := modExp(d.g, priv, d.p)
	if err != nil {
		return err
	}
	d.priv, d.pub = priv, pub
	return nil
}

func (d *dhState) newPrivateKey(rnd io.Reader) (*big.Int, error) {
	if d.group == nil {
		return randBits(rnd, d.p.BitLen()-1, randTopOne, false)
	}
	// ossl_ffc_generate_private_key: 1 + a random number of keyLength bits (twice the security
	// strength when the group has none) below q.
	s := securityBits(d.p.BitLen())
	n := d.group.keyLength
	if n == 0 {
		n = 2 * s
	}
	q := d.group.q
	if s == 0 || n < 2*s || n > q.BitLen() {
		return nil, errDHKeyGen
	}
	twoN := new(big.Int).Lsh(big.NewInt(1), uint(n))
	m := twoN
	if twoN.Cmp(q) > 0 {
		m = q
	}
	for {
		priv, err := rand.Int(rnd, twoN)
		if err != nil {
			return nil, err
		}
		if priv.Add(priv, big.NewInt(1)).Cmp(m) < 0 {
			return priv, nil
		}
	}
}

// computeSecret is DH_compute_key, as node pads it: the shared secret with peer, p's length in
// bytes; all zeros when p is too small, and nil when OpenSSL fails.
func (d *dhState) computeSecret(peer *big.Int) []byte {
	bits := d.p.BitLen()
	size := (bits + 7) / 8
	if bits > dhMaxModulusBits {
		return nil
	}
	if bits < dhMinModulusBits {
		return make([]byte, size)
	}
	if d.priv == nil {
		return nil
	}
	z, err := modExp(peer, d.priv, d.p)
	if err != nil || z.Cmp(big.NewInt(1)) <= 0 || z.Cmp(new(big.Int).Sub(d.p, big.NewInt(1))) == 0 {
		return nil
	}
	return z.FillBytes(make([]byte, size))
}

// securityBits is ossl_ifc_ffc_compute_security_bits (SP 800-56B rev 2 Appendix D): the strength
// of a modulus of n bits.
func securityBits(n int) int {
	switch n {
	case 2048:
		return 112
	case 3072:
		return 128
	case 4096:
		return 152
	case 6144:
		return 176
	case 7680:
		return 192
	case 8192:
		return 200
	case 15360:
		return 256
	}
	if n >= 687737 {
		return 1200
	}
	if n < 8 {
		return 0
	}
	var limit uint16 = 1200
	if n <= 7680 {
		limit = 192
	} else if n <= 15360 {
		limit = 256
	}
	const (
		scale     = 1 << 18
		cbrtScale = 1 << (2 * 18 / 3)
		log2      = 0x02c5c8
		logE      = 0x05c551
		c1923     = 0x07b126
		c4690     = 0x12c28f
	)
	mul2 := func(a, b uint64) uint64 { return a * b / scale }
	icbrt64 := func(x uint64) uint64 {
		var r uint64
		for s := 63; s >= 0; s -= 3 {
			r <<= 1
			b := 3*r*(r+1) + 1
			if x>>s >= b {
				x -= b << s
				r++
			}
		}
		return r * cbrtScale
	}
	ilogE := func(v uint64) uint64 {
		var r uint64
		for v >= 2*scale {
			v >>= 1
			r += scale
		}
		for i := uint64(scale / 2); i != 0; i /= 2 {
			v = mul2(v, v)
			if v >= 2*scale {
				v >>= 1
				r += i
			}
		}
		return uint64(uint32(r * scale / logE))
	}
	x := uint64(n) * log2
	lx := ilogE(x)
	y := uint16((mul2(c1923, icbrt64(mul2(mul2(x, lx), lx))) - c4690) / log2)
	y = (y + 4) &^ 7
	return int(min(y, limit))
}

// opensslPlain is an OpenSSL error a crypto job reports as node's CryptoErrorStore does: a plain
// Error of its message, no code.
type opensslPlain string

func (e opensslPlain) Error() string { return string(e) }
