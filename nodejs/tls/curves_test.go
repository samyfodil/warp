package tls

import (
	"crypto/tls"
	"slices"
	"testing"
)

// TestServerCurves: a server picks the groups OpenSSL's would from those a client offers, whatever
// the order Go's client offers them in.
func TestServerCurves(t *testing.T) {
	go1275 := []tls.CurveID{tls.X25519MLKEM768, tls.SecP256r1MLKEM768, tls.CurveP384, tls.CurveP521, tls.X25519, tls.CurveP256}
	for _, c := range []struct {
		name          string
		pref, offered []tls.CurveID
		want          []tls.CurveID
	}{
		{"default", defaultCurves, go1275, []tls.CurveID{tls.X25519MLKEM768, tls.X25519}},
		{"no hybrid", defaultCurves, []tls.CurveID{tls.CurveP384, tls.CurveP256}, []tls.CurveID{tls.CurveP256}},
		{"hybrid only", defaultCurves, []tls.CurveID{tls.X25519MLKEM768}, []tls.CurveID{tls.X25519MLKEM768}},
		{"own list", []tls.CurveID{tls.CurveP521, tls.CurveP256}, go1275, []tls.CurveID{tls.CurveP521}},
		{"none in common", []tls.CurveID{tls.CurveP384}, []tls.CurveID{tls.X25519}, []tls.CurveID{tls.CurveP384}},
	} {
		if got := serverCurves(c.pref, c.offered); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
