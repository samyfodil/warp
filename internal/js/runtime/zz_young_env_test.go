package runtime

import (
	"os"
	"strconv"

	"github.com/samyfodil/warp/internal/mem"
)

// ZZ_YOUNG_KB=<n> sets mem's young budget (allocation between young-paced collections) for a whole
// test binary run, so a gap map or a hot profile can be timed at another budget. Test-only.
func init() {
	if v := os.Getenv("ZZ_YOUNG_KB"); v != "" {
		if kb, err := strconv.Atoi(v); err == nil && kb > 0 {
			mem.SetYoungBudgetForTest(uintptr(kb) << 10)
		}
	}
}
