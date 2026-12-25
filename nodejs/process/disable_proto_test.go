package process_test

import (
	"testing"

	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// --disable-proto in children as node 23 applies it to each context.
func TestDisableProto(t *testing.T) {
	nodetest.Check(t, "testdata/disable_proto.js", withTMP(t))
}
