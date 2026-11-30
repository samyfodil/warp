package compiler_test

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/py/compiler"
)

func TestUnreachableTailIsCleared(t *testing.T) {
	art, err := compiler.Compile("def f(o):\n    if o:\n        return 1\n    else:\n        return 2\n", "t.py")
	if err != nil {
		t.Fatal(err)
	}
	_, body, ok := strings.Cut(bytecode.Disassemble(art), "func f/")
	if !ok {
		t.Fatal("no f")
	}
	lines := strings.Split(strings.TrimSpace(body), "\n")
	if last := lines[len(lines)-2]; !strings.Contains(last, "NOP") {
		t.Errorf("implicit return value after both arms returned was kept:\n%s", body)
	}
}
