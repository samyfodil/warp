// Package hostos is the host a program sees: its file system, environment and process identity,
// each a small interface (docs/56 §7.49). Real is the host itself; an embedder restricts or
// emulates the host by implementing the interfaces, often as a wrapper over Real. The file system
// interfaces follow afero's shape, so an afero file system adapts in a few lines.
package hostos

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"runtime"
	"syscall"
	"time"
)

// Fs is a file system. Names are absolute or relative to the embedding process's working
// directory; a runtime that keeps a working directory of its own resolves names first.
type Fs interface {
	Open(name string) (File, error)
	OpenFile(name string, flag int, perm fs.FileMode) (File, error)
	Mkdir(name string, perm fs.FileMode) error
	// Remove removes a file or an empty directory.
	Remove(name string) error
	Rename(oldname, newname string) error
	Stat(name string) (fs.FileInfo, error)
	Chmod(name string, mode fs.FileMode) error
	Chtimes(name string, atime, mtime time.Time) error
}

// File is an open file. *os.File is one.
type File interface {
	io.Closer
	io.Reader
	io.ReaderAt
	io.Seeker
	io.Writer
	io.WriterAt
	Name() string
	ReadDir(n int) ([]fs.DirEntry, error)
	Stat() (fs.FileInfo, error)
	Sync() error
	Truncate(size int64) error
}

// Lstater is a file system with symbolic links: Lstat does not follow the last one.
type Lstater interface {
	Lstat(name string) (fs.FileInfo, error)
}

// Symlinker is a file system that makes and reads links.
type Symlinker interface {
	Lstater
	Symlink(oldname, newname string) error
	Readlink(name string) (string, error)
	Link(oldname, newname string) error
}

// FSStat is what statvfs(2) reports for the file system holding a path, with the type statfs(2)
// gives it (f_type; 0 where the host has none).
type FSStat struct {
	Bsize, Frsize, Blocks, Bfree, Bavail, Files, Ffree, Favail, Flag, Namemax, Fsid, Type uint64
}

// Chowner is a file system with owners: Chown and Lchown (which does not follow a last link) set a
// file's owner and group, -1 leaving one as it is; without it os.chown fails with ENOSYS.
type Chowner interface {
	Chown(name string, uid, gid int) error
	Lchown(name string, uid, gid int) error
}

// FdOwner is a host that sets a descriptor's owner and mode (fchown(2), fchmod(2)), whatever it
// refers to.
type FdOwner interface {
	Fchown(fd, uid, gid int) error
	Fchmod(fd int, mode uint32) error
}

// NodeMaker is a file system that makes FIFOs and device nodes (mkfifo(3), mknod(2)).
type NodeMaker interface {
	Mkfifo(name string, mode uint32) error
	Mknod(name string, mode uint32, dev uint64) error
}

// DataSyncer is a host that flushes file data: Fdatasync a descriptor's (where the system has
// fdatasync), Sync every file system's.
type DataSyncer interface {
	Fdatasync(fd int) error
	Sync()
}

// Timespec is a time as seconds and nanoseconds since the epoch.
type Timespec struct{ Sec, Nsec int64 }

// AtFS is a file system with the flags of the *at() calls that a plain one's calls lack: access
// by the effective ids, and not following a last symbolic link for access, chmod, link and
// setting times. Times nil set both to now.
type AtFS interface {
	AccessAt(name string, mode uint32, effective, follow bool) error
	ChmodAt(name string, mode uint32, follow bool) error
	LinkAt(oldname, newname string, follow bool) error
	UtimesAt(name string, times *[2]Timespec, follow bool) error
}

// FdTimer is a host that sets a descriptor's times (futimens(3)); times nil set both to now.
type FdTimer interface {
	Futimens(fd int, times *[2]Timespec) error
}

// Lutimeser is a file system that sets a symbolic link's own times (utimensat(2) with
// AT_SYMLINK_NOFOLLOW; on Windows SetFileTime on the reparse point itself).
type Lutimeser interface {
	Lutimes(name string, atime, mtime time.Time) error
}

