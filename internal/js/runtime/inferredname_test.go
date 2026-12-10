package runtime

import (
	"os"
	"strings"
	"testing"
)

// TestInferredNamesScript: in a classic script, an unnamed function's frame shows the name V8's
// FuncNameInferrer gave it, as the parse that compiled it saw the code. A top-level arrow with a
// block body is preparsed there: an assignment in it does not name a function the script's own parse
// has yet to name (leftover), as it does in a CommonJS module (nodejs/node's TestInferredNames). Each
// case's want is node's output (node -e).
//
// Ablate: return at once from fniArrowBody (leftover fails); return "" from Inferred.Of (every case
// fails); return "" from module.unitName (units fails); make it take every unit for one V8 compiles
// on its own (frames fails).
func TestInferredNamesScript(t *testing.T) {
	for _, c := range []string{"inferred_units", "inferred_frames", "inferred_arrows", "inferred_leftover"} {
		t.Run(c, func(t *testing.T) {
			src, err := os.ReadFile("testdata/" + c + ".js")
			if err != nil {
				t.Fatal(err)
			}
			want, err := os.ReadFile("testdata/" + c + "_node.txt")
			if err != nil {
				t.Fatal(err)
			}
			p := compileProgram(t, string(src))
			w := strings.TrimSuffix(string(want), "\n")
			if d := lineDiff(w, runStrProgram(t, p, false)); d != "" {
				t.Errorf("bytecode:%s", d)
			}
			if d := lineDiff(w, runStrProgram(t, p, false, WithNative())); d != "" {
				t.Errorf("native:%s", d)
			}
		})
	}
}
