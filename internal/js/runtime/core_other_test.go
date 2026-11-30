//go:build (!amd64 && !arm64) || coreoracle

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// repeatFill's doubling copies, cut into repeatBlock pieces, must still tile the pattern exactly.
func TestRepeatFill(t *testing.T) {
	v := New(mem.New(1<<22, 1<<16))
	defer v.Close()
	for _, w := range []int{1, 2, 3, 7, 4096, repeatBlock - 1, repeatBlock, repeatBlock + 1} {
		for _, n := range []int{w, w + 1, 2 * w, 2*w + 1, 3 * w, 5*w + 3, 3*repeatBlock + 17} {
			dst := make([]byte, n)
			for i := 0; i < w; i++ {
				dst[i] = byte(i*7 + 1)
			}
			if err := v.repeatFill(dst, w); err != nil {
				t.Fatal(err)
			}
			for i, b := range dst {
				if want := byte(i%w*7 + 1); b != want {
					t.Fatalf("w=%d n=%d: dst[%d] = %d, want %d", w, n, i, b, want)
				}
			}
		}
	}
}