// Flagser is a file system with BSD file flags (chflags(2), lchflags(2) when not following a last
// symbolic link).
type Flagser interface {
	Chflags(name string, flags uint32, follow bool) error
}

// Truncater is a file system that truncates a file by name (truncate(2)); without it a caller
// opens the file for writing and truncates that.
type Truncater interface {
	Truncate(name string, size int64) error
}

// FdStatFSer is a host that reports the capacity of the file system a descriptor is on
// (fstatvfs(3)), whatever the descriptor refers to.
type FdStatFSer interface {
	FstatFS(fd int) (FSStat, error)
}

// FdPather is a host that names the file a descriptor refers to now, as /proc/self/fd and F_GETPATH
// do. A program's working directory is a path, so fchdir and a dir_fd argument go through it.
type FdPather interface {
	FdPath(fd int) (string, error)
}

// StatFSer is a file system that reports its capacity; without it statvfs fails with ENOSYS.
type StatFSer interface {
	StatFS(name string) (FSStat, error)
}

// Accesser is a file system that answers access(2) itself; without it a caller checks the mode
// bits Stat reports.
type Accesser interface {
	Access(name string, mode uint32) error
}

// Env is the environment, as KEY=value strings.
type Env interface {
	Environ() []string
	Setenv(key, value string) error
	Unsetenv(key string) error
}

// EnvLookuper is an Env that finds one variable without copying the environment, as getenv(3)
// does; Host.LookupEnv scans Environ for one that is not.
type EnvLookuper interface {
	LookupEnv(key string) (string, bool)
}

// Process is the program's identity and process-wide state.
type Process interface {
	Getpid() int
	Getppid() int
	Getuid() int
	Geteuid() int
	Getgid() int
	Getegid() int
	Getwd() (string, error)
	Hostname() (string, error)
	// Umask sets the file mode creation mask and returns the previous one.
	Umask(mask int) int
	// Uname is uname(2): system name, node name, release, version and machine.
	Uname() [5]string
}

// Platformer is a host that names the system its programs see, as Go's GOOS spells it ("linux",
// "darwin", "windows"): the conventions a runtime presents over it (Python's sys.platform and its
// os module, path syntax, the constants). A host without it presents the system warp runs on.
type Platformer interface {
	Platform() string
}

// Killer is a host that lets a program signal other processes (os.kill); without it that fails with
// EPERM. A program's signals to itself never reach the host.
type Killer interface {
	Kill(pid, sig int) error
}

// Titler is a host that gives the process the title its program set, as the system names a
// process (uv_set_process_title); without it the title is the program's alone.
type Titler interface {
	SetProcessTitle(title string)
}

// Spawner is a host that starts programs and waits for its children (os.posix_spawn,
// _posixsubprocess.fork_exec, os.waitpid); without it those fail with ENOSYS. There is no fork: a
// child is always a program.
type Spawner interface {
	Spawn(path string, argv, env []string, attr *SpawnAttr) (pid int, err error)
	// Wait4 is wait4(2): the child that changed state, its raw status and its resource use.
	Wait4(pid, options int) (wpid, status int, rusage Rusage, err error)
}

// ProcessWatcher is a host whose SocketPoll tells of a child's end, as Windows' completion port
// tells libuv: WatchProcess gives a descriptor the poll reports readable once the child Spawn
// started has ended, after what its end made ready first, the ends of its pipes. StreamIO's Close
// ends the watch.
type ProcessWatcher interface {
	WatchProcess(pid int) (int, error)
}

// ResourceUser is a host that reports the process's resource use: getrusage(2), or on Windows
// what the system counts of it.
type ResourceUser interface {
	Getrusage(who int) (Rusage, error)
}

