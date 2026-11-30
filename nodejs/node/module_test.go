package node_test

import (
	"testing"

	"github.com/samyfodil/warp/nodejs/internal/nodetest"
	_ "github.com/samyfodil/warp/nodejs/node"
)

// V8's stack trace API under node: prepareStackTrace, CallSites, captureStackTrace.
func TestStackTrace(t *testing.T) { nodetest.Check(t, "testdata/stacktrace.js", nil) }

func TestReplacedErrorGlobals(t *testing.T) { nodetest.Check(t, "testdata/replaced_errors.js", nil) }

func TestV17Errors(t *testing.T) { nodetest.Check(t, "testdata/v17_errors.js", nil) }

func TestV17JSONStrings(t *testing.T) { nodetest.Check(t, "testdata/v17_json_strings.js", nil) }

func TestV17EventLoop(t *testing.T) { nodetest.Check(t, "testdata/v17_eventloop.js", nil) }
