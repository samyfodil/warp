package zlib

import (
	"bytes"
	"testing"
)

// TestDeflateDirtyBuffer: a deflater made in a buffer a previous stream left dirty writes the bytes one
// made in a zeroed buffer writes, for both hashings, at every level, flushed in small writes and in one.
//
// Ablate: drop lmInit's hash clear; the stale heads change the matches.
func TestDeflateDirtyBuffer(t *testing.T) {
	data := benchPage()
	run := func(chromium bool, level, chunk int, dirty byte) []byte {
		sizeFn, newFn := DeflaterSize, NewDeflater
		if chromium {
			sizeFn, newFn = ChromiumDeflaterSize, NewChromiumDeflater
		}
		size, _ := sizeFn(level, Deflated, 31, DefMemLevel, DefaultStrategy)
		buf := bytes.Repeat([]byte{dirty}, size)
		if dirty != 0 {
			// A finished stream's leftovers, as the pool hands them back: the page one byte on, so stale hash
			// heads and chains name strings this stream has too.
			d := newFn(buf, 9, Deflated, 31, DefMemLevel, Filtered)
			d.Deflate(append([]byte("x"), data...), make([]byte, 1<<20), Finish)
		}
		d := newFn(buf, level, Deflated, 31, DefMemLevel, DefaultStrategy)
		out, o := make([]byte, len(data)+4096), 0
		for off := 0; off < len(data); off += chunk {
			_, n, _ := d.Deflate(data[off:min(off+chunk, len(data))], out[o:], SyncFlush)
			o += n
		}
		_, n, ret := d.Deflate(nil, out[o:], Finish)
		if ret != StreamEnd {
			t.Fatalf("finish: %d", ret)
		}
		return out[:o+n]
	}
	for _, chromium := range []bool{false, true} {
		for level := 1; level <= 9; level++ {
			for _, chunk := range []int{701, 1 << 20} {
				want := run(chromium, level, chunk, 0)
				for _, dirty := range []byte{0xA5, 0xFF} {
					if got := run(chromium, level, chunk, dirty); !bytes.Equal(got, want) {
						t.Errorf("chromium=%v level %d chunk %d dirty %#x: %d bytes differ from the zeroed buffer's %d", chromium, level, chunk, dirty, len(got), len(want))
					}
				}
			}
		}
	}
}
