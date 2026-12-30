package js

import (
	"os"
	"strconv"

	jsruntime "github.com/samyfodil/warp/internal/js/runtime"
)

// ZZ_TIER2=<compiler> runs the package's tests with the second tier (docs/74) forced on every runtime,
// a function compiling once its calls and back edges reach ZZ_TIER2_CALLS (default 2), or recording
// from there to ZZ_TIER2_HOT and compiling then; ZZ_TIER2_DEOPT=<n> forces each nth guard to
// deoptimize.
func init() {
	if n, err := strconv.ParseUint(os.Getenv("ZZ_TIER2_DEOPT"), 10, 32); err == nil {
		jsruntime.SetTier2DeoptStressForTest(uint32(n))
	}
	if name := os.Getenv("ZZ_TIER2"); name != "" {
		calls := uint32(2)
		if n, err := strconv.Atoi(os.Getenv("ZZ_TIER2_CALLS")); err == nil {
			calls = uint32(n)
		}
		jsruntime.SetTier2ForTest(name, calls)
		if n, err := strconv.ParseUint(os.Getenv("ZZ_TIER2_HOT"), 10, 32); err == nil {
			jsruntime.SetTier2HotForTest(uint32(n))
		}
	}
}
