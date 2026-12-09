package tls

import (
	"crypto/tls"
	"slices"
	"strings"
)

// cipher is a TLS 1.2 (or earlier) suite Go's TLS has: OpenSSL's name for it, and the attributes
// OpenSSL's cipher strings select by.
type cipher struct {
	name   string // OpenSSL's ("ECDHE-RSA-AES128-GCM-SHA256")
	id     uint16
	kx, au string // key exchange (ECDHE, RSA) and authentication (RSA, ECDSA)
	enc    string // AESGCM, CHACHA20, AES
	bits   int
	mac    string // AEAD, SHA1, SHA256
}

var ciphers = []cipher{
	{"ECDHE-ECDSA-AES256-GCM-SHA384", tls.TLS_ECDHE_ECDSA_WITH_AES_256_GCM_SHA384, "ECDHE", "ECDSA", "AESGCM", 256, "AEAD"},
	{"ECDHE-RSA-AES256-GCM-SHA384", tls.TLS_ECDHE_RSA_WITH_AES_256_GCM_SHA384, "ECDHE", "RSA", "AESGCM", 256, "AEAD"},
	{"ECDHE-ECDSA-CHACHA20-POLY1305", tls.TLS_ECDHE_ECDSA_WITH_CHACHA20_POLY1305_SHA256, "ECDHE", "ECDSA", "CHACHA20", 256, "AEAD"},
	{"ECDHE-RSA-CHACHA20-POLY1305", tls.TLS_ECDHE_RSA_WITH_CHACHA20_POLY1305_SHA256, "ECDHE", "RSA", "CHACHA20", 256, "AEAD"},
	{"ECDHE-ECDSA-AES128-GCM-SHA256", tls.TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256, "ECDHE", "ECDSA", "AESGCM", 128, "AEAD"},
	{"ECDHE-RSA-AES128-GCM-SHA256", tls.TLS_ECDHE_RSA_WITH_AES_128_GCM_SHA256, "ECDHE", "RSA", "AESGCM", 128, "AEAD"},
	{"ECDHE-ECDSA-AES128-SHA256", tls.TLS_ECDHE_ECDSA_WITH_AES_128_CBC_SHA256, "ECDHE", "ECDSA", "AES", 128, "SHA256"},
	{"ECDHE-RSA-AES128-SHA256", tls.TLS_ECDHE_RSA_WITH_AES_128_CBC_SHA256, "ECDHE", "RSA", "AES", 128, "SHA256"},
	{"ECDHE-ECDSA-AES256-SHA", tls.TLS_ECDHE_ECDSA_WITH_AES_256_CBC_SHA, "ECDHE", "ECDSA", "AES", 256, "SHA1"},
	{"ECDHE-RSA-AES256-SHA", tls.TLS_ECDHE_RSA_WITH_AES_256_CBC_SHA, "ECDHE", "RSA", "AES", 256, "SHA1"},
	{"ECDHE-ECDSA-AES128-SHA", tls.TLS_ECDHE_ECDSA_WITH_AES_128_CBC_SHA, "ECDHE", "ECDSA", "AES", 128, "SHA1"},
	{"ECDHE-RSA-AES128-SHA", tls.TLS_ECDHE_RSA_WITH_AES_128_CBC_SHA, "ECDHE", "RSA", "AES", 128, "SHA1"},
	{"AES256-GCM-SHA384", tls.TLS_RSA_WITH_AES_256_GCM_SHA384, "RSA", "RSA", "AESGCM", 256, "AEAD"},
	{"AES128-GCM-SHA256", tls.TLS_RSA_WITH_AES_128_GCM_SHA256, "RSA", "RSA", "AESGCM", 128, "AEAD"},
	{"AES128-SHA256", tls.TLS_RSA_WITH_AES_128_CBC_SHA256, "RSA", "RSA", "AES", 128, "SHA256"},
	{"AES256-SHA", tls.TLS_RSA_WITH_AES_256_CBC_SHA, "RSA", "RSA", "AES", 256, "SHA1"},
	{"AES128-SHA", tls.TLS_RSA_WITH_AES_128_CBC_SHA, "RSA", "RSA", "AES", 128, "SHA1"},
}

// tls13Ciphers are TLS 1.3's suites by OpenSSL's (and the RFC's) name. Go always offers all three.
var tls13Ciphers = map[string]uint16{
	"TLS_AES_128_GCM_SHA256":       tls.TLS_AES_128_GCM_SHA256,
	"TLS_AES_256_GCM_SHA384":       tls.TLS_AES_256_GCM_SHA384,
	"TLS_CHACHA20_POLY1305_SHA256": tls.TLS_CHACHA20_POLY1305_SHA256,
}

// cipherName is OpenSSL's name for suite id.
func cipherName(id uint16) string {
	for _, c := range ciphers {
		if c.id == id {
			return c.name
		}
	}
	for n, i := range tls13Ciphers {
		if i == id {
			return n
		}
	}
	return tls.CipherSuiteName(id)
}

