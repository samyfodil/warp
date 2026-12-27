//go:build arm64

package baseline

import (
	"encoding/binary"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/parser"
)

// TestIntrBranchesReachTheStub: a function whose code runs past a CBNZ's 1 MiB reach of its interrupt
// stub links, every back edge's interrupt branch going to the stub or to a jump to it within reach.
func TestIntrBranchesReachTheStub(t *testing.T) {
	src := "(function () { let x = 0;" + strings.Repeat("for (let i = 0; i < 1; i++) { x = x + i * 3 - 1; }", 12000) + "return x; })"
	prog, err := parser.Parse("big.js", src)
	if err != nil {
		t.Fatal(err)
	}
	art, err := compiler.Compile(prog)
	if err != nil {
		t.Fatal(err)
	}
	var k Linker
	fi := len(art.Funcs) - 1
	for i := range art.Funcs {
		if art.Funcs[i].Length > art.Funcs[fi].Length {
			fi = i
		}
	}
	l, err := k.Link(art, fi, fi)
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Code) < 2<<20 {
		t.Fatalf("code %d bytes, not past twice the reach", len(l.Code))
	}
	if len(k.tramps) == 0 {
		t.Fatal("no jump to the interrupt stub placed")
	}
	stub := int(l.IntrStub)
	for _, b := range k.intrs {
		w := binary.LittleEndian.Uint32(l.Code[b.at:])
		to := b.at + int(int32(w<<8)>>13)*4 // CBNZ imm19
		if to != stub {
			j := binary.LittleEndian.Uint32(l.Code[to:])
			if j>>26 != 0x05 || to+int(int32(j<<6)>>6)*4 != stub {
				t.Fatalf("interrupt branch at %d goes to %d, neither the stub at %d nor a jump to it", b.at, to, stub)
			}
		}
	}
}
