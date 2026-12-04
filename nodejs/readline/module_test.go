package readline_test

import (
	"testing"

	"github.com/samyfodil/warp/nodejs/internal/nodetest"
	_ "github.com/samyfodil/warp/nodejs/readline"
)

// Interface over plain streams: lines across splits and \r\n, async iteration, question (callback
// and readline/promises, with abort), pause / resume / close, and the cursor escapes.
func TestInterface(t *testing.T) { nodetest.Check(t, "testdata/interface.js", nil) }

// The cursor helpers and readline/promises' Readline: argument checks, null streams, callbacks, the
// escapes written, the pending list, autoCommit, commit and rollback.
func TestHelpersPaths(t *testing.T) { nodetest.Check(t, "testdata/helpers_paths.js", nil) }
