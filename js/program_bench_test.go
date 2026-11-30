package js

import (
	"strconv"
	"strings"
	"testing"
)

var (
	benchSink    int
	benchVersion string
)

// benchSource is a program of n small functions, so its marshaled size scales with n.
func benchSource(n int) string {
	const fn = "function fN(a, b) { var s = 0; for (var i = 0; i < a; i = i + 1) { s = s + b[i % 4] * N; } return { s: s, n: [a, b, N].length, t: `v${s}xN`, c: (x) => x + s }; }\n"
	var sb strings.Builder
	for i := range n {
		sb.WriteString(strings.ReplaceAll(fn, "N", strconv.Itoa(i)))
	}
	sb.WriteString("class K { #p = 1; get p() { return this.#p } m(x) { return x ? this.p : f0(1, [1, 2, 3, 4]) } }\n")
	return sb.String()
}

var benchSizes = []struct {
	name string
	n    int
}{{"tiny", 0}, {"large", 400}}

func BenchmarkBytecodeVersion(b *testing.B) {
	b.ReportAllocs()
	for range b.N {
		benchVersion = BytecodeVersion()
	}
}

func BenchmarkMarshal(b *testing.B) {
	for _, sz := range benchSizes {
		b.Run(sz.name, func(b *testing.B) {
			p, err := Compile("bench.js", benchSource(sz.n))
			if err != nil {
				b.Fatal(err)
			}
			blob, err := p.Marshal()
			if err != nil {
				b.Fatal(err)
			}
			b.SetBytes(int64(len(blob)))
			b.ReportAllocs()
			b.ResetTimer()
			n := 0
			for range b.N {
				out, err := p.Marshal()
				if err != nil {
					b.Fatal(err)
				}
				n += len(out)
			}
			benchSink = n
		})
	}
}

func BenchmarkLoadProgram(b *testing.B) {
	for _, sz := range benchSizes {
		b.Run(sz.name, func(b *testing.B) {
			p, err := Compile("bench.js", benchSource(sz.n))
			if err != nil {
				b.Fatal(err)
			}
			blob, err := p.Marshal()
			if err != nil {
				b.Fatal(err)
			}
			b.SetBytes(int64(len(blob)))
			b.ReportAllocs()
			b.ResetTimer()
			n := 0
			for range b.N {
				q, err := LoadProgram(blob)
				if err != nil {
					b.Fatal(err)
				}
				n += len(q.name)
			}
			benchSink = n
		})
	}
}
