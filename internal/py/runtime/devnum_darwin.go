package runtime

// macOS's device numbers (sys/types.h): a 32-bit dev_t, the major in its top byte.

func devMajor(dev uint64) uint32 { return uint32(int32(uint32(dev) >> 24 & 0xff)) }

func devMinor(dev uint64) uint32 { return uint32(int32(dev & 0xffffff)) }

func devMake(major, minor uint32) uint64 { return uint64(uint32(int32(major<<24 | minor))) }

// devValue is _PyLong_FromDev, PyLong_FromLongLong: the signed 32-bit dev_t, sign-extended.
func (r *Runtime) devValue(dev uint64) (Value, error) { return Int(int64(int32(uint32(dev)))), nil }

// devTrunc is a converted device number as the system's dev_t holds it.
func devTrunc(dev uint64) uint64 { return uint64(uint32(dev)) }
