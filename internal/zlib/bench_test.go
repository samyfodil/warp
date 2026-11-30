package zlib

import (
	"fmt"
	"strings"
	"testing"
)

func benchPage() []byte {
	var b strings.Builder
	for i := 0; b.Len() < 32<<10; i++ {
		fmt.Fprintf(&b, `<div class="card c%d"><a href="/item/%d?ref=home&amp;p=%d">Item %d</a><span data-x="%d">%s</span></div>`+"\n",
			i%7, i, i%13, i, (i*7919)%1000, strings.Repeat("lorem ipsum ", i%5))
	}
	return []byte(b.String())
}

func benchDeflate(b *testing.B, data []byte, chromium bool, level int) {
	sizeFn, newFn := DeflaterSize, NewDeflater
	if chromium {
		sizeFn, newFn = ChromiumDeflaterSize, NewChromiumDeflater
	}
	size, _ := sizeFn(level, Deflated, 31, DefMemLevel, DefaultStrategy)
	state, out := make([]byte, size), make([]byte, len(data)+1024)
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	for b.Loop() {
		d := newFn(state, level, Deflated, 31, DefMemLevel, DefaultStrategy)
		if _, _, ret := d.Deflate(data, out, Finish); ret != StreamEnd {
			b.Fatal(ret)
		}
	}
}

func BenchmarkDeflatePageChromium(b *testing.B) {
	benchDeflate(b, benchPage(), true, DefaultCompression)
}
func BenchmarkDeflatePageZlib(b *testing.B) { benchDeflate(b, benchPage(), false, DefaultCompression) }
func BenchmarkDeflateTextChromium(b *testing.B) {
	benchDeflate(b, lcgWords(), true, DefaultCompression)
}
func BenchmarkDeflateTextFast(b *testing.B) { benchDeflate(b, lcgWords(), true, BestSpeed) }

func BenchmarkInflatePage(b *testing.B) {
	data := benchPage()
	size, _ := ChromiumDeflaterSize(DefaultCompression, Deflated, 31, DefMemLevel, DefaultStrategy)
	comp := make([]byte, len(data)+1024)
	_, n, _ := NewChromiumDeflater(make([]byte, size), DefaultCompression, Deflated, 31, DefMemLevel, DefaultStrategy).Deflate(data, comp, Finish)
	comp = comp[:n]
	isize, _ := InflaterSize(31)
	state, out := make([]byte, isize), make([]byte, len(data))
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	for b.Loop() {
		in := NewInflater(state, 31)
		if _, _, ret := in.Inflate(comp, out, Finish); ret != StreamEnd {
			b.Fatal(ret)
		}
	}
}

// BenchmarkDeflateFlushed deflates a page in 2 KiB writes, each sync-flushed as node's streams do.
func BenchmarkDeflateFlushed(b *testing.B) {
	data := benchPage()
	size, _ := ChromiumDeflaterSize(DefaultCompression, Deflated, 31, DefMemLevel, DefaultStrategy)
	state, out := make([]byte, size), make([]byte, len(data)+4096)
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	for b.Loop() {
		d := NewChromiumDeflater(state, DefaultCompression, Deflated, 31, DefMemLevel, DefaultStrategy)
		o := 0
		for off := 0; off < len(data); off += 2048 {
			_, n, _ := d.Deflate(data[off:min(off+2048, len(data))], out[o:], SyncFlush)
			o += n
		}
		if _, _, ret := d.Deflate(nil, out[o:], Finish); ret != StreamEnd {
			b.Fatal(ret)
		}
	}
}