// matches reports whether c is in OpenSSL's cipher class word (one part of a "+"-joined term).
func (c cipher) matches(word string) bool {
	switch word {
	case c.name, "ALL", "DEFAULT", "HIGH":
		return true
	case "kECDHE", "kEECDH", "ECDHE", "EECDH":
		return c.kx == "ECDHE"
	case "kRSA", "RSA":
		return c.kx == "RSA"
	case "aRSA":
		return c.au == "RSA"
	case "aECDSA", "ECDSA":
		return c.au == "ECDSA"
	case "AESGCM":
		return c.enc == "AESGCM"
	case "AES":
		return c.enc == "AES" || c.enc == "AESGCM"
	case "AES128":
		return (c.enc == "AES" || c.enc == "AESGCM") && c.bits == 128
	case "AES256":
		return (c.enc == "AES" || c.enc == "AESGCM") && c.bits == 256
	case "CHACHA20":
		return c.enc == "CHACHA20"
	case "SHA1", "SHA":
		return c.mac == "SHA1"
	case "SHA256":
		return c.mac == "SHA256" || c.mac == "AEAD" && strings.HasSuffix(c.name, "SHA256")
	case "SHA384":
		return strings.HasSuffix(c.name, "SHA384")
	case "TLSv1.2":
		return c.mac == "AEAD" || c.mac == "SHA256" || strings.HasSuffix(c.name, "SHA384")
	case "TLSv1", "TLSv1.0", "SSLv3":
		return c.mac == "SHA1"
	}
	return false
}

// parseCipherList is OpenSSL's cipher string over the suites Go has: names and classes, joined by
// ':' (or ',' and ' '), "+"-joined for an intersection, '!' removing for good, '-' removing, '+'
// moving to the end. Suites Go lacks (DHE, PSK, SRP, CAMELLIA, ...) select nothing. ok is false
// when nothing is left.
func parseCipherList(list string) ([]uint16, bool) {
	var order []cipher
	banned := map[uint16]bool{}
	has := func(id uint16) int {
		for i, c := range order {
			if c.id == id {
				return i
			}
		}
		return -1
	}
	for _, term := range strings.FieldsFunc(list, func(r rune) bool { return r == ':' || r == ',' || r == ' ' }) {
		op := byte(0)
		if term[0] == '!' || term[0] == '-' || term[0] == '+' {
			op, term = term[0], term[1:]
		}
		if term == "" || strings.HasPrefix(term, "@") || strings.HasPrefix(term, "TLS_") {
			continue // @STRENGTH, @SECLEVEL; TLS 1.3 suites are setCipherSuites'
		}
		words := strings.Split(term, "+")
		for _, c := range ciphers {
			in := true
			for _, w := range words {
				if !c.matches(w) {
					in = false
					break
				}
			}
			if !in {
				continue
			}
			switch op {
			case '!':
				banned[c.id] = true
				if i := has(c.id); i >= 0 {
					order = append(order[:i], order[i+1:]...)
				}
			case '-':
				if i := has(c.id); i >= 0 {
					order = append(order[:i], order[i+1:]...)
				}
			case '+':
				if i := has(c.id); i >= 0 {
					order = append(append(order[:i], order[i+1:]...), c)
				}
			default:
				if !banned[c.id] && has(c.id) < 0 {
					order = append(order, c)
				}
			}
		}
	}
	ids := make([]uint16, len(order))
	for i, c := range order {
		ids[i] = c.id
	}
	return ids, len(ids) > 0
}

// hasTLS13Suite reports whether a TLS 1.3 suite list names one Go has.
func hasTLS13Suite(list string) bool {
	for _, n := range strings.Split(list, ":") {
		if _, ok := tls13Ciphers[n]; ok {
			return true
		}
	}
	return false
}

// curve is OpenSSL's name (or NIST's) for a group Go has.
var curves = map[string]tls.CurveID{
	"X25519": tls.X25519, "x25519": tls.X25519,
	"prime256v1": tls.CurveP256, "P-256": tls.CurveP256, "secp256r1": tls.CurveP256,
	"secp384r1": tls.CurveP384, "P-384": tls.CurveP384,
	"secp521r1": tls.CurveP521, "P-521": tls.CurveP521,
	"X25519MLKEM768": tls.X25519MLKEM768,
}

// defaultCurves is OpenSSL's default groups, which ecdhCurve "auto" leaves in place, in its order,
// over the groups Go has.
var defaultCurves = []tls.CurveID{tls.X25519MLKEM768, tls.X25519, tls.CurveP256, tls.CurveP384, tls.CurveP521}

// serverCurves narrows a server's groups pref to the ones OpenSSL's would pick from those the client
// offers: the first of pref for TLS 1.3 alone and the first of the elliptic curves, which TLS 1.2 has
// too. Go's server picks by its own order, which CurvePreferences only enables groups in and which
// since 1.27.5 puts P-384 and P-521 ahead of X25519 and P-256. With none in common, pref stays and
// the handshake fails as it would.
func serverCurves(pref, offered []tls.CurveID) []tls.CurveID {
	var tls13, ec tls.CurveID
	for _, c := range pref {
		if !slices.Contains(offered, c) {
			continue
		}
		switch c {
		case tls.X25519, tls.CurveP256, tls.CurveP384, tls.CurveP521:
			if ec == 0 {
				ec = c
			}
		default:
			if tls13 == 0 {
				tls13 = c
			}
		}
	}
	var out []tls.CurveID
	for _, c := range [...]tls.CurveID{tls13, ec} {
		if c != 0 {
			out = append(out, c)
		}
	}
	if out == nil {
		return pref
	}
	return out
}

// sslCiphers is getSSLCiphers: the suites by OpenSSL's names, TLS 1.3's first.
func sslCiphers() []string {
	names := []string{"TLS_AES_256_GCM_SHA384", "TLS_CHACHA20_POLY1305_SHA256", "TLS_AES_128_GCM_SHA256"}
	for _, c := range ciphers {
		names = append(names, c.name)
	}
	return names
}
