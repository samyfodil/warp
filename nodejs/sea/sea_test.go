package sea_test

import (
	"testing"

	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// node:sea in a process that is no single-executable application: isSea false, the getters'
// argument errors and ERR_NOT_IN_SINGLE_EXECUTABLE_APPLICATION, with node's frames.
func TestSea(t *testing.T) { nodetest.Check(t, "testdata/sea.js", nil) }