// Limiter is a host that reports the process's resource use and reports and sets its limits (the
// resource module); without it those fail with ENOSYS. The limits are the process's: setting one
// limits the embedding process too.
type Limiter interface {
	ResourceUser
	Getrlimit(resource int) (cur, max uint64, err error)
	Setrlimit(resource int, cur, max uint64) error
	// Prlimit is prlimit(2) (Linux): another process's limit, set too when set.
	Prlimit(pid, resource int, set bool, cur, max uint64) (oldCur, oldMax uint64, err error)
	Getpagesize() int
}

// NoFile in SpawnAttr.Files closes that descriptor in the child.
const NoFile = ^uintptr(0)

// SpawnAttr is how a child starts: Files[i] is the host descriptor the child gets as i.
type SpawnAttr struct {
	Dir     string
	Files   []uintptr
	Setsid  bool
	Setpgid bool
	Pgid    int
	// Uid and Gid are the child's real and effective ids, -1 to keep the parent's; Groups replaces
	// its supplementary groups when SetGroups.
	Uid, Gid  int
	SetGroups bool
	Groups    []uint32
	// Umask is the child's file mode creation mask, -1 to keep the parent's.
	Umask int
	// Detached starts a Windows child in a process group of its own with no console
	// (DETACHED_PROCESS | CREATE_NEW_PROCESS_GROUP); HideWindow starts a child's window hidden
	// (SW_HIDE), and NoWindow gives a console child no console window (CREATE_NO_WINDOW). A Unix
	// child detaches with Setsid.
	Detached, HideWindow, NoWindow bool
	// Verbatim makes a Windows child's command line its arguments joined by spaces, none quoted.
	Verbatim bool
}

// Rusage is struct rusage.
type Rusage struct {
	Utime, Stime                                      time.Duration
	Maxrss, Ixrss, Idrss, Isrss, Minflt, Majflt       int64
	Nswap, Inblock, Oublock, Msgsnd, Msgrcv, Nsignals int64
	Nvcsw, Nivcsw                                     int64
}

// ResidentMemory is a host that reports its resident set size in bytes (uv_resident_set_memory).
type ResidentMemory interface {
	ResidentMemory() (uint64, error)
}

// Fder is a host file with a descriptor number in the host process, which a child can inherit and
// select can wait on.
// FileControl is a host that lets a program control its host descriptors (the fcntl module):
// fcntl(2), ioctl(2), flock(2) and record locks; without it those fail with ENOSYS.
type FileControl interface {
	// Fcntl is fcntl(2) with an integer argument; FcntlBuf passes buf, which the system may write.
	Fcntl(fd, cmd, arg int) (int, error)
	FcntlBuf(fd, cmd int, buf []byte) (int, error)
	// Lock is fcntl(2) with a struct flock (F_SETLK, F_SETLKW, F_GETLK, which fills lk in).
	Lock(fd, cmd int, lk *Flock) error
	// Ioctl is ioctl(2) with an integer argument; IoctlBuf passes buf, which the system may write.
	Ioctl(fd int, req uint, arg int) (int, error)
	IoctlBuf(fd int, req uint, buf []byte) (int, error)
	Flock(fd, how int) error
}

// Flock is struct flock.
type Flock struct {
	Type, Whence int16
	Start, Len   int64
	Pid          int32
}

// SysConf is a host that answers sysconf(3), confstr(3), pathconf(3) and fpathconf(3): the
// system's configuration (os.sysconf, os.confstr, os.pathconf, os.fpathconf); without it those fail
// with ENOSYS. Sysconf gives -1 and no error for a limit there is none of; Confstr's ok is false
// where the system has no value for a name it knows.
type SysConf interface {
	Sysconf(name int) (int64, error)
	Confstr(name int) (value string, ok bool, err error)
	Pathconf(path string, name int) (int64, error)
	Fpathconf(fd, name int) (int64, error)
}

