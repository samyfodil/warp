//go:build amd64 || arm64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// TestJSCoreStringLength checks that the builtins that build one string out of parts raise a
// RangeError when the answer would pass the longest string, as the machine code sizes it before it
// writes anything: the parts together are past it, none alone is. Each case has a VM of its own: the
// strings a case leaves are collected when the heap controller's timing says, and nothing collects and
// retries the next case's allocation.
func TestJSCoreStringLength(t *testing.T) {
	for _, c := range []struct{ name, src string }{
		{"anchor", `'x'.anchor('"'.repeat(9e7))`},
		{"fontcolor", `'x'.fontcolor('"'.repeat(9e7))`},
		{"bold", `'x'.repeat(2**29 - 30).bold()`},
		{"raw", `String.raw({raw: Array(7).fill('x'.repeat(8e7))})`},
		{"raw with substitutions", `String.raw({raw: ['a', 'b', 'c']}, 'x'.repeat(2**28), 'y'.repeat(2**28))`},
		{"normalize", `'é'.repeat(2**27 + 2**26).normalize('NFD')`},
	} {
		vm := New(mem.New(1<<30, 1<<18))
		if err := vm.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		v, err := vm.EvalScript(`(function () { try { ` + c.src + `; return 'no error' } catch (e) { return e.name + ': ' + e.message } })()`)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got := vm.toString(v); got != "RangeError: Invalid string length" {
			t.Errorf("%s: %s", c.name, got)
		}
		vm.Close()
	}
}
