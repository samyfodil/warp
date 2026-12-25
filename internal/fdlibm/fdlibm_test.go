package fdlibm

import (
	"bufio"
	"compress/gzip"
	"math"
	"os"
	"strconv"
	"strings"
	"testing"
)

type eagerM = M[uint64, bool, int]

var unary = map[string]func(eagerM, uint64) uint64{
	"log": eagerM.Log, "log1p": eagerM.Log1p, "log2": eagerM.Log2, "log10": eagerM.Log10,
	"exp": eagerM.Exp, "expm1": eagerM.Expm1, "cbrt": eagerM.Cbrt, "asin": eagerM.Asin, "acos": eagerM.Acos,
	"atan": eagerM.Atan, "acosh": eagerM.Acosh, "asinh": eagerM.Asinh, "atanh": eagerM.Atanh,
	"cosh": eagerM.Cosh, "sinh": eagerM.Sinh, "tanh": eagerM.Tanh, "tan": eagerM.Tan, "sin": eagerM.Sin, "cos": eagerM.Cos,
}

var binary2 = map[string]func(eagerM, uint64, uint64) uint64{"atan2": eagerM.Atan2}

// TestV8Reference wants the bits V8 answers (node 24 on x86-64, testdata/v8ref.txt.gz), a NaN for
// a NaN of any bits.
func TestV8Reference(t *testing.T) {
	fh, err := os.Open("testdata/v8ref.txt.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer fh.Close()
	z, err := gzip.NewReader(fh)
	if err != nil {
		t.Fatal(err)
	}
	word := func(s string) uint64 {
		u, err := strconv.ParseUint(s, 16, 64)
		if err != nil {
			t.Fatal(err)
		}
		return u
	}
	seen, bad := map[string]int{}, map[string]int{}
	sc := bufio.NewScanner(z)
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		var got, want uint64
		if fn, ok := unary[f[0]]; ok {
			got, want = fn(eagerM{O: &Eager{}}, word(f[1])), word(f[2])
		} else if fn, ok := binary2[f[0]]; ok {
			got, want = fn(eagerM{O: &Eager{}}, word(f[1]), word(f[2])), word(f[3])
		} else {
			continue
		}
		seen[f[0]]++
		if got != want && !(math.IsNaN(math.Float64frombits(got)) && math.IsNaN(math.Float64frombits(want))) {
			if bad[f[0]]++; bad[f[0]] <= 3 {
				t.Errorf("%s: got %016x, V8 %016x", sc.Text(), got, want)
			}
		}
	}
	for _, names := range []map[string]bool{keys(unary), keys(binary2)} {
		for name := range names {
			if seen[name] == 0 {
				t.Errorf("%s: no reference values", name)
			}
		}
	}
	for name, n := range bad {
		t.Errorf("%s: %d of %d differ", name, n, seen[name])
	}
}

// TestV8Pow wants of Pow, fused and not, the bits V8 answers (node 24 on x86-64 with fused
// multiply-add and without: testdata/powref.txt.gz holds x, y and the two answers), and of the
// Go version the same.
func TestV8Pow(t *testing.T) {
	fh, err := os.Open("testdata/powref.txt.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer fh.Close()
	z, err := gzip.NewReader(fh)
	if err != nil {
		t.Fatal(err)
	}
	same := func(a, b uint64) bool {
		return a == b || math.IsNaN(math.Float64frombits(a)) && math.IsNaN(math.Float64frombits(b))
	}
	n, bad := 0, 0
	sc := bufio.NewScanner(z)
	for sc.Scan() {
		var w [4]uint64
		for i, s := range strings.Fields(sc.Text()) {
			if w[i], err = strconv.ParseUint(s, 16, 64); err != nil {
				t.Fatal(err)
			}
		}
		n++
		for i, unfused := range []bool{false, true} {
			want := w[2+i]
			got := eagerM{O: &Eager{}, Unfused: unfused}.JSPow(w[0], w[1])
			goGot := math.Float64bits(jsPowGo(math.Float64frombits(w[0]), math.Float64frombits(w[1]), unfused))
			if !same(got, want) || !same(goGot, want) {
				if bad++; bad <= 5 {
					t.Errorf("%s unfused %v: got %016x, Go %016x", sc.Text(), unfused, got, goGot)
				}
			}
		}
	}
	if n < 3000 || bad > 0 {
		t.Errorf("%d of %d differ", bad, n)
	}
}

// TestV8LegacyPow wants of LegacyPow, and of its Go version, the bits V8's own pow answers (node
// 23.11.1 on x86-64: testdata/legacypowref.txt.gz holds x, y and the answer, legacypowref.js makes
// it). A build that fuses products (node's on macOS arm64) answers one of its points an ulp apart.
func TestV8LegacyPow(t *testing.T) {
	fh, err := os.Open("testdata/legacypowref.txt.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer fh.Close()
	z, err := gzip.NewReader(fh)
	if err != nil {
		t.Fatal(err)
	}
	same := func(a, b uint64) bool {
		return a == b || math.IsNaN(math.Float64frombits(a)) && math.IsNaN(math.Float64frombits(b))
	}
	n, bad := 0, 0
	sc := bufio.NewScanner(z)
	for sc.Scan() {
		var w [3]uint64
		for i, s := range strings.Fields(sc.Text()) {
			if w[i], err = strconv.ParseUint(s, 16, 64); err != nil {
				t.Fatal(err)
			}
		}
		n++
		got := eagerM{O: &Eager{}}.LegacyPow(w[0], w[1])
		goGot := math.Float64bits(LegacyPow(math.Float64frombits(w[0]), math.Float64frombits(w[1])))
		if !same(got, w[2]) || !same(goGot, w[2]) {
			if bad++; bad <= 5 {
				t.Errorf("%s: got %016x, Go %016x", sc.Text(), got, goGot)
			}
		}
	}
	if n < 5000 || bad > 0 {
		t.Errorf("%d of %d differ", bad, n)
	}
}

func keys[F any](m map[string]F) map[string]bool {
	r := map[string]bool{}
	for k := range m {
		r[k] = true
	}
	return r
}
