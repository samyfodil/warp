package compiler

// The POSITIVE half of markLexInitialized's coverage: a read that follows its initializer in
// straight-line order must emit no OpCheckTDZ, since that check is a service exit and one inside a
// loop body costs the loop its hoisting. The negative half is TestZZTDZElideRuntime in internal/js/runtime,
// which asserts on behaviour across both tiers.

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/parser"
)

func tdzBC(t *testing.T, src string) string {
	t.Helper()
	ast, err := parser.Parse("t.js", src)
	if err != nil {
		t.Fatalf("parse %q: %v", src, err)
	}
	art, err := Compile(ast)
	if err != nil {
		t.Fatalf("compile %q: %v", src, err)
	}
	return bytecode.Disassemble(art)
}

func TestZZTDZElideDropsRedundantChecks(t *testing.T) {
	// The whole point: a straight-line read AFTER the initializer needs no guard.
	for _, c := range []struct{ name, src string }{
		{"loop body const", `(function(){var a=[1,2];var s=0;for(var i=0;i<2;i++){const x=a[i];s+=x}return s})()`},
		{"let then read", `(function(){let x=1;return x+1})()`},
	} {
		if d := tdzBC(t, c.src); strings.Contains(d, "CHECKTDZ") {
			t.Errorf("%s: CHECKTDZ still emitted after the initializer\n%s", c.name, d)
		}
	}
}
