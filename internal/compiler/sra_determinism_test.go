package compiler

import (
	"bytes"
	"testing"

	"github.com/samyfodil/warp/internal/parser"
)

// A scalar-replaced object's fields must get their frame slots in a deterministic order, not Go map
// order, or the same source compiles to different bytecode run to run. Compile one with several fields
// repeatedly: a random order shows up as a second distinct encoding.
func TestSRASlotOrderIsDeterministic(t *testing.T) {
	const src = `(function(){ var s=0; for(var i=0;i<10;i=i+1){ var p={a:i,b:1,c:2,d:3,e:4}; s=s+p.a+p.b+p.c+p.d+p.e; } return s; })()`
	var first []byte
	for i := 0; i < 24; i++ {
		prog, err := parser.Parse("t.js", src)
		if err != nil {
			t.Fatal(err)
		}
		art, err := Compile(prog)
		if err != nil {
			t.Fatal(err)
		}
		if first == nil {
			first = art.Code
			continue
		}
		if !bytes.Equal(first, art.Code) {
			t.Fatalf("compile %d produced different bytecode from compile 0", i)
		}
	}
}
