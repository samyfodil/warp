package jitcore

// cpuKernels has nothing to change: every arm64 machine has fused multiply-add.
func cpuKernels(*[NumKernels]uintptr) {}
