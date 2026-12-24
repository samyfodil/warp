package hostos

import (
	"bytes"
	"errors"
	"hash/fnv"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
)

// Mount is base with fsys mounted read-only at the absolute directory dir: a path under dir that
// fsys has is fsys's, and making, changing or removing it fails with EROFS; every other path is
// base's, and a directory both have lists the entries of both. It is how an engine ships files a
// program reads as files whatever the host grants (the Python standard library, docs/56 §7.94).
//
// The optional interfaces pass a path outside the mount to base. Where base lacks one, the mount
// does what a caller does without it: Lstat and Statx stat, Unlink and Rmdir remove, Access checks
// the mode bits, Truncate truncates an open file; the rest fail with ENOSYS. The mount is an AtFS
// only where base is, since a caller without one refuses the flags it alone has.
func Mount(base Fs, dir string, fsys fs.FS) Fs {
	m := &mountFS{base: base, dir: filepath.Clean(dir), fsys: fsys}
	if a, ok := base.(AtFS); ok {
		return &mountAtFS{m, a}
	}
	return m
}

// mountAtFS is a mount over an AtFS.
type mountAtFS struct {
	*mountFS
	at AtFS
}

type mountFS struct {
	base Fs
	dir  string
	fsys fs.FS
}

// mountDev is the device number the mount's files report.
const mountDev = 0x7761

// under is name's path below the mount point, "" for the point itself, ok when name is there. A Windows
// name may carry the \\?\ prefix node's fs gives every path (toNamespacedPath), and names the point
// whatever its case, as it does on the host.
func (m *mountFS) under(name string) (string, bool) {
	if !filepath.IsAbs(name) {
		return "", false
	}
	name = filepath.Clean(name)
	if filepath.Separator == '\\' {
		switch {
		case prefixedUNC(name):
			name = `\\` + name[8:]
		case prefixedDisk(name):
			name = name[4:]
		}
	}
	n := len(m.dir)
	switch {
	case len(name) < n || !samePath(name[:n], m.dir):
		return "", false
	case len(name) == n:
		return "", true
	case name[n] == filepath.Separator:
		return name[n+1:], true
	}
	return "", false
}

