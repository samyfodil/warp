package runtime

// A Windows build carries the Windows tables only (nt's are every build's): its posix module has
// no constants and no names for sysconf, confstr or pathconf.
var posixConsts map[string]int64

func (r *Runtime) posixNamesConsts() ([]moduleConst, error) { return nil, nil }

func (r *Runtime) cpuCount() (Value, error) { return None, nil }
