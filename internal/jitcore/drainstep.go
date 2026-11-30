package jitcore

// The native kernels drainStep runs as a react to's handler, a range of the HandKernel enum as a host
// function's flags hold it (plus one): kernels that only read and write their arguments' fields and
// answer or hand off with nothing written.
const (
	hkStepFirst      = HandFieldBits + 1
	hkStepLast       = HandSinkWrote + 1
	hkStepPipeRead   = HandPipeRead + 1
	hkStepSinkClosed = HandSinkClosed + 1
)

// RunsAsStep reports whether DrainJobs runs a react to whose handler is a host function with native
// kernel k by calling k (drainStep).
func RunsAsStep(k HandKernel) bool {
	return k+1 >= hkStepFirst && k+1 <= hkStepLast || k+1 == hkStepPipeRead || k+1 == hkStepSinkClosed
}
