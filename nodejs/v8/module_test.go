package v8_test

import (
	"path/filepath"
	"runtime"
	"testing"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/nodetest"
	_ "github.com/samyfodil/warp/nodejs/node"
)

// The serializer's bytes, errors and round trips; the heap statistics' shapes; a heap snapshot to
// a file and through a stream; queryObjects; the GC profiler; setFlagsFromString.
func TestV8(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the recording is node's output on linux (file modes, errnos)")
	}
	nodetest.Check(t, "testdata/v8.js", func(vm *js.Runtime) error {
		dir, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			return err
		}
		return vm.Set("TMP", dir)
	})
}

// V8's serializer through v8.Serializer and v8.Deserializer: each kind of value's bytes and what
// they read back as, the clone errors, transfers and the delegate's raw reads and writes.
func TestSerdes(t *testing.T) { nodetest.Check(t, "testdata/serdes.js", nil) }
