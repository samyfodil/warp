package runtime

import (
	"strconv"
	"testing"

	"github.com/samyfodil/warp/internal/kbuild"
	_ "github.com/samyfodil/warp/internal/kbuild/defs"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// TestKernelDefsOnInterpreter runs the generated kernels' definitions on the tier2 kernel
// interpreter (kbuild.Run) against a real arena: each answer is the Go builtin's, or a decline.
func TestKernelDefsOnInterpreter(t *testing.T) {
	for _, c := range []struct {
		name, kernel, src string
		recv              string // the global holding the receiver, "" for undefined
		declines          int
	}{
		{"map get", "MapGet", `var a = {}, s = Symbol("s"), rope = "x".repeat(30) + "y".repeat(30);
			var m = new Map([[1, "one"], [-0, "zero"], [NaN, "nan"], ["key", "k"], ["héllo", "h"], [a, "obj"], [s, "sym"], [true, "t"], [null, "n"], [undefined, "u"], [2.5, "f"]]);
			var probes = [1, 0, -0, NaN, 0 / 0, "key", "ke" + "y", "héllo", a, {}, s, true, false, null, undefined, 2.5, 3, "nope", rope, 10n];
			var answers = probes.map(k => m.get(k));`, "m", 0},
		{"isArray", "ArrayIsArray", `var probes = [[], {}, "a", 1, null, undefined, new Uint8Array(1), Object.create(Array.prototype), function () {}, new Proxy([], {})];
			var answers = probes.map(x => Array.isArray(x));`, "", 1}, // the proxy
	} {
		t.Run(c.name, func(t *testing.T) {
			v := New(mem.New(1<<24, 1<<18))
			if err := v.LoadProgram(compileProgram(t, c.src)); err != nil {
				t.Fatal(err)
			}
			if err := v.InstallBuiltins(); err != nil {
				t.Fatal(err)
			}
			if _, err := v.Run(); err != nil {
				t.Fatal(err)
			}
			global := func(name string) value.Value {
				x, err := v.getMember(v.globalObj, name)
				if err != nil {
					t.Fatal(err)
				}
				return x
			}
			recv := value.Value{Kind: value.KindUndefined}
			if c.recv != "" {
				recv = global(c.recv)
			}
			probes, answers := global("probes"), global("answers")
			n, err := v.getMember(probes.Ref(), "length")
			if err != nil {
				t.Fatal(err)
			}
			declines := 0
			for i := range int(n.Number()) {
				k := strconv.Itoa(i)
				p, err := v.getMember(probes.Ref(), k)
				if err != nil {
					t.Fatal(err)
				}
				want, err := v.getMember(answers.Ref(), k)
				if err != nil {
					t.Fatal(err)
				}
				got, declined, err := kbuild.Run(c.kernel, v.mem.Bytes(), []value.Value{recv, {Kind: value.KindUndefined}, p}, 1)
				if err != nil {
					t.Fatalf("probe %d: %v", i, err)
				}
				if declined {
					declines++
					continue
				}
				if got != want {
					t.Errorf("probe %d (%s): kernel %v, builtin %v", i, v.ToString(p), got, want)
				}
			}
			// A Number of an int32 is a Smi in lowered code: the same answer.
			for i := range int(n.Number()) {
				p, err := v.getMember(probes.Ref(), strconv.Itoa(i))
				if err != nil {
					t.Fatal(err)
				}
				if !p.IsNumber() || p.Number() != float64(int32(p.Number())) {
					continue
				}
				want, err := v.getMember(answers.Ref(), strconv.Itoa(i))
				if err != nil {
					t.Fatal(err)
				}
				smi := value.Value{Kind: value.KindSmi, Payload: uint64(int64(int32(p.Number())))}
				got, declined, err := kbuild.Run(c.kernel, v.mem.Bytes(), []value.Value{recv, {Kind: value.KindUndefined}, smi}, 1)
				if err != nil || declined || got != want {
					t.Errorf("probe %d as a Smi: kernel %v declined %v err %v, builtin %v", i, got, declined, err, want)
				}
			}
			if declines != c.declines {
				t.Errorf("%d declines, want %d", declines, c.declines)
			}
		})
	}
}
