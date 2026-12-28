package unitcache

import (
	"crypto/hmac"
	"crypto/sha256"
)

// A profile record is what earlier runs learned about a unit's functions (docs/93 §3.2), kept beside
// the unit under ProfileKey of its key and sealed as units are. It is data, never code: every use of
// it is guarded, so a stale or damaged one costs time, never results.

// profileMagic starts a profile record; its last byte is the format's version.
var profileMagic = [4]byte{'w', 'p', 'r', 1}

// ProfileKey is the key of the profile record of the unit whose key is k.
func ProfileKey(k Key) Key {
	return sha256.Sum256(append([]byte("profile\x00"), k[:]...))
}

// LoadProfile is the profile record st keeps for the unit whose key is k, nil when it keeps none or
// its seal fails.
func LoadProfile(st Store, k Key) []byte {
	pk := ProfileKey(k)
	data := st.Get(pk)
	if sec := secret(st); sec != nil {
		n := len(data) - sealSize
		if n < 0 || !hmac.Equal(sealOf(sec, pk, data[:n]), data[n:]) {
			return nil
		}
		data = data[:n]
	}
	if len(data) < len(profileMagic) || [4]byte(data[:4]) != profileMagic {
		return nil
	}
	return data[4:]
}

// SaveProfile gives st rec as the profile record of the unit whose key is k.
func SaveProfile(st Store, k Key, rec []byte) {
	pk := ProfileKey(k)
	data := append(profileMagic[:len(profileMagic):len(profileMagic)], rec...)
	if sec := secret(st); sec != nil {
		data = append(data, sealOf(sec, pk, data)...)
	}
	st.Put(pk, data)
}
