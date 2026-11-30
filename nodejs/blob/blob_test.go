package blob_test

import (
	"testing"

	"github.com/samyfodil/warp/nodejs/internal/nodetest"
	_ "github.com/samyfodil/warp/nodejs/node"
)

// Blob and File as node has them: parts, slicing, reading, streams, object URLs, inspection and
// structuredClone.
func TestBlob(t *testing.T) { nodetest.Check(t, "testdata/blob.js", nil) }
