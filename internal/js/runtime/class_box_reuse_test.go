package runtime

import (
	"fmt"
	"strings"
	"testing"
)

// A class with instance private methods or accessors boxes each one's value in a temp of the
// enclosing function, and drops those temps with the rest of its key region. Code after the class
// then reuses the registers, so they must stop being boxed bindings: a parameter an inlined call
// binds there was otherwise read with GETBOX, giving undefined. Ablation: drop the loop over boxed
// in compileClass's cleanup and every case gives "22".
func TestClassPrivateMethodBoxesAreDropped(t *testing.T) {
	classes := []string{
		`class A { #m() { return 1; } }`,
		`class A { #x = 1; #m() { return this.#x; } get v() { return this.#m(); } }`,
		`class A { get #a() { return 1; } set #a(v) {} }`,
	}
	for _, class := range classes {
		for k := 0; k < 4; k++ {
			var fill strings.Builder
			for i := range k {
				fmt.Fprintf(&fill, "let f%d = %d; ", i, i)
			}
			src := `(function () { ` + class + ` ` + fill.String() +
				`const g = n => n === 'a' ? 1 : 2; let s = ''; for (const x of [0, 1]) s += g('a'); return s; })()`
			if got := runString(t, src); got != "11" {
				t.Errorf("%s with %d locals after it: %q, want \"11\"", class, k, got)
			}
		}
	}
}
