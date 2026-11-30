package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

func TestRunInOperator(t *testing.T) {
	cases := []struct {
		src  string
		want bool
	}{
		{`"a" in {a: 1}`, true},
		{`"b" in {a: 1}`, false},
		{`0 in [1, 2]`, true},
		{`2 in [1, 2]`, false},
		{`"length" in [1]`, true},
		{`"toString" in {}`, true}, // inherited from Object.prototype
		{`var t = false; try { "x" in 5; } catch (e) { t = e instanceof TypeError; } t`, true},
	}
	for _, tc := range cases {
		got, want := runClass(t, tc.src), value.Bool(tc.want)
		if got != want {
			t.Errorf("run(%q) = %v, want %v", tc.src, got, want)
		}
	}
}
