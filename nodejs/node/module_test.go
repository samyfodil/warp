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

// Constructors lib defines with class syntax are real classes, Go-made or not: how util.inspect
// prints them, calling them without new, their descriptors, instances and inheritance chain.
func TestClassShape(t *testing.T) { nodetest.Check(t, "testdata/classes.js", nil) }

// The classes' constructors call nothing a patch of Function.prototype.apply or call reaches but
// what node's do.
func TestClassesPatched(t *testing.T) { nodetest.Check(t, "testdata/classes_patched.js", nil) }
