package hostos

import (
	"io/fs"
	"syscall"
	"time"
)

// NoHost is a host that grants nothing (docs/57): every file system, environment and process call
// fails with ENOSYS, the environment is empty, and the process has no identity: its ids are -1,
// as CPython reports (uid_t)-1, and its uname is empty. A runtime the embedder gave no host runs
// on it, so reaching the system is always the embedder's choice.
type NoHost struct{}

// None is the host that grants nothing: NoHost for the file system, environment and process, and
// no sockets.
func None() *Host { return &Host{FS: NoHost{}, Env: NoHost{}, Proc: NoHost{}} }

func noPath(op, name string) error { return &fs.PathError{Op: op, Path: name, Err: syscall.ENOSYS} }

func (NoHost) Open(name string) (File, error) { return nil, noPath("open", name) }
func (NoHost) OpenFile(name string, _ int, _ fs.FileMode) (File, error) {
	return nil, noPath("open", name)
}
func (NoHost) Mkdir(name string, _ fs.FileMode) error    { return noPath("mkdir", name) }
func (NoHost) Remove(name string) error                  { return noPath("remove", name) }
func (NoHost) Rename(oldname, _ string) error            { return noPath("rename", oldname) }
func (NoHost) Stat(name string) (fs.FileInfo, error)     { return nil, noPath("stat", name) }
func (NoHost) Chmod(name string, _ fs.FileMode) error    { return noPath("chmod", name) }
func (NoHost) Chtimes(name string, _, _ time.Time) error { return noPath("chtimes", name) }

func (NoHost) Environ() []string           { return nil }
func (NoHost) Setenv(string, string) error { return syscall.ENOSYS }
func (NoHost) Unsetenv(string) error       { return syscall.ENOSYS }

func (NoHost) Getpid() int               { return -1 }
func (NoHost) Getppid() int              { return -1 }
func (NoHost) Getuid() int               { return -1 }
func (NoHost) Geteuid() int              { return -1 }
func (NoHost) Getgid() int               { return -1 }
func (NoHost) Getegid() int              { return -1 }
func (NoHost) Getwd() (string, error)    { return "", syscall.ENOSYS }
func (NoHost) Hostname() (string, error) { return "", syscall.ENOSYS }

// Umask has no file system to apply a mask to: it keeps none and reports none.
func (NoHost) Umask(int) int    { return 0 }
func (NoHost) Uname() [5]string { return [5]string{} }