// samePath reports whether host paths a and b are one: on Windows whatever their case.
func samePath(a, b string) bool {
	if filepath.Separator == '\\' {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// rel is the fsys path of host path name, ok when name is under the mount and fsys has it.
func (m *mountFS) rel(name string) (string, bool) {
	rest, ok := m.under(name)
	if !ok {
		return "", false
	}
	r := "."
	if rest != "" {
		r = filepath.ToSlash(rest)
	}
	if _, err := fs.Stat(m.fsys, r); err != nil {
		return "", false
	}
	return r, true
}

// hostErr is base's error for name: under the mount point, which is a directory whatever the host
// holds there (an archive is a file), a host ENOTDIR means only that the mount does not have the path,
// so it reads as ENOENT, as a missing entry of a real directory would.
func (m *mountFS) hostErr(name string, err error) error {
	if err == nil || !errors.Is(err, syscall.ENOTDIR) {
		return err
	}
	if _, in := m.under(name); !in {
		return err
	}
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return &fs.PathError{Op: pe.Op, Path: pe.Path, Err: syscall.ENOENT}
	}
	return syscall.ENOENT
}

func roErr(op, name string) error { return &fs.PathError{Op: op, Path: name, Err: syscall.EROFS} }

func noSys(op, name string) error { return &fs.PathError{Op: op, Path: name, Err: syscall.ENOSYS} }

func (m *mountFS) Open(name string) (File, error) { return m.OpenFile(name, os.O_RDONLY, 0) }

func (m *mountFS) OpenFile(name string, flag int, perm fs.FileMode) (File, error) {
	r, ok := m.rel(name)
	if !ok {
		f, err := m.base.OpenFile(name, flag, perm)
		return f, m.hostErr(name, err)
	}
	if flag&(os.O_WRONLY|os.O_RDWR|os.O_CREATE|os.O_TRUNC|os.O_APPEND) != 0 {
		if flag&os.O_CREATE != 0 && flag&os.O_EXCL != 0 {
			return nil, &fs.PathError{Op: "open", Path: name, Err: syscall.EEXIST}
		}
		return nil, roErr("open", name)
	}
	f, err := m.fsys.Open(r)
	if err != nil {
		return nil, &fs.PathError{Op: "open", Path: name, Err: syscall.ENOENT}
	}
	return &mountFile{m: m, name: name, rel: r, f: f}, nil
}

// OpenUV opens a file of the mount as OpenFile; a host file as libuv does.
func (m *mountFS) OpenUV(name string, flag int, perm fs.FileMode) (File, error) {
	if _, in := m.rel(name); !in {
		f, err := OpenUV(m.base, name, flag, perm)
		return f, m.hostErr(name, err)
	}
	return m.OpenFile(name, flag, perm)
}

// OpenCRT opens a file of the mount for reading only, as OpenFile; a host file as the host's C
// runtime does.
func (m *mountFS) OpenCRT(name string, oflag, pmode int) (File, error) {
	if _, in := m.rel(name); !in {
		f, err := OpenCRT(m.base, name, oflag, pmode)
		return f, m.hostErr(name, err)
	}
	flag, ok := crtGoFlags(oflag)
	if !ok {
		return nil, &fs.PathError{Op: "open", Path: name, Err: WindowsError(87)}
	}
	if oflag&CRTTemporary != 0 {
		return nil, roErr("open", name)
	}
	return m.OpenFile(name, flag, 0)
}

func (m *mountFS) stat(name, r string) (fs.FileInfo, error) {
	fi, err := fs.Stat(m.fsys, r)
	if err != nil {
		return nil, &fs.PathError{Op: "stat", Path: name, Err: syscall.ENOENT}
	}
	return mountInfo{fi, r}, nil
}

func (m *mountFS) Stat(name string) (fs.FileInfo, error) {
	if r, ok := m.rel(name); ok {
		return m.stat(name, r)
	}
	fi, err := m.base.Stat(name)
	return fi, m.hostErr(name, err)
}

func (m *mountFS) Lstat(name string) (fs.FileInfo, error) {
	if r, ok := m.rel(name); ok {
		return m.stat(name, r)
	}
	if l, ok := m.base.(Lstater); ok {
		fi, err := l.Lstat(name)
		return fi, m.hostErr(name, err)
	}
	fi, err := m.base.Stat(name)
	return fi, m.hostErr(name, err)
}

// WatchPath watches a path outside the mount with base. The mount's files never change: a watch of
// one reports what base has at the same path, when it has a directory there whose entries the
// mount's join, and nothing otherwise.
func (m *mountFS) WatchPath(name string, recursive bool, events func(PathEvent)) (func(), error) {
	w, ok := m.base.(PathWatcher)
	if _, in := m.rel(name); in {
		if ok {
			if stop, err := w.WatchPath(name, recursive, events); err == nil {
				return stop, nil
			}
		}
		return func() {}, nil
	}
	if !ok {
		return nil, noSys("watch", name)
	}
	stop, err := w.WatchPath(name, recursive, events)
	return stop, m.hostErr(name, err)
}

func (m *mountFS) Statx(name string, follow bool) (fs.FileInfo, error) {
	if r, ok := m.rel(name); ok {
		return m.stat(name, r)
	}
	if s, ok := m.base.(Statxer); ok {
		fi, err := s.Statx(name, follow)
		return fi, m.hostErr(name, err)
	}
	if !follow {
		return m.Lstat(name)
	}
	fi, err := m.base.Stat(name)
	return fi, m.hostErr(name, err)
}

// readOnly fails with EROFS when name is in the mount; ok means it is not.
func (m *mountFS) readOnly(op string, names ...string) error {
	for _, n := range names {
		if _, in := m.rel(n); in {
			return roErr(op, n)
		}
	}
	return nil
}

func (m *mountFS) Mkdir(name string, perm fs.FileMode) error {
	if _, in := m.rel(name); in {
		return &fs.PathError{Op: "mkdir", Path: name, Err: syscall.EEXIST}
	}
	return m.base.Mkdir(name, perm)
}

func (m *mountFS) Remove(name string) error {
	if err := m.readOnly("remove", name); err != nil {
		return err
	}
	return m.base.Remove(name)
}

func (m *mountFS) Rename(oldname, newname string) error {
	if err := m.readOnly("rename", oldname, newname); err != nil {
		return err
	}
	return m.base.Rename(oldname, newname)
}

func (m *mountFS) Chmod(name string, mode fs.FileMode) error {
	if err := m.readOnly("chmod", name); err != nil {
		return err
	}
	return m.base.Chmod(name, mode)
}

func (m *mountFS) Chtimes(name string, atime, mtime time.Time) error {
	if err := m.readOnly("chtimes", name); err != nil {
		return err
	}
	return m.base.Chtimes(name, atime, mtime)
}

func (m *mountFS) Lutimes(name string, atime, mtime time.Time) error {
	if err := m.readOnly("lutimes", name); err != nil {
		return err
	}
	if l, ok := m.base.(Lutimeser); ok {
		return l.Lutimes(name, atime, mtime)
	}
	return noSys("lutimes", name)
}

func (m *mountFS) Unlink(name string) error {
	if err := m.readOnly("unlink", name); err != nil {
		return err
	}
	if u, ok := m.base.(Unlinker); ok {
		return u.Unlink(name)
	}
	return m.base.Remove(name)
}

func (m *mountFS) Rmdir(name string) error {
	if err := m.readOnly("rmdir", name); err != nil {
		return err
	}
	if u, ok := m.base.(Unlinker); ok {
		return u.Rmdir(name)
	}
	return m.base.Remove(name)
}

func (m *mountFS) Delete(name string) error {
	if err := m.readOnly("remove", name); err != nil {
		return err
	}
	if d, ok := m.base.(Deleter); ok {
		return d.Delete(name)
	}
	return m.base.Remove(name)
}

func (m *mountFS) Symlink(oldname, newname string) error {
	if _, in := m.rel(newname); in {
		return &fs.PathError{Op: "symlink", Path: newname, Err: syscall.EEXIST}
	}
	if s, ok := m.base.(Symlinker); ok {
		return s.Symlink(oldname, newname)
	}
	return noSys("symlink", newname)
}

func (m *mountFS) Readlink(name string) (string, error) {
	if _, in := m.rel(name); in {
		return "", &fs.PathError{Op: "readlink", Path: name, Err: syscall.EINVAL}
	}
	if s, ok := m.base.(Symlinker); ok {
		t, err := s.Readlink(name)
		return t, m.hostErr(name, err)
	}
	return "", noSys("readlink", name)
}

func (m *mountFS) Link(oldname, newname string) error {
	if err := m.readOnly("link", oldname, newname); err != nil {
		return err
	}
	if s, ok := m.base.(Symlinker); ok {
		return s.Link(oldname, newname)
	}
	return noSys("link", newname)
}

func (m *mountFS) Chown(name string, uid, gid int) error {
	if err := m.readOnly("chown", name); err != nil {
		return err
	}
	if c, ok := m.base.(Chowner); ok {
		return c.Chown(name, uid, gid)
	}
	return noSys("chown", name)
}

func (m *mountFS) Lchown(name string, uid, gid int) error {
	if err := m.readOnly("lchown", name); err != nil {
		return err
	}
	if c, ok := m.base.(Chowner); ok {
		return c.Lchown(name, uid, gid)
	}
	return noSys("lchown", name)
}

func (m *mountFS) Mkfifo(name string, mode uint32) error {
	if _, in := m.rel(name); in {
		return &fs.PathError{Op: "mkfifo", Path: name, Err: syscall.EEXIST}
	}
	if n, ok := m.base.(NodeMaker); ok {
		return n.Mkfifo(name, mode)
	}
	return noSys("mkfifo", name)
}

func (m *mountFS) Mknod(name string, mode uint32, dev uint64) error {
	if _, in := m.rel(name); in {
		return &fs.PathError{Op: "mknod", Path: name, Err: syscall.EEXIST}
	}
	if n, ok := m.base.(NodeMaker); ok {
		return n.Mknod(name, mode, dev)
	}
	return noSys("mknod", name)
}

// accessIn is access(2) of a file in the mount: it exists, it is readable, a directory is
// searchable, and nothing is writable.
func (m *mountFS) accessIn(name, r string, mode uint32) error {
	fi, err := m.stat(name, r)
	if err != nil {
		return err
	}
	switch {
	case mode&2 != 0:
		return roErr("access", name)
	case mode&1 != 0 && !fi.IsDir():
		return &fs.PathError{Op: "access", Path: name, Err: syscall.EACCES}
	}
	return nil
}

func (m *mountFS) Access(name string, mode uint32) error {
	if r, ok := m.rel(name); ok {
		return m.accessIn(name, r, mode)
	}
	if a, ok := m.base.(Accesser); ok {
		return m.hostErr(name, a.Access(name, mode))
	}
	fi, err := m.base.Stat(name)
	if err != nil {
		return m.hostErr(name, err)
	}
	// The mode bits, as a caller without Accesser checks them: any of owner, group or other.
	perm := uint32(fi.Mode().Perm())
	for _, bit := range []uint32{4, 2, 1} {
		if mode&bit != 0 && perm&(bit<<6|bit<<3|bit) == 0 {
			return &fs.PathError{Op: "access", Path: name, Err: syscall.EACCES}
		}
	}
	return nil
}

func (m *mountAtFS) AccessAt(name string, mode uint32, effective, follow bool) error {
	if r, ok := m.rel(name); ok {
		return m.accessIn(name, r, mode)
	}
	return m.hostErr(name, m.at.AccessAt(name, mode, effective, follow))
}

func (m *mountAtFS) ChmodAt(name string, mode uint32, follow bool) error {
	if err := m.readOnly("fchmodat", name); err != nil {
		return err
	}
	return m.at.ChmodAt(name, mode, follow)
}

func (m *mountAtFS) LinkAt(oldname, newname string, follow bool) error {
	if err := m.readOnly("linkat", oldname, newname); err != nil {
		return err
	}
	return m.at.LinkAt(oldname, newname, follow)
}

func (m *mountAtFS) UtimesAt(name string, times *[2]Timespec, follow bool) error {
	if err := m.readOnly("utimensat", name); err != nil {
		return err
	}
	return m.at.UtimesAt(name, times, follow)
}

func (m *mountFS) Chflags(name string, flags uint32, follow bool) error {
	if err := m.readOnly("chflags", name); err != nil {
		return err
	}
	if f, ok := m.base.(Flagser); ok {
		return f.Chflags(name, flags, follow)
	}
	return noSys("chflags", name)
}

func (m *mountFS) Truncate(name string, size int64) error {
	if err := m.readOnly("truncate", name); err != nil {
		return err
	}
	if t, ok := m.base.(Truncater); ok {
		return t.Truncate(name, size)
	}
	f, err := m.base.OpenFile(name, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Truncate(size)
}

func (m *mountFS) StatFS(name string) (FSStat, error) {
	if _, ok := m.rel(name); ok {
		// ST_RDONLY: a read-only file system of nothing free.
		return FSStat{Bsize: 4096, Frsize: 4096, Flag: 1, Namemax: 255, Fsid: mountDev}, nil
	}
	if s, ok := m.base.(StatFSer); ok {
		return s.StatFS(name)
	}
	return FSStat{}, noSys("statvfs", name)
}

// mountInfo is a FileInfo of the mount's: read-only modes, a fixed device and an inode from the
// path, the epoch for every time.
type mountInfo struct {
	fs.FileInfo
	rel string
}

func (fi mountInfo) Mode() fs.FileMode {
	if fi.FileInfo.IsDir() {
		return fs.ModeDir | 0o755
	}
	return 0o644
}

func (fi mountInfo) ModTime() time.Time { return time.Unix(0, 0) }

func (fi mountInfo) Sys() any {
	h := fnv.New64a()
	io.WriteString(h, fi.rel)
	mode := uint32(0o100644) // S_IFREG
	if fi.FileInfo.IsDir() {
		mode = 0o040755 // S_IFDIR
	}
	size := fi.FileInfo.Size()
	return &StatSys{Mode: mode, Dev: mountDev, Ino: h.Sum64() >> 1, Nlink: 1, Blksize: 4096, Blocks: (size + 511) / 512,
		Atime: time.Unix(0, 0), Ctime: time.Unix(0, 0)}
}

// mountFile is an open file or directory of the mount.
type mountFile struct {
	m        *mountFS
	name     string
	rel      string
	f        fs.File
	entries  []fs.DirEntry
	listed   bool
	position int
	// whole is a file's content, read the first time a positioned read or a seek needs it of a file
	// that cannot do one (a deflated archive entry): node reads files by position. read is how far
	// the reads before it went.
	whole *bytes.Reader
	read  int64
}

func (f *mountFile) Close() error { return f.f.Close() }

func (f *mountFile) Read(p []byte) (int, error) {
	if f.whole != nil {
		return f.whole.Read(p)
	}
	n, err := f.f.Read(p)
	f.read += int64(n)
	if err != nil && !errors.Is(err, io.EOF) {
		err = &fs.PathError{Op: "read", Path: f.name, Err: syscall.EISDIR}
	}
	return n, err
}

// content is f's whole content, positioned where its reads left off; EISDIR for a directory.
func (f *mountFile) content(op string) (*bytes.Reader, error) {
	if f.whole == nil {
		data, err := fs.ReadFile(f.m.fsys, f.rel)
		if err != nil {
			return nil, &fs.PathError{Op: op, Path: f.name, Err: syscall.EISDIR}
		}
		f.whole = bytes.NewReader(data)
		f.whole.Seek(f.read, io.SeekStart)
	}
	return f.whole, nil
}

func (f *mountFile) ReadAt(p []byte, off int64) (int, error) {
	if r, ok := f.f.(io.ReaderAt); ok && f.whole == nil {
		return r.ReadAt(p, off)
	}
	w, err := f.content("read")
	if err != nil {
		return 0, err
	}
	return w.ReadAt(p, off)
}

func (f *mountFile) Seek(off int64, whence int) (int64, error) {
	if s, ok := f.f.(io.Seeker); ok && f.whole == nil {
		return s.Seek(off, whence)
	}
	w, err := f.content("lseek")
	if err != nil {
		return 0, err
	}
	return w.Seek(off, whence)
}

func (f *mountFile) Write([]byte) (int, error) {
	return 0, &fs.PathError{Op: "write", Path: f.name, Err: syscall.EBADF}
}

func (f *mountFile) WriteAt([]byte, int64) (int, error) {
	return 0, &fs.PathError{Op: "write", Path: f.name, Err: syscall.EBADF}
}

func (f *mountFile) Name() string { return f.name }

func (f *mountFile) Stat() (fs.FileInfo, error) { return f.m.stat(f.name, f.rel) }

func (f *mountFile) Sync() error { return nil }

func (f *mountFile) Truncate(int64) error {
	return &fs.PathError{Op: "truncate", Path: f.name, Err: syscall.EINVAL}
}

// ReadDir lists the mount's entries in the directory, then those only the host has there.
func (f *mountFile) ReadDir(n int) ([]fs.DirEntry, error) {
	if !f.listed {
		f.listed = true
		es, err := fs.ReadDir(f.m.fsys, f.rel)
		if err != nil {
			return nil, &fs.PathError{Op: "readdirent", Path: f.name, Err: ErrNotDir}
		}
		seen := map[string]bool{}
		for _, e := range es {
			seen[e.Name()] = true
			f.entries = append(f.entries, mountEntry{e, f.rel})
		}
		if d, err := f.m.base.Open(f.name); err == nil {
			if host, err := d.ReadDir(-1); err == nil {
				sort.Slice(host, func(i, j int) bool { return host[i].Name() < host[j].Name() })
				for _, e := range host {
					if !seen[e.Name()] {
						f.entries = append(f.entries, e)
					}
				}
			}
			d.Close()
		}
	}
	rest := f.entries[f.position:]
	if n > 0 && len(rest) > n {
		rest = rest[:n]
	}
	f.position += len(rest)
	if n > 0 && len(rest) == 0 {
		return nil, io.EOF
	}
	return rest, nil
}

// mountEntry is a directory entry of the mount's, whose Info is a mountInfo.
type mountEntry struct {
	fs.DirEntry
	dir string
}

func (e mountEntry) Info() (fs.FileInfo, error) {
	fi, err := e.DirEntry.Info()
	if err != nil {
		return nil, err
	}
	return mountInfo{fi, path.Join(e.dir, e.DirEntry.Name())}, nil
}
