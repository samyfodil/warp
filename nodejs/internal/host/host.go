// Package host is a Node.js runtime's view of its host (docs/57): the hostos.Host the engine was
// given (js.WithHost), the program's descriptor table over the host's files, and its working
// directory. Every module that touches the system goes through it.
package host

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
)

// start is the process's reference time: the high-resolution clock (process.hrtime,
// performance.now) counts from it, as node's counts from an arbitrary point in the past.
var (
	start     = time.Now()
	startMono = hostos.Monotonic()
)

// Hrtime is the high-resolution monotonic clock in nanoseconds (uv_hrtime): the engine's own,
// which on Windows is the performance counter libuv reads, where Go's moves in steps of up to
// milliseconds.
func Hrtime() int64 { return hostos.Monotonic() - startMono }

// StartTime is the wall-clock time the clock starts from (performance.timeOrigin).
func StartTime() time.Time { return start }

// State is one runtime's host state. Its methods lock, since asynchronous operations use it from
// their worker goroutines.
type State struct {
	Host *hostos.Host
	// CompileCache keeps the units of the user's modules once module.enableCompileCache (or
	// NODE_COMPILE_CACHE) enabled it; node's own modules stay in the runtime's.
	CompileCache *js.CompileCache
	p            *process
	fdOwner      *State // whose CloseAll closes what this runtime opens: itself, when nil
	tracks       bool   // a thread's that closes what it opened (Thread)
}

// process is what the runtimes of one process's threads (a worker's and its parent's) share: the
// descriptor table, the working directory and the title.
type process struct {
	mu     sync.Mutex
	fds    map[int]*FD
	cwd    string
	title  string
	titled bool
}

// FD is an open descriptor: the host's file, whether it was opened O_APPEND (a positioned write
// then appends, as it does on Linux), and whether the process had it when the program started (a
// standard stream, or one the host inherited): the embedding process's, which CloseAll leaves open.
type FD struct {
	File      hostos.File
	Append    bool
	Inherited bool
	owner     *State // whose CloseAll closes it
}

type stateKey struct{}

// Thread is the engine option that gives a runtime of another of s's process's threads (a
// worker's), over host h, its state: s's descriptors and working directory. With track, or when s
// tracks its own, the descriptors it opens are its own, closed when it is (node's
// trackUnmanagedFds); else they stay open for s's runtime to close.
func (s *State) Thread(h *hostos.Host, track bool) js.Option {
	t := &State{Host: h, p: s.p, tracks: track || s.tracks}
	if !t.tracks {
		t.fdOwner = s.owner()
	}
	return js.WithData(stateKey{}, t)
}

func (s *State) owner() *State {
	if s.fdOwner != nil {
		return s.fdOwner
	}
	return s
}

// Of is r's state, made at first use. Descriptors 0, 1 and 2 are the embedding process's standard
// streams, and those the host inherited (hostos.Inheritor) keep their numbers; the program's other
// descriptors number what it opened through the host, the lowest free number first, as the C
// library and libuv number them.
func Of(r *js.Runtime) *State {
	if s, ok := r.Data(stateKey{}).(*State); ok {
		return s
	}
	s := ForHost(r.Host())
	r.SetData(stateKey{}, s)
	return s
}

// ForHost is the state of a program over h before it has a runtime (node's work before any
// JavaScript runs), with Of's descriptors.
func ForHost(h *hostos.Host) *State {
	s := &State{Host: h, p: &process{fds: map[int]*FD{
		0: {File: os.Stdin, Inherited: true},
		1: {File: os.Stdout, Inherited: true},
		2: {File: os.Stderr, Inherited: true},
	}}}
	if in, ok := h.Proc.(hostos.Inheritor); ok {
		for _, d := range in.Inherited() {
			s.p.fds[d.Fd] = &FD{File: d.File, Append: d.Append, Inherited: true}
		}
	}
	return s
}

// Cwd is the working directory: the host process's at first, then what Chdir set.
func (s *State) Cwd() (string, error) {
	s.p.mu.Lock()
	defer s.p.mu.Unlock()
	if s.p.cwd == "" {
		wd, err := s.Host.Proc.Getwd()
		if err != nil {
			return "", err
		}
		s.p.cwd = wd
	}
	return s.p.cwd, nil
}

// Chdir makes dir, which must be a directory on the host, the working directory.
func (s *State) Chdir(dir string) error {
	p, err := s.Abs(dir)
	if err != nil {
		return err
	}
	fi, err := s.Host.FS.Stat(p)
	if err != nil {
		return err
	}
	if !fi.IsDir() {
		return hostos.ErrNotDir
	}
	s.p.mu.Lock()
	s.p.cwd = p
	s.p.mu.Unlock()
	return nil
}

// Title is the process's title, process.title: what SetTitle last made it, or def while no thread
// set one.
func (s *State) Title(def string) string {
	s.p.mu.Lock()
	defer s.p.mu.Unlock()
	if !s.p.titled {
		return def
	}
	return s.p.title
}

// SetTitle makes t the process's title, and the host's for the process when it shows one
// (hostos.Titler), as uv_set_process_title does.
func (s *State) SetTitle(t string) {
	s.p.mu.Lock()
	defer s.p.mu.Unlock()
	s.p.title, s.p.titled = t, true
	if h, ok := s.Host.Proc.(hostos.Titler); ok {
		h.SetProcessTitle(t)
	}
}

