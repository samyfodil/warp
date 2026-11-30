//go:build amd64 || arm64

package jitcore

// drainFinallyEnter is drainResolver's step for a .then reaction whose handler is
// Promise.prototype.finally's thenFinally or catchFinally: the loop enters its onFinally
// (drainfinally_<arch>.s).
func drainFinallyEnter()

// drainFinally is drainJobs's step past an onFinally drainFinallyEnter had it enter
// (drainfinally_<arch>.s).
func drainFinally()