// ProcControl is a host that answers the process's group, session, groups, priority, load and times
// (os.getpgrp and its kin); without it those fail with ENOSYS.
type ProcControl interface {
	Getpgid(pid int) (int, error)
	Getpgrp() int
	Getsid(pid int) (int, error)
	Setsid() (int, error)
	Setpgid(pid, pgid int) error
	Killpg(pgid, sig int) error
	Tcgetpgrp(fd int) (int, error)
	Tcsetpgrp(fd, pgid int) error
	Getgroups() ([]int, error)
	Getpriority(which, who int) (int, error)
	Setpriority(which, who, prio int) error
	Nice(inc int) (int, error)
	Getloadavg() ([3]float64, error)
	Times() (Times, error)
	SchedYield() error
}

// Xattrs is a host with extended attributes (Linux): of a path, its link (Follow false), or a
// descriptor (Fd >= 0). Getxattr and Listxattr fill buf and give the length, ERANGE when it is short.
type Xattrs interface {
	Getxattr(t XattrTarget, name string, buf []byte) (int, error)
	Setxattr(t XattrTarget, name string, value []byte, flags int) error
	Listxattr(t XattrTarget, buf []byte) (int, error)
	Removexattr(t XattrTarget, name string) error
}

// XattrTarget names what an extended attribute call acts on.
type XattrTarget struct {
	Path   string
	Fd     int
	Follow bool
}

// Affinity is a host with CPU affinity masks (sched_getaffinity(2), Linux): the CPUs a process may
// run on, as numbers.
type Affinity interface {
	SchedGetaffinity(pid int) ([]int, error)
	SchedSetaffinity(pid int, cpus []int) error
}

// Credentials is a host whose process identity a program may change (os.setuid and its kin), each
// id -1 to leave one as it is where the call allows; Getresuid and Getresgid, Setresuid and Setresgid
// are where the system has them (Linux).
type Credentials interface {
	Setuid(uid int) error
	Setgid(gid int) error
	Seteuid(uid int) error
	Setegid(gid int) error
	Setreuid(ruid, euid int) error
	Setregid(rgid, egid int) error
	Setgroups(gids []int) error
	Getresuid() (ruid, euid, suid int, err error)
	Getresgid() (rgid, egid, sgid int, err error)
	Setresuid(ruid, euid, suid int) error
	Setresgid(rgid, egid, sgid int) error
}

// Times is times(2) in seconds: the process's and its waited children's CPU times, and the clock.
type Times struct {
	User, System, ChildUser, ChildSystem, Elapsed float64
}

// Entropy is a host that gives cryptographically secure random bytes: what a program's random
// numbers, keys and nonces come from. Without it a program has no entropy source.
type Entropy interface {
	ReadEntropy(p []byte) error
}

// EntropyReader is h's entropy as an io.Reader (for an API that takes one), or nil when the host
// gives none.
func EntropyReader(h *Host) io.Reader {
	e, ok := h.Proc.(Entropy)
	if !ok {
		return nil
	}
	return entropyReader{e}
}

type entropyReader struct{ e Entropy }

func (r entropyReader) Read(p []byte) (int, error) {
	if err := r.e.ReadEntropy(p); err != nil {
		return 0, err
	}
	return len(p), nil
}

// Randomer is a host with getrandom(2) (Linux).
type Randomer interface {
	Getrandom(buf []byte, flags int) (int, error)
}

// Users is a host that answers the user and group databases (pwd, grp); without it those modules
// find nobody. A lookup that finds no entry gives nil and no error.
type Users interface {
	Getpwnam(name string) (*Passwd, error)
	Getpwuid(uid uint32) (*Passwd, error)
	Getpwall() ([]Passwd, error)
	Getgrnam(name string) (*Group, error)
	Getgrgid(gid uint32) (*Group, error)
	Getgrall() ([]Group, error)
}

// Passwd is a struct passwd: the fields pwd.struct_passwd has.
type Passwd struct {
	Name, Passwd      string
	UID, GID          uint32
	Gecos, Dir, Shell string
}

// Group is a struct group.
type Group struct {
	Name, Passwd string
	GID          uint32
	Members      []string
}

