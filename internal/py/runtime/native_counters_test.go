package runtime

import (
	"encoding/binary"
	"fmt"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/load"
	"github.com/samyfodil/warp/internal/py/compiler"
)

// loopWords is the instructions of function name's first loop, the one a range() over the builtin
// runs: from its header to the jump back to it.
func loopWords(t *testing.T, src, name string) int {
	art, err := compiler.Compile(src, "t.py")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range art.Funcs {
		if f.Name != name {
			continue
		}
		code := art.Code[f.Entry : f.Entry+f.Length]
		for i := 0; i+8 <= len(code); i += 8 {
			if w := binary.LittleEndian.Uint64(code[i:]); bytecode.WordOp(w) == bytecode.OpJump && bytecode.WordTarget(w) <= i/8 {
				return i/8 - bytecode.WordTarget(w) + 1
			}
		}
	}
	t.Fatalf("no loop in %s", name)
	return 0
}

// Dispatched counts the instructions exec's loop ran: a loop run by the interpreter alone costs it
// several per iteration, and one in machine code almost none, whatever the entries into the code.
func TestStatsDispatched(t *testing.T) {
	if !load.Supported {
		t.Skip("no baseline tier on this platform")
	}
	defer SetNoNativeForTest(false)()
	const n = 4000
	// The second loop has an instruction quickOps cannot finish in every iteration: it stops there
	// and exec's switch runs the instruction, which only one of them may count.
	const quick = `
def run(n):
    acc = 0
    for i in range(n):
        acc = acc + i
        acc = acc - 1
        acc = acc + 3
        acc = acc - 2
        acc = acc + 1
    return acc

print(run(%d))
`
	const stops = `
def run(n):
    acc = 0
    for i in range(n):
        acc = acc + i
        acc = acc - 1
        acc = acc + i * 3
        acc = acc - 2
        acc = acc + 1
    return acc

print(run(%d))
`
	for name, src := range map[string]string{"quick": quick, "stops": stops} {
		want, interp := runNativeTier(t, fmt.Sprintf(src, n), false)
		_, interp0 := runNativeTier(t, fmt.Sprintf(src, 0), false)
		words := loopWords(t, fmt.Sprintf(src, 0), "run")
		if got := interp.Dispatched - interp0.Dispatched; got != n*words || interp.DispatchedNative != 0 {
			t.Fatalf("%s: the interpreter dispatched %d instructions (%d in functions with code) for %d iterations of %d", name, got, interp.DispatchedNative, n, words)
		}
		got, native := runNativeTier(t, fmt.Sprintf(src, n), true)
		if got != want {
			t.Fatalf("%s: native:\n%s\ninterpreter:\n%s", name, got, want)
		}
		if name == "quick" && (native.Dispatched > interp.Dispatched/2 || native.Entries < native.NativeRuns) {
			t.Fatalf("with code: %d dispatched against %d, %d entries for %d runs", native.Dispatched, interp.Dispatched, native.Entries, native.NativeRuns)
		}
	}
}
