package runtime

// glibc's <bits/waitstatus.h> macros on a raw status.
func wifsignaled(s int) bool  { return int8(s&0x7f+1)>>1 > 0 }
func wifstopped(s int) bool   { return s&0xff == 0x7f }
func wifcontinued(s int) bool { return s == 0xffff }
func wstopsig(s int) int      { return s >> 8 & 0xff }
