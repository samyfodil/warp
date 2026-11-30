package runtime

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// r4Case is one JS snippet whose final expression must stringify to `want`. `want` of the form
// "throws:RangeError" asserts the snippet throws that error type instead.
type r4Case struct{ name, src, want string }

func runR4(t *testing.T, cases []r4Case) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src, want := tc.src, tc.want
			// A "throws:" case reports the error's constructor name rather than escaping: the Go-side error
			// text does not carry the JS error type.
			if strings.HasPrefix(want, "throws:") {
				want = strings.TrimPrefix(want, "throws:")
				src = "(function(){ try { " + src + "\n return \"NO-THROW\" } catch (e) { return e.constructor.name } })();"
			}
			m := mem.New(1<<24, 1<<19)
			v := loadVM(t, m, src)
			if err := v.InstallBuiltins(); err != nil {
				t.Fatalf("InstallBuiltins: %v", err)
			}
			got, err := v.Run()
			if err != nil {
				t.Fatalf("run: %v", err)
			}
			if s := v.toString(got); s != want {
				t.Fatalf("got %q, want %q", s, want)
			}
		})
	}
}
