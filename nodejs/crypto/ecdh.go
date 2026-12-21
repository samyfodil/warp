package crypto

import (
	"io"
	"math/big"

	"github.com/samyfodil/warp/nodejs/internal/ec"
	"github.com/samyfodil/warp/nodejs/internal/ossl"
)

// ecdhState is the EC_KEY of node's ECDH: its curve and keys, either key unset (nil).
type ecdhState struct {
	c    *ec.Curve
	priv *big.Int
	pub  *ec.Point
}

// key is the state as an EC key, its private number nil when it has none.
func (s *ecdhState) key() *ossl.ECPrivateKey {
	return &ossl.ECPrivateKey{ECPublicKey: ossl.ECPublicKey{Group: ossl.NamedGroup(s.c, false), Point: *s.pub, Form: ec.Uncompressed},
		D: s.priv}
}

// validPrivate is ECDH::IsKeyValidForCurve: k in [1, n).
func (s *ecdhState) validPrivate(k *big.Int) bool {
	return k.Sign() > 0 && k.Cmp(s.c.N) < 0
}

// generateKeys is EC_KEY_generate_key on a key EC_KEY_new_by_curve_name made, which has no SM2
// range: a new private key in [1, n) and its public key.
func (s *ecdhState) generateKeys(rnd io.Reader) error {
	k, err := ossl.GenerateECKey(rnd, ossl.NamedGroup(s.c, false), false)
	if err != nil {
		return err
	}
	s.priv, s.pub = k.D, &k.Point
	return nil
}

// checkKey is EC_KEY_check_key.
func (s *ecdhState) checkKey() bool {
	if s.pub == nil {
		return false
	}
	k := s.key()
	if s.priv == nil {
		return k.ECPublicKey.CheckKey() == nil
	}
	return k.CheckKey() == nil
}

// sharedX is ECDH_compute_key: the x coordinate of k·peer, the field's length.
func (s *ecdhState) sharedX(peer ec.Point) ([]byte, error) {
	return s.key().ECDH(&ossl.ECPublicKey{Group: ossl.NamedGroup(s.c, false), Point: peer, Form: ec.Uncompressed})
}
