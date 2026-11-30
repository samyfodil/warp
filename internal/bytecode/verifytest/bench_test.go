package verifytest

import (
	"io/fs"
	"strings"
	"sync"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/py/stdlib"
	"github.com/samyfodil/warp/internal/warpfile"
)

var stdlibUnits = sync.OnceValues(func() ([][]byte, int) {
	var blobs [][]byte
	instrs := 0
	fs.WalkDir(stdlib.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".py") {
			return nil
		}
		src, rerr := fs.ReadFile(stdlib.FS(), p)
		if rerr != nil {
			return nil
		}
		art, cerr := compilePy(p, string(src))
		if cerr != nil {
			return nil
		}
		data, eerr := warpfile.EncodeCode(art)
		if eerr != nil {
			return nil
		}
		for _, f := range art.Funcs {
			instrs += int(f.Length) / bytecode.InstrSize
		}
		blobs = append(blobs, data)
		return nil
	})
	return blobs, instrs
})

// BenchmarkDecodeStdlib decodes (and so verifies) every embedded stdlib module's artifact, as an
// import from a warm cache does; ns/instr is per instruction decoded.
func BenchmarkDecodeStdlib(b *testing.B) {
	blobs, instrs := stdlibUnits()
	b.ResetTimer()
	for range b.N {
		for _, data := range blobs {
			if _, err := warpfile.DecodeCode(data); err != nil {
				b.Fatal(err)
			}
		}
	}
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/float64(instrs), "ns/instr")
}

// BenchmarkVerifyStdlib is Verify alone over the same artifacts.
func BenchmarkVerifyStdlib(b *testing.B) {
	blobs, instrs := stdlibUnits()
	arts := make([]*bytecode.Artifact, len(blobs))
	for i, data := range blobs {
		art, err := warpfile.DecodeCode(data)
		if err != nil {
			b.Fatal(err)
		}
		arts[i] = art
	}
	b.ResetTimer()
	for range b.N {
		for _, art := range arts {
			if err := bytecode.Verify(art); err != nil {
				b.Fatal(err)
			}
		}
	}
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/float64(instrs), "ns/instr")
}
