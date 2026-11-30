package process_test

import (
	"testing"

	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// process.env against node: the env proxy template's handlers, its prototype and constructor.
func TestEnvAgainstNode(t *testing.T) { nodetest.Check(t, "testdata/env.js", nil) }
