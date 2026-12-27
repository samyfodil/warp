//go:build linux || darwin

package runtime

// os.major, os.minor and os.makedev (posixmodule.c): the device number by _Py_Dev_Converter, an int
// as PyLong_AsUnsignedLongLong takes it.

func (r *Runtime) devConverter(v Value) (uint64, error) {
	u := r.unwrap(v)
	if !isIntLike(u) {
		return 0, raise("TypeError", "an integer is required")
	}
	n := r.bigOf(u)
	switch {
	case n.Sign() < 0:
		return 0, raise("OverflowError", "can't convert negative int to unsigned")
	case !n.IsUint64():
		return 0, raise("OverflowError", "int too big to convert")
	}
	return devTrunc(n.Uint64()), nil
}

func lazyInit16() {
	for _, f := range []struct {
		name string
		fn   func(uint64) uint32
	}{{"major", devMajor}, {"minor", devMinor}} {
		posixFn(f.name, 1, 1, func(r *Runtime, args []Value) (Value, error) {
			dev, err := r.devConverter(args[0])
			if err != nil {
				return Value{}, err
			}
			return Int(int64(f.fn(dev))), nil
		})
	}
	posixFn("makedev", 2, 2, func(r *Runtime, args []Value) (Value, error) {
		major, err := r.clinicInt(args[0])
		if err != nil {
			return Value{}, err
		}
		minor, err := r.clinicInt(args[1])
		if err != nil {
			return Value{}, err
		}
		return r.devValue(devMake(uint32(major), uint32(minor)))
	})
}

func init() { lazyInits = append(lazyInits, lazyInit16) }
