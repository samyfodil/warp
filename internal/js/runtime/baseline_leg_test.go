//go:build arm64 || amd64

package runtime

import (
	"os"
	"strconv"
)

// ZZ_TIER=baseline runs the package's tests with every function the native tier calls on baseline
// code (docs/67), as it runs the test262 leg; ZZ_JIT_THRESHOLD sets when WithJIT finds code hot.
// ZZ_TIER2=<compiler> forces the second tier on every VM with baseline code, a function compiling
// once its calls and back edges reach ZZ_TIER2_CALLS (default 2), or running its recording body from
// there to ZZ_TIER2_HOT and compiling then. ZZ_TIER2_DEOPT=<n> forces each nth guard tier-2 code runs
// to deoptimize.
func init() {
	if n, err := strconv.ParseUint(os.Getenv("ZZ_TIER2_DEOPT"), 10, 32); err == nil {
		SetTier2DeoptStressForTest(uint32(n))
	}
	if name := os.Getenv("ZZ_TIER2"); name != "" {
		calls := uint32(2)
		if n, err := strconv.Atoi(os.Getenv("ZZ_TIER2_CALLS")); err == nil {
			calls = uint32(n)
		}
		SetTier2ForTest(name, calls)
		if n, err := strconv.ParseUint(os.Getenv("ZZ_TIER2_HOT"), 10, 32); err == nil {
			SetTier2HotForTest(uint32(n))
		}
	}
	if os.Getenv("ZZ_TIER") == "baseline" {
		SetBaselineForTest(true)
	}
	if n, err := strconv.Atoi(os.Getenv("ZZ_JIT_THRESHOLD")); err == nil {
		SetJITThresholdForTest(uint32(n))
	}
}
