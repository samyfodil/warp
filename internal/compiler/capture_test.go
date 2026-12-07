package compiler

import (
	"testing"

	"github.com/samyfodil/warp/internal/parser"
)

// TestCaptureIndexCountsFunctions checks the count the compiler reserves its function table by
// against the functions it compiles: a function, an arrow and an object method once each, and a
// class's constructor and methods once whether the class is declared or an expression.
func TestCaptureIndexCountsFunctions(t *testing.T) {
	const src = `function f() { return () => 1 }
class A { constructor() {} m() {} get g() { return 1 } static s() {} }
var B = class extends A { n() {} }
var o = { m() {}, get x() { return 1 } }`
	prog, err := parser.Parse("test.js", src)
	if err != nil {
		t.Fatal(err)
	}
	counted := int(newCaptureIndex(prog).funcs)
	art, err := Compile(prog)
	if err != nil {
		t.Fatal(err)
	}
	if made := len(art.Funcs) - 1; counted != made {
		t.Fatalf("counted %d functions, the compiler made %d besides <main>", counted, made)
	}
}
