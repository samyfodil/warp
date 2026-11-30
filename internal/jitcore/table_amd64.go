package jitcore

import "golang.org/x/sys/cpu"

// cpuKernels puts the kernels made for a machine without fused multiply-add in t on one.
func cpuKernels(t *[NumKernels]uintptr) {
	if cpu.X86.HasFMA {
		return
	}
	var a [len(genNoFMA)]uintptr
	genNoFMAEntries(&a)
	for i, k := range genNoFMA {
		t[k] = a[i]
	}
}
