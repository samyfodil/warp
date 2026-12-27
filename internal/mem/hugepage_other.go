//go:build !linux

package mem

func adviseHuge([]byte) {}

const hugeAfter = 16 << 20
