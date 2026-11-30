package punycode_test

import (
	"testing"

	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// RFC 3492's samples both ways, domains and email addresses, the IDNA separators, errors and which
// label's wins, the ucs2 helpers, odd inputs, and the module's shape.
func TestPunycodeAgainstNode(t *testing.T) { nodetest.Check(t, "testdata/punycode.js", nil) }
