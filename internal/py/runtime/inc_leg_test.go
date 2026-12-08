package runtime

import (
	"os"

	"github.com/samyfodil/warp/internal/mem"
)

// ZZ_INC=1 runs the package's tests with incremental marking in every runtime
// (Options.IncrementalMarking); ZZ_INC=verify marks in 4 KB steps every 16 KB allocated from any heap
// size, with a full collection, so a mark, every few 64 KB young budgets, checks every final pause
// (verifyMarking), and the sweep poisons what it frees.
func init() {
	switch os.Getenv("ZZ_INC") {
	case "1":
		SetIncrementalForTest(true, false, 0)
	case "verify":
		SetIncrementalForTest(true, true, 4<<10)
		mem.SetMarkPacingForTest(16<<10, 0)
		mem.SetYoungBudgetForTest(64 << 10)
	}
}
