//go:build amd64 || arm64

package jitcore

// drainMore is drainJobs's step for a job of another kind than a .then reaction (drainmore_<arch>.s).
func drainMore()

// drainResolver is drainJobs's step for a .then reaction whose handler is a promise resolving
// function (drainresolver_<arch>.s).
func drainResolver()

// drainAdopt is drainJobs's step for a derived promise resolved with an object
// (drainadopt_<arch>.s).
func drainAdopt()

// drainRejected is drainJobs's step for a rejection a .then reaction passes through
// (drainrejected_<arch>.s).
func drainRejected()

// drainStep is drainJobs's step for a react to whose handler is a host function with a native kernel
// that runs there (drainstep_<arch>.s).
func drainStep()

// drainStepRet is where the kernel drainStep enters returns to (drainstep_<arch>.s).
func drainStepRet()
