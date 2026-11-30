package vm

// YieldPoint is a loop yield's Go safe point (docs/55). Calling a function that has a stack check is
// what lets a pending preemption (a stop-the-world) take this goroutine; a leaf would be compiled
// without one.
//
//go:noinline
func YieldPoint() { yieldLeaf() }

//go:noinline
func yieldLeaf() {}
