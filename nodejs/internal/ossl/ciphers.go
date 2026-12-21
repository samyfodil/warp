package ossl

import (
	"slices"
	"strings"
	"sync"
)

// Cipher is an EVP_CIPHER of OpenSSL 3.0: what its object table and EVP_get_cipherbyname have of
// it, and which of its providers' implementations runs it.
type Cipher struct {
	NID    int
	SN, LN string
	// Mode is EVP_CIPHER_get_mode's, as node's getCipherInfo names it.
	Mode string
	// Alg is the block or stream cipher, and Kind the provider implementation over it.
	Alg, Kind string
	// Block, IV and Key are the cipher's block size and default IV and key lengths.
	Block, IV, Key int
	// VarKey is a key length set to any.
	VarKey bool
	// Legacy is a cipher only the legacy provider implements.
	Legacy bool
	// Names are those getCiphers lists it by, and the object table's. Aliases are the other names
	// the providers' name map has for it (OIDs among them), LegacyAliases those the legacy
	// provider's adds.
	Names, Aliases, LegacyAliases []string
}

// AEAD is an authenticated mode node's CipherBase handles as one: GCM, CCM, OCB and
// ChaCha20-Poly1305.
func (c *Cipher) AEAD() bool {
	return c.Mode == "gcm" || c.Mode == "ccm" || c.Mode == "ocb" || c.Kind == "chacha20-poly1305"
}

type cipherIndex struct {
	objNames, aliases, legacyAliases map[string]*Cipher
	byNID                            map[int]*Cipher
}

var ciphers = sync.OnceValue(func() *cipherIndex {
	x := &cipherIndex{
		objNames: map[string]*Cipher{}, aliases: map[string]*Cipher{}, legacyAliases: map[string]*Cipher{},
		byNID: map[int]*Cipher{},
	}
	for i := range cipherTable {
		c := &cipherTable[i]
		x.byNID[c.NID] = c
		for _, n := range append([]string{c.SN, c.LN}, c.Names...) {
			x.objNames[strings.ToLower(n)] = c
		}
		for _, n := range c.Aliases {
			x.aliases[strings.ToLower(n)] = c
		}
		for _, n := range c.LegacyAliases {
			x.legacyAliases[strings.ToLower(n)] = c
		}
	}
	return x
})

// CipherByName is EVP_get_cipherbyname, with the legacy provider loaded or not: a name of the
// object table, case aside, or else one the providers' name map has.
func CipherByName(name string, legacy bool) *Cipher {
	x := ciphers()
	key := strings.ToLower(name)
	if c := x.objNames[key]; c != nil {
		return c
	}
	if c := x.aliases[key]; c != nil {
		return c
	}
	if legacy {
		return x.legacyAliases[key]
	}
	return nil
}

// CipherByNID is EVP_get_cipherbynid: the cipher of nid's short name, raising OBJ's "unknown
// nid" on q for a NID the object table does not have.
func CipherByNID(q *Queue, nid int, legacy bool) *Cipher {
	sn, ok := ShortName(q, nid)
	if !ok {
		return nil
	}
	return CipherByName(sn, legacy)
}

// CipherNames are getCiphers' names: those of the ciphers a provider implements, sorted.
func CipherNames(legacy bool) []string {
	var names []string
	for i := range cipherTable {
		if c := &cipherTable[i]; legacy || !c.Legacy {
			names = append(names, c.Names...)
		}
	}
	slices.Sort(names)
	return names
}

// Fetchable is whether EVP_CIPHER_fetch finds an implementation of c.
func (c *Cipher) Fetchable(legacy bool) bool { return legacy || !c.Legacy }
