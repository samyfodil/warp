package process_test

import (
	"testing"

	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// --trace-sync-io in children as node 23 traces each synchronous call into the system, and rm's
// failures, sync and async, as node's.
func TestTraceSyncIO(t *testing.T) {
	nodetest.Check(t, "testdata/trace_sync_io.js", withTMP(t))
}
