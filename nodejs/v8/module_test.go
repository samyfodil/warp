package v8_test

import (
	"path/filepath"
	"testing"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/nodetest"
	_ "github.com/samyfodil/warp/nodejs/node"
)

// The serializer's bytes, errors and round trips; the heap statistics' shapes; a heap snapshot to
// a file and through a stream; queryObjects; the GC profiler; setFlagsFromString.
func TestV8(t *testing.T) {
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

// v8's JS as scripts see it: the exports' shapes, each function's checks with node's frames, the
// order options are read in, the serializers' JS methods and host objects on other receivers,
// GCProfiler, startupSnapshot outside a snapshot, and HeapSnapshotStream over a handle of the
// script's.
func TestV8Frames(t *testing.T) { nodetest.Check(t, "testdata/v8_frames.js", nil) }

// v8.setFlagsFromString's flags for the contexts, parses and Workers made after, V8's messages for
// the flags it refuses, and the gc extension it turns on: its function, the options it reads,
// collections that free what nothing holds, async ones and heap snapshots.
func TestSetFlagsFromString(t *testing.T) { nodetest.CheckProcess(t, "testdata/setflags.js", false) }