// Abs is path resolved against the working directory: the name the host's file system takes.
func (s *State) Abs(path string) (string, error) {
	if filepath.IsAbs(path) {
		return filepath.Clean(path), nil
	}
	wd, err := s.Cwd()
	if err != nil {
		return "", err
	}
	if runtime.GOOS == "windows" {
		// A rooted path is on the working directory's drive; a drive-relative one ("C:a") is
		// against that drive's working directory: the working directory's own, else the one the
		// environment remembers for it ("=C:"), else its root.
		vol := filepath.VolumeName(path)
		switch {
		case vol == "" && path != "" && (path[0] == '\\' || path[0] == '/'):
			return filepath.Clean(filepath.VolumeName(wd) + path), nil
		case vol != "" && !strings.EqualFold(vol, filepath.VolumeName(wd)):
			dir, ok := s.Host.LookupEnv("=" + strings.ToUpper(vol))
			if !ok || !strings.EqualFold(filepath.VolumeName(dir), vol) {
				dir = vol + `\`
			}
			return filepath.Join(dir, path[len(vol):]), nil
		case vol != "":
			path = path[len(vol):]
		}
	}
	return filepath.Join(wd, path), nil
}

// NamespacedPath is node's ToNamespacedPath: on Windows an absolute path, or a UNC one, in its long
// form (\\?\); on Unix the path as it is.
func (s *State) NamespacedPath(p string) string {
	if runtime.GOOS != "windows" {
		return p
	}
	abs, err := s.Abs(p)
	switch {
	case err != nil || len(abs) <= 2:
	case abs[0] == '\\' && abs[1] == '\\' && abs[2] != '?' && abs[2] != '.':
		return `\\?\UNC\` + abs[2:]
	case ('A' <= abs[0] && abs[0] <= 'Z' || 'a' <= abs[0] && abs[0] <= 'z') && abs[1] == ':' && abs[2] == '\\':
		return `\\?\` + abs
	}
	return p
}

// ErrorPath is a path as node's UVException shows it: on Windows StringFromPath of the namespaced
// path, which takes the \\?\ off again; on Unix the path as it was given.
func (s *State) ErrorPath(p string) string {
	if runtime.GOOS != "windows" || p == "" {
		return p
	}
	n := s.NamespacedPath(p)
	if rest, ok := strings.CutPrefix(n, `\\?\UNC\`); ok {
		return `\\` + rest
	}
	return strings.TrimPrefix(n, `\\?\`)
}

// Open opens path on the host as libuv does and gives it the lowest free descriptor.
func (s *State) Open(path string, flags int, perm os.FileMode) (int, error) {
	p, err := s.Abs(path)
	if err != nil {
		return 0, err
	}
	f, err := hostos.OpenUV(s.Host.FS, p, flags, perm)
	if err != nil {
		return 0, err
	}
	return s.Install(f, flags&os.O_APPEND != 0), nil
}

// Install gives host file f the lowest free descriptor.
func (s *State) Install(f hostos.File, append bool) int {
	s.p.mu.Lock()
	defer s.p.mu.Unlock()
	fd := 0
	for s.p.fds[fd] != nil {
		fd++
	}
	s.p.fds[fd] = &FD{File: f, Append: append, owner: s.owner()}
	return fd
}

// Get is descriptor fd; EBADF when it is not open.
func (s *State) Get(fd int) (*FD, error) {
	s.p.mu.Lock()
	defer s.p.mu.Unlock()
	if d := s.p.fds[fd]; d != nil {
		return d, nil
	}
	return nil, syscall.EBADF
}

// Close closes descriptor fd.
func (s *State) Close(fd int) error {
	s.p.mu.Lock()
	d := s.p.fds[fd]
	delete(s.p.fds, fd)
	s.p.mu.Unlock()
	if d == nil {
		return syscall.EBADF
	}
	return d.File.Close()
}

// CloseAll closes every descriptor this runtime opened, as its process's exit closes them, or a
// worker's exit those it opened (node's trackUnmanagedFds); the embedding process's (the standard
// streams, the inherited) stay open.
func (s *State) CloseAll() {
	var open []hostos.File
	s.p.mu.Lock()
	for fd, d := range s.p.fds {
		if d.owner == s {
			open = append(open, d.File)
			delete(s.p.fds, fd)
		}
	}
	s.p.mu.Unlock()
	for _, f := range open {
		f.Close()
	}
}

// HostFd is the host's own descriptor under program descriptor fd, for the capabilities that take
// one (hostos.FdTimer, FdOwner, FdStatxer); false for a file the host gave without one.
func (d *FD) HostFd() (int, bool) {
	if f, ok := d.File.(hostos.Fder); ok {
		return int(f.Fd()), true
	}
	return 0, false
}

// ReadEntropy fills p from the host's entropy (hostos.Entropy); an error when the host gives none.
func ReadEntropy(r *js.Runtime, p []byte) error {
	e, ok := Of(r).Host.Proc.(hostos.Entropy)
	if !ok {
		return errNoEntropy
	}
	return e.ReadEntropy(p)
}

var errNoEntropy = errors.New("the host gives no entropy source")
