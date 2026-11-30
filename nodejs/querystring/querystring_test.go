package querystring_test

import (
	"testing"

	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// parse and stringify over every kind of input node's tests use, separators, maxKeys, custom codecs,
// escape / unescape / unescapeBuffer, replaced module methods, and the module's shape.
func TestQuerystringAgainstNode(t *testing.T) { nodetest.Check(t, "testdata/qs.js", nil) }
