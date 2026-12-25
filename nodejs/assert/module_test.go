package assert_test

import (
	"testing"

	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// assert and assert/strict: the exports and their shapes, each assertion passing and failing, the
// AssertionError each throws (message, diff, fields, the caller's frame first), throws, rejects and
// their negations with every kind of expected value, ifError, match, fail, ok's message read from
// the caller's source, AssertionError made directly, and CallTracker.
func TestAssert(t *testing.T) { nodetest.Check(t, "testdata/assert.js", nil) }

func TestMain(m *testing.M) { nodetest.Main(m) }