// Pty is a host that makes pseudo-terminals and names terminals (os.openpty, os.ttyname); without
// it those fail with ENOSYS. OpenPty's descriptors are close-on-exec.
type Pty interface {
	OpenPty() (master, slave int, err error)
	Ttyname(fd int) (string, error)
}

// Registry is a host with a Windows registry: Advapi32's Reg* functions, which a Windows host's
// programs reach through winreg. A key is the system's handle (an HKEY), the predefined keys'
// values among them; a nil name is the NULL the function is given. Errors are the system's codes
// (WinError), and errors.ErrUnsupported for a function the system lacks.
type Registry interface {
	RegOpenKeyEx(key uintptr, sub *string, options, access uint32) (uintptr, error)
	RegCreateKey(key uintptr, sub *string) (uintptr, error)
	RegCreateKeyEx(key uintptr, sub *string, reserved, options, access uint32) (uintptr, error)
	RegCloseKey(key uintptr) error
	RegDeleteKey(key uintptr, sub string) error
	RegDeleteKeyEx(key uintptr, sub string, access, reserved uint32) error
	RegDeleteValue(key uintptr, name *string) error
	// RegQueryValueEx is the value's type and data, read into a buffer as large as they need.
	RegQueryValueEx(key uintptr, name *string) (typ uint32, data []byte, err error)
	RegSetValueEx(key uintptr, name *string, typ uint32, data []byte) error
	RegEnumKeyEx(key uintptr, index uint32) (string, error)
	// RegEnumValue is the index'th value's name, type and data, the buffers sized by
	// RegQueryInfoKey's maxima.
	RegEnumValue(key uintptr, index uint32) (name string, typ uint32, data []byte, err error)
	RegQueryInfoKey(key uintptr) (RegKeyInfo, error)
	RegFlushKey(key uintptr) error
	RegConnectRegistry(machine *string, key uintptr) (uintptr, error)
	RegLoadKey(key uintptr, sub, file string) error
	RegSaveKey(key uintptr, file string) error
	RegDisableReflectionKey(key uintptr) error
	RegEnableReflectionKey(key uintptr) error
	RegQueryReflectionKey(key uintptr) (bool, error)
}

// RegKeyInfo is what RegQueryInfoKey says of a key: its subkeys and values, and when it was last
// written, a FILETIME.
type RegKeyInfo struct {
	SubKeys, Values uint32
	LastWrite       int64
}

// SystemMessages is a host that words the Windows system's error codes as FormatMessage does,
// in the user's language, for the WinError a program sees.
type SystemMessages interface {
	SystemMessage(code uint32) (string, bool)
}

// WindowsSystem is a Windows host's account of the system and of the program's own module.
type WindowsSystem interface {
	WindowsVersion() (WindowsVersion, error)
	// ModuleHandle is the handle of the module the program runs in, the one that implements it.
	ModuleHandle() uintptr
}

// TimeZoneInfo is a Windows host's time zone settings (GetTimeZoneInformation), from which a
// program's C runtime takes its local time where TZ does not set it.
type TimeZoneInfo interface {
	TimeZoneInformation() (TimeZoneInformation, error)
}

// TimeZoneInformation is Windows' TIME_ZONE_INFORMATION. The biases are minutes west of UTC,
// StandardBias and DaylightBias added to Bias in their seasons. A date with Month 0 is none; with
// Year 0 it is the Day'th DayOfWeek (Sunday 0) of Month, Day 5 the last, else Day of Month.
type TimeZoneInformation struct {
	Bias, StandardBias, DaylightBias int32
	StandardName, DaylightName       string
	StandardDate, DaylightDate       SystemTime
}

// SystemTime is Windows' SYSTEMTIME.
type SystemTime struct {
	Year, Month, DayOfWeek, Day, Hour, Minute, Second, Milliseconds uint16
}

