package path

import (
	"math/rand"
	"testing"

	"github.com/samyfodil/warp/js"
)

func TestAppendNormalizedASCIIMatchesPosixNormalize(t *testing.T) {
	alphabet := []byte("//..a")
	rng := rand.New(rand.NewSource(1))
	for range 20000 {
		p := make([]byte, 1+rng.Intn(14))
		for i := range p {
			p[i] = alphabet[rng.Intn(len(alphabet))]
		}
		want := string(posixNormalize(append([]byte(nil), p...)))
		if got := string(appendNormalizedASCII(nil, p)); got != want {
			t.Fatalf("normalize(%q) = %q, want %q", p, got, want)
		}
	}
}

func TestPosixJoinASCIIOneAllocation(t *testing.T) {
	r, err := js.New()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	a, _ := r.ToValue("/srv/app/.next")
	b, _ := r.ToValue("../server/./pages")
	args := []js.Value{a, b}
	got, ok := posixJoinASCII(args)
	if !ok || got != "/srv/app/server/pages" {
		t.Fatalf("join = %q, %v", got, ok)
	}
	if n := testing.AllocsPerRun(100, func() { posixJoinASCII(args) }); n > 1 {
		t.Fatalf("posixJoinASCII allocated %v times, want at most 1", n)
	}
}
