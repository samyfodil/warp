package compiler

import (
	"os"
	"testing"

	"github.com/samyfodil/warp/internal/ast"
	"github.com/samyfodil/warp/internal/parser"
)

// benchFiles are four of node's lib modules, real code of the kind a server loads, each wrapped as a
// CommonJS module is: lib/internal/util/inspect.js, lib/internal/errors.js,
// lib/internal/modules/cjs/loader.js and lib/net.js, which warp's (Go) no longer carry.
var benchFiles = []string{
	"testdata/inspect.js",
	"testdata/errors.js",
	"testdata/loader.js",
	"testdata/net.js",
}

func benchSources(b *testing.B) (srcs []string, bytes int) {
	for _, f := range benchFiles {
		src, err := os.ReadFile(f)
		if err != nil {
			b.Fatal(err)
		}
		srcs = append(srcs, "(function (exports, require, module, process, internalBinding, primordials) {"+string(src)+"\n})")
		bytes += len(src)
	}
	return srcs, bytes
}

// BenchmarkParse parses benchFiles: MB/s of source.
func BenchmarkParse(b *testing.B) {
	srcs, n := benchSources(b)
	b.SetBytes(int64(n))
	b.ReportAllocs()
	for range b.N {
		for i, src := range srcs {
			if _, err := parser.Parse(benchFiles[i], src); err != nil {
				b.Fatal(err)
			}
		}
	}
}

// BenchmarkCompile compiles benchFiles from fresh parses, which are not timed: MB/s of source.
func BenchmarkCompile(b *testing.B) {
	srcs, n := benchSources(b)
	b.SetBytes(int64(n))
	b.ReportAllocs()
	progs := make([]*ast.Program, len(srcs))
	for range b.N {
		b.StopTimer()
		for i, src := range srcs {
			p, err := parser.Parse(benchFiles[i], src)
			if err != nil {
				b.Fatal(err)
			}
			progs[i] = p
		}
		b.StartTimer()
		for _, p := range progs {
			if _, err := Compile(p); err != nil {
				b.Fatal(err)
			}
		}
	}
}
