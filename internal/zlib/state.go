package zlib

import "unsafe"

// stateAt is the T at the first 8-byte boundary of buf, and the rest of buf after it. T holds no
// pointers, so it may live in memory the Go collector does not scan.
func stateAt[T any](buf []byte) (*T, []byte) {
	pad := int(-uintptr(unsafe.Pointer(unsafe.SliceData(buf))) & 7)
	n := stateSize[T]() - 7
	return (*T)(unsafe.Pointer(&buf[pad])), buf[pad+n : len(buf)-7+pad]
}

// stateSize is the room a T takes in a buffer, alignment padding included.
func stateSize[T any]() int {
	var t T
	return int(unsafe.Sizeof(t)+7)&^7 + 7
}

func u16s(b []byte) []uint16 {
	return unsafe.Slice((*uint16)(unsafe.Pointer(unsafe.SliceData(b))), len(b)/2)
}
