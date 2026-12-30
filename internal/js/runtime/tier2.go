package runtime

// The second tier's hotness thresholds (docs/74 §2.1), in calls, each weighted by the function's size
// (one per sixteen instructions), plus loop back edges: a function gets warm, and its sites record
// feedback, at tier2Warm; it is queued for its tier-2 compile at tier2Hot.
var tier2Warm, tier2Hot uint32 = 500, 5000

// SetTier2ThresholdsForTest sets tier2Warm and tier2Hot, returning the func that restores them.
func SetTier2ThresholdsForTest(warm, hot uint32) (restore func()) {
	oldWarm, oldHot := tier2Warm, tier2Hot
	tier2Warm, tier2Hot = warm, hot
	return func() { tier2Warm, tier2Hot = oldWarm, oldHot }
}

// tier2Forced is SetTier2ForTest's compiler and threshold, and the package's tests' hot threshold
// past it (0: the same), for warm functions that record before they compile.
var tier2Forced struct {
	name       string
	calls, hot uint32
}

// SetTier2ForTest has every VM made from now on that runs baseline code run the second tier with
// the compiler registered as name (baseline.RegisterTier2), a function compiling on the JS thread
// once its calls and back edges reach calls (1: at its first call). It returns the func that
// restores the previous setting; "" turns the knob off.
func SetTier2ForTest(name string, calls uint32) (restore func()) {
	old := tier2Forced
	tier2Forced.name, tier2Forced.calls, tier2Forced.hot = name, calls, 0
	return func() { tier2Forced = old }
}

// SetTier2HotForTest has SetTier2ForTest's functions run their recording bodies (docs/74 §2.2) from
// its calls to hot, then compile; 0 compiles at calls with no recording body. It returns the func
// that restores the previous setting.
func SetTier2HotForTest(hot uint32) (restore func()) {
	old := tier2Forced.hot
	tier2Forced.hot = hot
	return func() { tier2Forced.hot = old }
}

// tier2Stress is SetTier2DeoptStressForTest's n.
var tier2Stress uint32

// SetTier2DeoptStressForTest has the tier-2 code of every VM made from now on force each nth guard it
// runs to deoptimize (baseline.Tier2Request.Stress); 0 turns it off. It returns the func that
// restores the previous setting.
func SetTier2DeoptStressForTest(n uint32) (restore func()) {
	old := tier2Stress
	tier2Stress = n
	return func() { tier2Stress = old }
}

// WithTier2 runs the second tier (docs/74) with the compiler registered as name: functions that get
// hot compile again on a background goroutine and their calls and loops move onto the new code. Off
// by default; a name no compiler is registered as leaves it off.
func WithTier2(name string) Option {
	return func(vm *VM) { vm.t2name = name }
}
