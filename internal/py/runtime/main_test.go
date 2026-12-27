package runtime

import (
	"os"
	"testing"
)

// TestMain runs the package's tests with hot functions on the baseline tier (docs/75), the default.
// ZZ_PYNATIVE=1 links each function at its first run, so one suite checks the tier against the
// interpreter; ZZ_PYNATIVE=0 runs the interpreter alone. ZZ_PYSHAPES=0 runs them with hidden classes off (they are on by default).
// ZZ_PYFREECHECK=1 keeps what deaths frees out of the free list and checks nothing names it.
func TestMain(m *testing.M) {
	registered()
	if os.Getenv("ZZ_PYNATIVE") == "1" {
		// Every function links at its first run and every island is entered, so the tests run the
		// most machine code.
		SetNativeThresholdForTest(0)
		SetMinIslandForTest(1)
	}
	if os.Getenv("ZZ_PYNATIVE") == "0" {
		SetNoNativeForTest(true)
	}
	if os.Getenv("ZZ_PYSHAPES") == "0" {
		SetNoShapesForTest(true)
	}
	if os.Getenv("ZZ_PYFREECHECK") == "1" {
		zzFreeQuarantine = true
	}
	os.Exit(m.Run())
}
