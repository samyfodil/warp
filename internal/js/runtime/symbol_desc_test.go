package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

const symDescRopeSrc = `function mk(i) { return Symbol("description-prefix-that-is-long-enough-" + i + "-suffix-padding-text-" + i); }
function mf(i) { return Symbol.for("registry-prefix-that-is-long-enough-" + i + "-and-some-more-text-" + i); }
const s = mk(7);
const f = mf(8);
let junk = [];
for (let i = 0; i < 20000; i++) { junk.push({ k: "x" + i + "yyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyy" + i }); if (junk.length > 50) junk = []; }
s.description + "|" + f.description + "|" + String(s);`

const symDescRopeWant = "description-prefix-that-is-long-enough-7-suffix-padding-text-7|registry-prefix-that-is-long-enough-8-and-some-more-text-8|Symbol(description-prefix-that-is-long-enough-7-suffix-padding-text-7)"

func TestSymbolDescriptionRopeSurvivesGC(t *testing.T) {
	p := compileProgram(t, symDescRopeSrc)
	for _, stress := range []bool{false, true} {
		m := mem.New(1<<23, 1<<16)
		m.SetGCStress(stress)
		v := New(m)
		if err := v.LoadProgram(p); err != nil {
			t.Fatal(err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		r, err := v.Run()
		got := ""
		if err != nil {
			got = "THROW: " + err.Error()
		} else {
			got = v.ToString(value.Value(r))
		}
		if got != symDescRopeWant {
			t.Errorf("stress %v:\n got %q\nwant %q", stress, got, symDescRopeWant)
		}
	}
}
