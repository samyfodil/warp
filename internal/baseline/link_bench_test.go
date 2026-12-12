//go:build arm64 || amd64

package baseline

import (
	"os"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/parser"
)

// linkBenchFiles are four of node's lib modules, real code of the kind a server loads (net.js:
// node's lib/net.js, kept as compiler testdata since warp's net is Go).
var linkBenchFiles = []string{
	"../../nodejs/internal/builtin/lib/internal/util/inspect.js",
	"../../nodejs/internal/builtin/lib/internal/errors.js",
	"../../nodejs/internal/builtin/lib/internal/modules/cjs/loader.js",
	"../compiler/testdata/net.js",
}

// BenchmarkLink links every function of linkBenchFiles, each wrapped as a CommonJS module is, with
// one Linker as a VM does: ns per instruction, and allocations per link of all of them.
func BenchmarkLink(b *testing.B) {
	var arts []*bytecode.Artifact
	instrs := 0
	for _, f := range linkBenchFiles {
		src, err := os.ReadFile(f)
		if err != nil {
			b.Skip(err)
		}
		prog, err := parser.Parse(f, "(function (exports, require, module, process, internalBinding, primordials) {"+string(src)+"\n})")
		if err != nil {
			b.Fatal(err)
		}
		art, err := compiler.Compile(prog)
		if err != nil {
			b.Fatal(err)
		}
		arts = append(arts, art)
		for _, fn := range art.Funcs {
			instrs += int(fn.Length) / bytecode.InstrSize
		}
	}
	var k Linker
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		for _, art := range arts {
			for fi := range art.Funcs {
				if _, err := k.Link(art, fi, fi); err != nil {
					b.Fatal(err)
				}
			}
		}
	}
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/float64(instrs), "ns/instr")
}