// WindowsVersion is the version Windows gives of itself (OSVERSIONINFOEXW), and the one of its
// kernel32.dll, which compatibility modes do not change.
type WindowsVersion struct {
	Major, Minor, Build, Platform                 uint32
	ServicePack                                   string
	ServicePackMajor, ServicePackMinor, SuiteMask uint16
	ProductType                                   uint8
	// PlatformVersion is kernel32.dll's product version: major, minor, build; the version above
	// where the file's cannot be read.
	PlatformVersion [3]uint32
}

// WinError is the Windows system error code err carries, false for an error that carries none.
func WinError(err error) (uint32, bool) {
	var we WindowsError
	if errors.As(err, &we) {
		return uint32(we), true
	}
	return winError(err)
}

// WindowsError is a Windows system error code as an error, which WinError reads on any system.
type WindowsError uint32

func (e WindowsError) Error() string { return fmt.Sprintf("Windows error %d", uint32(e)) }

// ProxyConfig is a host that reports the system's proxy settings (macOS's SystemConfiguration, which
// urllib reads through _scproxy); a program on a host without it has no _scproxy module.
// SystemProxies gives nil when the system has no settings.
type ProxyConfig interface {
	SystemProxies() *Proxies
}

// Proxies are the system's proxy settings. Exceptions is nil when the system lists no exceptions;
// one that cannot be read as text has OK false. Servers are the enabled proxies with a host, in the
// order http, https, ftp, gopher, socks.
type Proxies struct {
	ExcludeSimple bool
	Exceptions    []ProxyException
	Servers       []ProxyServer
}

type ProxyException struct {
	Host string
	OK   bool
}

type ProxyServer struct {
	Scheme, Host string
	Port         int32
	HasPort      bool
}

type Fder interface {
	Fd() uintptr
}

// Inheritor is a process that can have descriptors beyond its standard streams from whoever started
// it (a parent's extra stdio, node's IPC channel): Inherited is each one it still has.
type Inheritor interface {
	Inherited() []InheritedFd
}

// InheritedFd is a descriptor the process inherited, as a File, and whether it is in append mode.
type InheritedFd struct {
	Fd     int
	File   File
	Append bool
}

// HandleStater is a host that makes the stat of an open file from its handle (an Fder's Fd) its own
// way, rather than as its files' Stat does.
type HandleStater interface {
	StatHandle(h uintptr) (fs.FileInfo, error)
}

// Host is the host a program sees. Net nil gives the program no sockets.
type Host struct {
	FS   Fs
	Env  Env
	Proc Process
	Net  Net
}

// Platform is the system h's programs see (Platformer).
func (h *Host) Platform() string {
	if p, ok := h.Proc.(Platformer); ok {
		return p.Platform()
	}
	return runtime.GOOS
}

// Real is the host itself.
func Real() *Host { return &Host{FS: realFs{}, Env: realEnv{}, Proc: realProc{}, Net: realNetOrNil()} }

// Errno is err as a system error number, ENOENT for fs.ErrNotExist and the others; EIO when it
// names none.
func Errno(err error) syscall.Errno {
	var e syscall.Errno
	switch {
	case errors.As(err, &e):
		return e
	case errors.Is(err, fs.ErrNotExist):
		return syscall.ENOENT
	case errors.Is(err, fs.ErrExist):
		return syscall.EEXIST
	case errors.Is(err, fs.ErrPermission):
		return syscall.EACCES
	case errors.Is(err, fs.ErrClosed):
		return syscall.EBADF
	case errors.Is(err, fs.ErrInvalid):
		return syscall.EINVAL
	}
	return syscall.EIO
}

// StatSys is what a FileInfo knows beyond fs.FileInfo: zero where the file system does not say.
type StatSys struct {
	Mode                            uint32 // the host's st_mode: type and permission bits
	Dev, Ino, Nlink, Uid, Gid, Rdev uint64
	Blksize, Blocks                 int64
	Atime, Ctime, Birthtime         time.Time
	HasBirthtime                    bool
	Flags, Gen                      uint32 // BSD file flags and generation number, where the host has them
	// InoHigh is the high 64 bits of a 128-bit file id (Windows'); FileAttributes and ReparseTag
	// are Windows' file attributes and reparse tag.
	InoHigh                    uint64
	FileAttributes, ReparseTag uint32
}

