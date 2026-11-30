//go:build linux || darwin

package hostos

import (
	"io/fs"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

func access(name string, mode uint32) error { return unix.Access(name, mode) }

// getwd is getcwd(3): the physical directory, where os.Getwd may answer $PWD's spelling of it.
func getwd() (string, error) { return unix.Getwd() }

func umask(mask int) int { return syscall.Umask(mask) }

func uname() [5]string {
	var u unix.Utsname
	if unix.Uname(&u) != nil {
		return [5]string{}
	}
	return [5]string{unix.ByteSliceToString(u.Sysname[:]), unix.ByteSliceToString(u.Nodename[:]),
		unix.ByteSliceToString(u.Release[:]), unix.ByteSliceToString(u.Version[:]), unix.ByteSliceToString(u.Machine[:])}
}

func terminal(fd uintptr) (bool, int, int) {
	ws, err := unix.IoctlGetWinsize(int(fd), unix.TIOCGWINSZ)
	if err != nil {
		return false, 0, 0
	}
	return true, int(ws.Col), int(ws.Row)
}

func sysOf(fi fs.FileInfo) (StatSys, bool) {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return StatSys{}, false
	}
	return fromStat(st), true
}

// Kill is kill(2), which makes the real host a Killer.
func (realProc) Kill(pid, sig int) error { return syscall.Kill(pid, syscall.Signal(sig)) }

// Spawn is fork and exec (syscall.ForkExec), which makes the real host a Spawner. The umask is the
// process's, so a child's is set around the spawn.
func (realProc) Spawn(path string, argv, env []string, attr *SpawnAttr) (int, error) {
	sys := &syscall.SysProcAttr{Setsid: attr.Setsid, Setpgid: attr.Setpgid, Pgid: attr.Pgid}
	if attr.Uid != -1 || attr.Gid != -1 || attr.SetGroups {
		uid, gid := attr.Uid, attr.Gid
		if uid == -1 {
			uid = syscall.Getuid()
		}
		if gid == -1 {
			gid = syscall.Getgid()
		}
		sys.Credential = &syscall.Credential{Uid: uint32(uid), Gid: uint32(gid), Groups: attr.Groups, NoSetGroups: !attr.SetGroups}
	}
	if attr.Umask >= 0 {
		old := syscall.Umask(attr.Umask)
		defer syscall.Umask(old)
	}
	return syscall.ForkExec(path, argv, &syscall.ProcAttr{Dir: attr.Dir, Env: env, Files: attr.Files, Sys: sys})
}

// Wait4 is wait4(2).
func (realProc) Wait4(pid, options int) (int, int, Rusage, error) {
	var ws syscall.WaitStatus
	var ru syscall.Rusage
	wpid, err := syscall.Wait4(pid, &ws, options, &ru)
	return wpid, int(ws), rusage(&ru), err
}

func rusage(ru *syscall.Rusage) Rusage {
	return Rusage{
		Utime: time.Duration(ru.Utime.Nano()), Stime: time.Duration(ru.Stime.Nano()),
		Maxrss: int64(ru.Maxrss), Ixrss: int64(ru.Ixrss), Idrss: int64(ru.Idrss), Isrss: int64(ru.Isrss),
		Minflt: int64(ru.Minflt), Majflt: int64(ru.Majflt), Nswap: int64(ru.Nswap), Inblock: int64(ru.Inblock),
		Oublock: int64(ru.Oublock), Msgsnd: int64(ru.Msgsnd), Msgrcv: int64(ru.Msgrcv), Nsignals: int64(ru.Nsignals),
		Nvcsw: int64(ru.Nvcsw), Nivcsw: int64(ru.Nivcsw),
	}
}

// Getrusage is getrusage(2), which with the limits makes the real host a Limiter.
func (realProc) Getrusage(who int) (Rusage, error) {
	var ru syscall.Rusage
	err := syscall.Getrusage(who, &ru)
	return rusage(&ru), err
}

func (realProc) Getrlimit(resource int) (uint64, uint64, error) {
	var rl unix.Rlimit
	err := unix.Getrlimit(resource, &rl)
	return uint64(rl.Cur), uint64(rl.Max), err
}

func (realProc) Setrlimit(resource int, cur, max uint64) error {
	return unix.Setrlimit(resource, &unix.Rlimit{Cur: cur, Max: max})
}

func (realProc) Getpagesize() int { return unix.Getpagesize() }
