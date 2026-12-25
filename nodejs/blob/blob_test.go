package blob_test

import (
	"testing"

	"github.com/samyfodil/warp/nodejs/internal/nodetest"
	_ "github.com/samyfodil/warp/nodejs/node"
)

// Blob and File as node has them: parts, slicing, reading, streams, object URLs, inspection and
// structuredClone.
func TestBlob(t *testing.T) { nodetest.Check(t, "testdata/blob.js", nil) }

// The microtasks a read takes, per entry of the blob, as node's reader pulls them.
//
// Ablate: start hops at 1 in arrayBuffer (every count with entries drops).
func TestReadTicks(t *testing.T) { nodetest.Check(t, "testdata/ticks.js", nil) }
