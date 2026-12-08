package runtime

import (
	"os"

	"github.com/samyfodil/warp/internal/mem"
)

// ZZ_GEN=1 runs the package's tests with generations in every VM's arena (WithGenerational);
// ZZ_GEN=verify adds a minor collection every 64 KB allocated, checked within verifyDue's budget, and
// the sweep poisons what it frees.
func init() {
	switch os.Getenv("ZZ_GEN") {
	case "1":
		SetGenerationalForTest(true, false)
	case "verify":
		SetGenerationalForTest(true, true)
		mem.SetYoungBudgetForTest(64 << 10)
	}
}

// boundsHold reports whether a test's bound on what machine code hands off, or on how long a stop
// takes, holds. Under ZZ_GEN=verify a minor collection every 64 KB makes most cells old, and the
// first store into an old cell after each collection hands off, for Go's store to remember the
// cell; a test that runs kernels without collecting runs out of the young budget's allocation room,
// and they decline; and a check of a collection marks the whole heap. Under ZZ_INC an incremental mark
// makes every cell it reaches old in the same way, until its sweep.
func boundsHold() bool { return !genVerifyForTest && !incForTest }
