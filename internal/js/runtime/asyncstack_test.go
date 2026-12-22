package runtime

import (
	"os"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// TestAsyncFrames: an error made while a job runs has, after its stack's frames, the async frames V8
// adds: each async function or async generator awaiting the job's promise, and the next, and a
// Promise.all, allSettled or any element's combinator, as far as each promise has one reaction. The
// want is node's output (node testdata/async_frames.js), paths left out.
//
// Ablate: make currentJob return 0 (every async frame goes); drop the jobInNative drain's job
// (native fails); drop asyncStep's ReactAggElement case (all, inAll and sites fail), its element
// function cases (allSettled and any fail), its resolving function case (race and thenable fail);
// end the walk at a ReactAsyncGen (forAwait fails); take the frame's ip as the resume's (every async
// line moves); leave the compiler's await unmarked (its column is the operand's) and for-await's
// (forAwait's column is the iterable's).
func TestAsyncFrames(t *testing.T) { checkNodeFixture(t, "async_frames") }

// TestAsyncModuleFrames: the async frames of a trace taken under a module's top-level await end at the
// module's frame, though the module's evaluation is what an import() awaits, as V8's do. The want is
// node 26's output for the same graph.
//
// Ablate: have asyncModule return false (each trace goes on to the entry's arrow).
func TestAsyncModuleFrames(t *testing.T) {
	const entry = `(async () => { await import('a'); })()`
	files := map[string]string{"a": `const lines = [];
async function f() { await null; return new Error('x').stack; }
lines.push(await f());
await null;
lines.push(new Error('top').stack);
globalThis.__out = lines.map((s) => s.split('\n').slice(1).map((l) => l.trim()).join(' | ')).join('\n');`}
	const want = "at f (a:2:41) | at async a:3:12\nat a:5:12"
	for _, tier := range moduleTiers {
		if got := runModuleGraphOut(t, entry, files, tier.opts...); got != want {
			t.Errorf("%s: got\n%s\nwant\n%s", tier.name, got, want)
		}
	}
}

// checkNodeFixture runs testdata/name.js on both tiers, with GC stress and without, and checks the
// lines it leaves in its global out against node's (testdata/name_node.txt). opts are added to each
// VM's.
func checkNodeFixture(t *testing.T, name string, opts ...Option) {
	checkNodeFixtureStress(t, name, []bool{false, true}, opts...)
}

// checkNodeFixtureStress is checkNodeFixture with each GC stress setting in stresses.
func checkNodeFixtureStress(t *testing.T, name string, stresses []bool, opts ...Option) {
	checkFixture(t, name, name+"_node.txt", stresses, opts...)
}

// checkFixture is checkNodeFixtureStress against the lines in testdata/want.
func checkFixture(t *testing.T, name, wantFile string, stresses []bool, opts ...Option) {
	src, err := os.ReadFile("testdata/" + name + ".js")
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("testdata/" + wantFile)
	if err != nil {
		t.Fatal(err)
	}
	p := compileProgram(t, string(src))
	w := strings.TrimSuffix(string(want), "\n")
	for _, tier := range []struct {
		name string
		opts []Option
	}{{"bytecode", nil}, {"native", []Option{WithNative()}}} {
		for _, stress := range stresses {
			v := New(mem.New(1<<24, 1<<18), append(tier.opts[:len(tier.opts):len(tier.opts)], opts...)...)
			if err := v.LoadProgram(p); err != nil {
				t.Fatal(err)
			}
			if err := v.InstallBuiltins(); err != nil {
				t.Fatal(err)
			}
			v.mem.SetGCStress(stress)
			if _, err := v.Run(); err != nil {
				t.Fatalf("%s: %v", tier.name, err)
			}
			got, err := v.EvalScript(`out.join("\n")`)
			if err != nil {
				t.Fatalf("%s: %v", tier.name, err)
			}
			s, err := v.toStringErr(got)
			if err != nil {
				t.Fatal(err)
			}
			if d := lineDiff(w, s); d != "" {
				t.Errorf("%s (gc stress %v):%s", tier.name, stress, d)
			}
		}
	}
}
