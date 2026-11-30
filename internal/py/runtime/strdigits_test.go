package runtime

import (
	"bytes"
	"strconv"
	"strings"
	"testing"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/py/compiler"
)

// TestStrDigitsRefusedCheaply pins the cost side of the int/str conversion limit, which
// testdata/strdigits.py cannot see: like CPython, a conversion past sys.get_int_max_str_digits() is
// refused before the quadratic work it guards against, from the int's size or the literal's digit
// count, so refusing a huge one takes no time at all.
func TestStrDigitsRefusedCheaply(t *testing.T) {
	src := `import time
huge = 1 << 20_000_000
text = "1" * 500_000
for name, f in [("str", lambda: str(huge)), ("int", lambda: int(text)), ("int_base7", lambda: int(text, 7))]:
    t = time.perf_counter()
    try:
        f()
    except ValueError:
        print(name, time.perf_counter() - t)
`
	art, err := compiler.Compile(src, "strdigits.py")
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	r, err := New(art, Options{Out: &out, Host: hostos.Real()})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Run(); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 3 {
		t.Fatalf("want three refusals, got:\n%s", out.String())
	}
	for _, l := range lines {
		name, secs, _ := strings.Cut(l, " ")
		s, err := strconv.ParseFloat(secs, 64)
		if err != nil {
			t.Fatalf("%q: %v", l, err)
		}
		if s > 0.5 {
			t.Errorf("refusing %s took %.2fs: the limit is checked after the conversion", name, s)
		}
		t.Logf("%-10s %.4fs", name, s)
	}
}
