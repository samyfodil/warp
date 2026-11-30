package os_test

import (
	"runtime"
	"testing"

	"github.com/samyfodil/warp/nodejs/internal/nodetest"
	_ "github.com/samyfodil/warp/nodejs/os"
)

// Every export's type and every function's shape and invariants (not the host's values), the
// fixed values, os.constants in full, userInfo's encodings, get/setPriority with their validation
// and ERR_SYSTEM_ERROR, and the Symbol.toPrimitive conversions.
func TestOS(t *testing.T) {
	if runtime.GOOS != "linux" && nodetest.Recording("testdata/os", ".txt") == "testdata/os.node.txt" {
		t.Skip("node's output on this OS is not recorded (os.type, os.constants)")
	}
	nodetest.Check(t, "testdata/os.js", nil)
}

// Each export's shape, Symbol.toPrimitive, the constants / EOL / devNull attributes, validation, and
// the SystemError of setPriority on a missing process.
func TestOSShapeAgainstNode(t *testing.T) { nodetest.Check(t, "testdata/shape.js", nil) }
