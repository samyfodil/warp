//go:build unix

package builtin

import (
	"syscall"

	"golang.org/x/sys/unix"
)

// On unix libuv's error numbers are the negated errno.
const uvUsesErrno = true

var extraErrnos []namedInt

// errnoByName is the platform's errno numbers by name: x/sys/unix's table, which names each number
// once, plus the aliases C's errno.h defines for some of them.
var errnoByName = func() map[string]int {
	m := map[string]int{}
	for n := 1; n < 256; n++ {
		if name := unix.ErrnoName(syscall.Errno(n)); name != "" {
			if _, ok := m[name]; !ok {
				m[name] = n
			}
		}
	}
	for alias, of := range map[string]string{
		"EWOULDBLOCK": "EAGAIN", "ENOTSUP": "EOPNOTSUPP", "EOPNOTSUPP": "ENOTSUP", "EDEADLOCK": "EDEADLK",
	} {
		if _, ok := m[alias]; !ok {
			if v, ok := m[of]; ok {
				m[alias] = v
			}
		}
	}
	return m
}()

func errnoValue(name string) (int, bool) {
	v, ok := errnoByName[name]
	return v, ok
}

// errnoUVCode is libuv's code for a system errno: its name, when libuv has one of that name.
func errnoUVCode(e syscall.Errno) (string, bool) {
	name := unix.ErrnoName(e)
	for _, u := range uvErrors {
		if u.name == name {
			return name, true
		}
	}
	return "", false
}

// signalAliases are the signal names C's signal.h defines as another's number.
var signalAliases = map[string]string{"SIGIOT": "SIGABRT", "SIGPOLL": "SIGIO"}

func signalValue(name string) (int, bool) {
	if s := unix.SignalNum(name); s != 0 {
		return int(s), true
	}
	if of, ok := signalAliases[name]; ok && hasAlias(name) {
		if s := unix.SignalNum(of); s != 0 {
			return int(s), true
		}
	}
	return 0, false
}
