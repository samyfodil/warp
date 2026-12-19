package util_test

import (
	"testing"

	_ "github.com/samyfodil/warp/nodejs/buffer"
	"github.com/samyfodil/warp/nodejs/internal/nodetest"
	_ "github.com/samyfodil/warp/nodejs/util"
)

// util.inspect over primitives, strings, arrays, objects, circular references, classes, functions,
// accessors, errors, dates, regexps, maps, sets, weak collections, iterators, promises, typed arrays,
// buffers, boxed primitives, proxies, arguments and custom inspectors; its options; util.format's
// specifiers. inspect.node.txt is node's output.
func TestInspectAgainstNode(t *testing.T) { nodetest.Check(t, "testdata/inspect.js", nil) }

// util.types: the exports' shape and each predicate over the values with the internal slot it asks
// about, look-alikes, proxies, other realms' values and primitives.
func TestTypesAgainstNode(t *testing.T) { nodetest.Check(t, "testdata/types.js", nil) }

// util.parseEnv over node's .env parser.
func TestParseEnvAgainstNode(t *testing.T) { nodetest.Check(t, "testdata/parseenv.js", nil) }

// sys, util's old name, and its deprecation.
func TestSysAgainstNode(t *testing.T) { nodetest.Check(t, "testdata/sys.js", nil) }
