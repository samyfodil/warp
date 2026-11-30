package runtime

// glibc's device numbers (sys/sysmacros.h, gnu_dev_*): a 64-bit dev_t holding a 32-bit major and
// minor in its split fields.

func devMajor(dev uint64) uint32 {
	return uint32((dev&0x00000000000fff00)>>8 | (dev&0xfffff00000000000)>>32)
}

func devMinor(dev uint64) uint32 {
	return uint32(dev&0x00000000000000ff | (dev&0x00000ffffff00000)>>12)
}

func devMake(major, minor uint32) uint64 {
	return uint64(major&0x00000fff)<<8 | uint64(major&0xfffff000)<<32 | uint64(minor&0x000000ff) | uint64(minor&0xffffff00)<<12
}

// devValue is _PyLong_FromDev, PyLong_FromLongLong: the unsigned dev_t read as a long long.
func (r *Runtime) devValue(dev uint64) (Value, error) { return r.newBigInt64(int64(dev)) }

// devTrunc is a converted device number as the system's dev_t holds it.
func devTrunc(dev uint64) uint64 { return dev }
