package net

import "encoding/binary"

// intOpt and boolOpt are an int socket option's value.
func intOpt(v int) []byte {
	b := make([]byte, 4)
	binary.NativeEndian.PutUint32(b, uint32(int32(v)))
	return b
}

func boolOpt(on bool) []byte {
	if on {
		return intOpt(1)
	}
	return intOpt(0)
}
