package runtime

import "testing"

// TestReprAddress: a default repr prints id(v) as CPython's %p does: 0x and lower-case digits, and on
// Windows, as the C runtime CPython builds with writes it, 16 upper-case digits.
//
// Ablate: format with %#x on Windows too, and its reprs are false there.
func TestReprAddress(t *testing.T) {
	out, _ := runOptsProgram(t, "address.py", `
import sys
p = "0x%016X" if sys.platform == "win32" else "%#x"
o = object()
def f(): pass
print(repr(o) == "<object object at " + p % id(o) + ">", repr(f) == "<function f at " + p % id(f) + ">")
`, Options{}, nil)
	if out != "True True\n" {
		t.Errorf("got %q", out)
	}
}
