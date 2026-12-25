package md

import (
	"encoding/hex"
	"encoding/json"
	"hash"
	"os"
	"testing"
)

// TestVectors checks each digest against node's (testdata/vectors.gen.js), the message written
// whole, in uneven pieces, and through a clone taken partway that the original then outruns.
func TestVectors(t *testing.T) {
	raw, err := os.ReadFile("testdata/vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var vectors map[string][][2]any
	if err := json.Unmarshal(raw, &vectors); err != nil {
		t.Fatal(err)
	}
	news := map[string]func() hash.Hash{"md4": NewMD4, "ripemd160": NewRIPEMD160, "sm3": NewSM3, "mdc2": NewMDC2,
		"whirlpool": NewWhirlpool, "md5-sha1": NewMD5SHA1, "blake2b512": NewBLAKE2b512, "blake2s256": NewBLAKE2s256}
	if len(vectors) != len(news) {
		t.Fatalf("%d digests in vectors.json, %d here", len(vectors), len(news))
	}
	for alg, cases := range vectors {
		newHash := news[alg]
		for _, c := range cases {
			n, want := int(c[0].(float64)), c[1].(string)
			m := make([]byte, n)
			for i := range m {
				m[i] = byte(31*i + 7)
			}
			h := newHash()
			h.Write(m)
			if got := hex.EncodeToString(h.Sum(nil)); got != want {
				t.Errorf("%s(%d bytes) = %s, want %s", alg, n, got, want)
			}
			if got := hex.EncodeToString(h.Sum(nil)); got != want {
				t.Errorf("%s(%d bytes) second Sum = %s", alg, n, got)
			}
			h.Reset()
			var mid hash.Hash
			for i, step := 0, 1; i < n; step = step*2 + 1 {
				j := min(i+step, n)
				h.Write(m[i:j])
				if mid == nil && j >= n/2 {
					c, err := h.(hash.Cloner).Clone()
					if err != nil {
						t.Fatal(err)
					}
					mid = c
					mid.Write(m[j:])
				}
				i = j
			}
			if got := hex.EncodeToString(h.Sum(nil)); got != want {
				t.Errorf("%s(%d bytes) in pieces = %s", alg, n, got)
			}
			if mid != nil {
				h.Write([]byte("more"))
				if got := hex.EncodeToString(mid.Sum(nil)); got != want {
					t.Errorf("%s(%d bytes) through a clone = %s", alg, n, got)
				}
			}
			if h.Size() != len(want)/2 {
				t.Errorf("%s Size() = %d", alg, h.Size())
			}
		}
	}
}
