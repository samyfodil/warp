package block

import (
	"crypto/cipher"
	"crypto/subtle"
	"encoding/binary"
)

// The key wrap functions are OpenSSL's CRYPTO_128_wrap, _unwrap, _wrap_pad and _unwrap_pad:
// RFC 3394 and RFC 5649 over a 16-byte block cipher, nil iv meaning the RFCs' default. Each is
// false where OpenSSL's returns 0.

const wrapMax = 1 << 31

var defaultIV = []byte{0xa6, 0xa6, 0xa6, 0xa6, 0xa6, 0xa6, 0xa6, 0xa6}

var defaultAIV = []byte{0xa6, 0x59, 0x59, 0xa6}

func Wrap(b cipher.Block, iv, in []byte) ([]byte, bool) {
	if len(in)%8 != 0 || len(in) < 16 || len(in) > wrapMax {
		return nil, false
	}
	if iv == nil {
		iv = defaultIV
	}
	out := make([]byte, len(in)+8)
	copy(out[8:], in)
	var B [16]byte
	copy(B[:8], iv)
	t := uint64(1)
	for range 6 {
		for i := 8; i < len(out); i, t = i+8, t+1 {
			copy(B[8:], out[i:i+8])
			b.Encrypt(B[:], B[:])
			xorCounter(B[:8], t)
			copy(out[i:i+8], B[8:])
		}
	}
	copy(out, B[:8])
	return out, true
}

func xorCounter(a []byte, t uint64) {
	a[7] ^= byte(t)
	if t > 0xff {
		a[6] ^= byte(t >> 8)
		a[5] ^= byte(t >> 16)
		a[4] ^= byte(t >> 24)
	}
}

// unwrapRaw is crypto_128_unwrap_raw: the text and the integrity value it ends with.
func unwrapRaw(b cipher.Block, in []byte) (out, a []byte, ok bool) {
	n := len(in) - 8
	if n%8 != 0 || n < 16 || n > wrapMax {
		return nil, nil, false
	}
	var B [16]byte
	copy(B[:8], in[:8])
	out = append([]byte(nil), in[8:]...)
	t := uint64(6 * (n >> 3))
	for range 6 {
		for i := n - 8; i >= 0; i, t = i-8, t-1 {
			xorCounter(B[:8], t)
			copy(B[8:], out[i:i+8])
			b.Decrypt(B[:], B[:])
			copy(out[i:i+8], B[8:])
		}
	}
	return out, B[:8], true
}

func Unwrap(b cipher.Block, iv, in []byte) ([]byte, bool) {
	out, a, ok := unwrapRaw(b, in)
	if !ok {
		return nil, false
	}
	if iv == nil {
		iv = defaultIV
	}
	if subtle.ConstantTimeCompare(a, iv[:8]) != 1 {
		return nil, false
	}
	return out, true
}

func WrapPad(b cipher.Block, icv, in []byte) ([]byte, bool) {
	if len(in) == 0 || len(in) >= wrapMax {
		return nil, false
	}
	if icv == nil {
		icv = defaultAIV
	}
	padded := (len(in) + 7) / 8 * 8
	aiv := make([]byte, 8)
	copy(aiv, icv[:4])
	binary.BigEndian.PutUint32(aiv[4:], uint32(len(in)))
	if padded == 8 {
		out := make([]byte, 16)
		copy(out, aiv)
		copy(out[8:], in)
		b.Encrypt(out, out)
		return out, true
	}
	p := make([]byte, padded)
	copy(p, in)
	return Wrap(b, aiv, p)
}

func UnwrapPad(b cipher.Block, icv, in []byte) ([]byte, bool) {
	if len(in)%8 != 0 || len(in) < 16 || len(in) >= wrapMax {
		return nil, false
	}
	n := len(in)/8 - 1
	var out, aiv []byte
	if len(in) == 16 {
		buf := make([]byte, 16)
		b.Decrypt(buf, in)
		aiv, out = buf[:8], buf[8:]
	} else {
		var ok bool
		if out, aiv, ok = unwrapRaw(b, in); !ok {
			return nil, false
		}
	}
	if icv == nil {
		icv = defaultAIV
	}
	if subtle.ConstantTimeCompare(aiv[:4], icv[:4]) != 1 {
		return nil, false
	}
	plen := int(binary.BigEndian.Uint32(aiv[4:]))
	if 8*(n-1) >= plen || plen > 8*n {
		return nil, false
	}
	var zeros [8]byte
	if subtle.ConstantTimeCompare(out[plen:], zeros[:len(out)-plen]) != 1 {
		return nil, false
	}
	return out[:plen], true
}
