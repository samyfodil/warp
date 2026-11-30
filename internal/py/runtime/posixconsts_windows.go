package runtime

import (
	goruntime "runtime"
	"syscall"
)

// posixConsts are the nt module's integer constants (on Linux and macOS they are generated from
// CPython's, gen/pyconsts).
var posixConsts = map[string]int64{
	"F_OK": 0, "R_OK": 4, "W_OK": 2, "X_OK": 1, "ST_RDONLY": 1, "ST_NOSUID": 2,
	"SEEK_SET": 0, "SEEK_CUR": 1, "SEEK_END": 2,
	"O_RDONLY": int64(syscall.O_RDONLY), "O_WRONLY": int64(syscall.O_WRONLY), "O_RDWR": int64(syscall.O_RDWR),
	"O_APPEND": int64(syscall.O_APPEND), "O_CREAT": int64(syscall.O_CREAT), "O_EXCL": int64(syscall.O_EXCL),
	"O_TRUNC": int64(syscall.O_TRUNC), "O_NONBLOCK": int64(syscall.O_NONBLOCK), "O_NOCTTY": int64(syscall.O_NOCTTY),
	"O_SYNC": int64(syscall.O_SYNC), "O_CLOEXEC": int64(syscall.O_CLOEXEC),
	"EX_OK": 0, "EX_USAGE": 64, "EX_DATAERR": 65, "EX_NOINPUT": 66, "EX_NOUSER": 67, "EX_NOHOST": 68,
	"EX_UNAVAILABLE": 69, "EX_SOFTWARE": 70, "EX_OSERR": 71, "EX_OSFILE": 72, "EX_CANTCREAT": 73,
	"EX_IOERR": 74, "EX_TEMPFAIL": 75, "EX_PROTOCOL": 76, "EX_NOPERM": 77, "EX_CONFIG": 78,
}

// posixNamesConsts is nothing on Windows, whose nt module has no sysconf, confstr or pathconf.
func (r *Runtime) posixNamesConsts() ([]moduleConst, error) { return nil, nil }

// cpuCount is nt's os.cpu_count: the processors the system has.
func (r *Runtime) cpuCount() (Value, error) { return Int(int64(goruntime.NumCPU())), nil }