// SysOf reads the host's stat out of a FileInfo: one whose Sys is a StatSys, or one the real file
// system made; for any other it fills the times from ModTime.
func SysOf(fi fs.FileInfo) StatSys {
	if s, ok := fi.Sys().(StatSys); ok {
		return s
	}
	s, ok := sysOf(fi)
	if !ok {
		s = StatSys{Nlink: 1, Atime: fi.ModTime(), Ctime: fi.ModTime()}
	}
	return s
}

type realFs struct{}

func (realFs) Open(name string) (File, error) {
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	return f, nil
}
func (realFs) OpenFile(name string, flag int, perm fs.FileMode) (File, error) {
	f, err := os.OpenFile(name, flag, perm)
	if err != nil {
		return nil, err
	}
	return f, nil
}
func (realFs) Mkdir(name string, perm fs.FileMode) error { return os.Mkdir(name, perm) }
func (realFs) Remove(name string) error                  { return os.Remove(name) }
func (realFs) Rename(oldname, newname string) error      { return os.Rename(oldname, newname) }
func (realFs) Stat(name string) (fs.FileInfo, error)     { return stat(name) }
func (realFs) Lstat(name string) (fs.FileInfo, error)    { return lstat(name) }
func (realFs) Chmod(name string, mode fs.FileMode) error { return os.Chmod(name, mode) }
func (realFs) Chtimes(name string, atime, mtime time.Time) error {
	return os.Chtimes(name, atime, mtime)
}
func (realFs) Symlink(oldname, newname string) error  { return os.Symlink(oldname, newname) }
func (realFs) Readlink(name string) (string, error)   { return os.Readlink(name) }
func (realFs) Link(oldname, newname string) error     { return os.Link(oldname, newname) }
func (realFs) Access(name string, mode uint32) error  { return access(name, mode) }
func (realFs) StatFS(name string) (FSStat, error)     { return statfs(name) }
func (realFs) Truncate(name string, size int64) error { return os.Truncate(name, size) }

type realEnv struct{}

func (realEnv) Environ() []string                   { return os.Environ() }
func (realEnv) LookupEnv(key string) (string, bool) { return os.LookupEnv(key) }
func (realEnv) Setenv(key, value string) error      { return os.Setenv(key, value) }
func (realEnv) Unsetenv(key string) error           { return os.Unsetenv(key) }

type realProc struct{}

func (realProc) Getpid() int               { return os.Getpid() }
func (realProc) Getppid() int              { return os.Getppid() }
func (realProc) Getuid() int               { return os.Getuid() }
func (realProc) Geteuid() int              { return os.Geteuid() }
func (realProc) Getgid() int               { return os.Getgid() }
func (realProc) Getegid() int              { return os.Getegid() }
func (realProc) Getwd() (string, error)    { return getwd() }
func (realProc) Hostname() (string, error) { return os.Hostname() }
func (realProc) Umask(mask int) int        { return umask(mask) }
func (realProc) Uname() [5]string          { return uname() }

func (realProc) SetProcessTitle(title string) { setProcessTitle(title) }

func (realProc) ReadEntropy(p []byte) error {
	_, err := rand.Read(p)
	return err
}

// Terminal reports whether f is a terminal and its size in columns and lines, for a file the real
// file system opened (or the process's standard streams); false for any other.
func Terminal(f any) (bool, int, int) {
	fd, ok := f.(interface{ Fd() uintptr })
	if !ok {
		return false, 0, 0
	}
	return terminal(fd.Fd())
}

func (realProc) LocalZone() (*time.Location, error)           { return time.Local, nil }
func (realProc) LoadZone(name string) (*time.Location, error) { return time.LoadLocation(name) }
