package util_test

import (
	"testing"

	"github.com/samyfodil/warp/nodejs/internal/nodetest"
	_ "github.com/samyfodil/warp/nodejs/util"
)

// internal/mime's MIMEType and MIMEParams, as util exports them. mime.node.txt is node's output.
func TestMIMEAgainstNode(t *testing.T) { nodetest.Check(t, "testdata/mime.js", nil) }
