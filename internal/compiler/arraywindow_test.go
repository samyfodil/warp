package compiler

import (
	"strconv"
	"strings"
	"testing"
)

// TestLongArrayLiteralFrame checks that an array literal longer than maxArrayWindow does not size its
// function's frame by its length.
func TestLongArrayLiteralFrame(t *testing.T) {
	elems := make([]string, 20000)
	for i := range elems {
		elems[i] = strconv.Itoa(i)
	}
	art := compileSrc(t, "function f() { return ["+strings.Join(elems, ",")+"]; }")
	for _, fn := range art.Funcs {
		if fn.Name == "f" {
			if fn.NumRegs > maxArrayWindow {
				t.Fatalf("f has %d registers, want at most %d", fn.NumRegs, maxArrayWindow)
			}
			return
		}
	}
	t.Fatal("no function f")
}
