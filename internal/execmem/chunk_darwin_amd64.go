package execmem

import "errors"

// NearPlacement reports whether SetNear can place chunks: not where there are none.
const NearPlacement = false

// newChunk refuses on Intel macOS, which has no per-thread MAP_JIT switch: every function maps its
// own pages.
func newChunk(size int) (*chunk, error) {
	return nil, errors.New("execmem: no shared code pages on darwin/amd64")
}

func (c *chunk) release() {}

func (c *chunk) write(off int, code []byte) {}
