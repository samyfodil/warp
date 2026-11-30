package runtime

import (
	goruntime "runtime"
	"strings"
	"testing"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/py/compiler"
)

// TestStrReadsInPlace pins that s[i], s[a:b] and len(s) of a long str cost what they read, not
// the string's length: none decodes or copies the whole string, ASCII or not.
func TestStrReadsInPlace(t *testing.T) {
	art, err := compiler.Compile("pass", "t.py")
	if err != nil {
		t.Fatal(err)
	}
	r, err := New(art, Options{MaxStack: 1 << 20, Host: hostos.Real()})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Run(); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{strings.Repeat("abcdefgh", 1<<17), strings.Repeat("aé€😀", 1<<16)} {
		s, err := r.newStr(text)
		if err != nil {
			t.Fatal(err)
		}
		r.hold(s)
		read := func(i int) {
			if _, err := r.getItem(s, Int(int64(i))); err != nil {
				t.Fatal(err)
			}
			if _, err := r.getSlice(s, Int(int64(i)), Int(int64(i+8)), None); err != nil {
				t.Fatal(err)
			}
			if _, err := r.length(s); err != nil {
				t.Fatal(err)
			}
		}
		read(0)
		var before, after goruntime.MemStats
		goruntime.ReadMemStats(&before)
		const n = 1000
		for i := range n {
			read(i * 97)
		}
		goruntime.ReadMemStats(&after)
		if per := (after.TotalAlloc - before.TotalAlloc) / n; per > 1024 {
			t.Errorf("%d-byte str: %d bytes allocated a read", len(text), per)
		}
	}
}
