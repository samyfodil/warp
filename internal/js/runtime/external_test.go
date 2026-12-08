package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
)

// Buffers whose memory lies outside the arena give it back as they die, however little the arena
// grows: a SharedArrayBuffer of 1 MB at each turn, 160 MB in all, next to no arena allocation. The
// memory held outside asks for a full collection once it has grown by 64 MB since the last one, in
// generational mode too, where a minor collection releases none of it (it takes no census of the
// old buffers).
//
// Ablate: make mem.ExternalDue report false — every buffer's store stays held.
func TestExternalMemoryCollects(t *testing.T) {
	prog, err := parser.Parse("test.js", `let n = 0; for (let i = 0; i < 160; i++) n += new SharedArrayBuffer(1 << 20).byteLength; n`)
	if err != nil {
		t.Fatal(err)
	}
	art, err := compiler.Compile(prog)
	if err != nil {
		t.Fatal(err)
	}
	for _, opts := range [][]Option{nil, {WithGenerational()}} {
		v := New(mem.New(1<<24, 1<<17), opts...)
		if err := v.LoadProgram(art); err != nil {
			t.Fatal(err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		got, err := v.Run()
		if err != nil {
			t.Fatal(err)
		}
		if got.String() != "167772160" {
			t.Fatalf("%d options: %s", len(opts), got.String())
		}
		if held := v.ExternalMemory(); held > 80<<20 {
			t.Errorf("%d options: %d MB held outside the arena after 160 MB of buffers died", len(opts), held>>20)
		}
		if counted, held := v.mem.External(), v.ExternalMemory(); counted != held {
			t.Errorf("%d options: the memory counted %d bytes held outside the arena, the VM holds %d", len(opts), counted, held)
		}
		v.Close()
	}
}
