package unitcache

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	goruntime "runtime"
	"strconv"
	"sync"
	"time"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/bytecode"
)

// StaleAge is how long another build's subdirectory goes unused before a new build removes it.
const StaleAge = 7 * 24 * time.Hour

// maxPending bounds the units waiting for the writer; a unit past it waits for a later run.
const maxPending = 1024

// Dir is a Store over a directory of the host's file system: one file per unit in a subdirectory
// of this build (Root), written to a temporary name and renamed into place, so a reader sees a
// whole unit or none. Put hands the unit to a writer goroutine, and Get sees it before it is
// written; one the process exits before writing is compiled again next time.
type Dir struct {
	fs      hostos.Fs
	entropy io.Reader
	dir     string
	root    string

	secretOnce sync.Once
	secret     []byte

	mu      sync.Mutex
	idle    *sync.Cond
	pending map[Key][]byte
	order   []Key
	writing bool
	pruned  bool
}

var (
	dirsMu sync.Mutex
	dirs   = map[dirKey]*Dir{}
)

type dirKey struct {
	fs   hostos.Fs
	root string
}

// Open is the store over dir on h, "" being DefaultDir(h). Runtimes of one process that open the
// same directory of one file system share one Dir, whichever Host they hold; a file system whose
// type is not comparable gets a Dir of its own.
func Open(h *hostos.Host, dir string) *Dir {
	if dir == "" {
		dir = DefaultDir(h)
	}
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	d := &Dir{fs: h.FS, entropy: hostos.EntropyReader(h), dir: dir, root: filepath.Join(dir, BuildID(h)), pending: map[Key][]byte{}}
	d.idle = sync.NewCond(&d.mu)
	if !reflect.TypeOf(h.FS).Comparable() {
		return d
	}
	k := dirKey{h.FS, d.root}
	dirsMu.Lock()
	defer dirsMu.Unlock()
	if old, ok := dirs[k]; ok {
		return old
	}
	dirs[k] = d
	return d
}

// secretSize is the length of a Dir's secret.
const secretSize = 32

// Secret is the directory's sealing secret (see Sealer): the file "secret" beside the builds'
// subdirectories, only its owner may read, made on first use. Two processes that make it at once
// may each seal with their own until the next run, whose loads of the loser's units miss. nil when
// it can be neither read nor made: units are then verified.
func (d *Dir) Secret() []byte {
	d.secretOnce.Do(func() { d.secret = d.loadSecret() })
	return d.secret
}

func (d *Dir) loadSecret() []byte {
	p := filepath.Join(d.dir, "secret")
	if b := d.readSecret(p); b != nil {
		return b
	}
	if d.entropy == nil {
		return nil
	}
	b := make([]byte, secretSize)
	if _, err := io.ReadFull(d.entropy, b); err != nil {
		return nil
	}
	if err := d.MkdirRoot(); err != nil {
		return nil
	}
	tmp := p + "." + strconv.FormatInt(time.Now().UnixNano(), 36) + ".tmp"
	f, err := d.fs.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil
	}
	_, err = f.Write(b)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = d.fs.Rename(tmp, p)
	}
	if err != nil {
		d.fs.Remove(tmp)
		return nil
	}
	return d.readSecret(p)
}

func (d *Dir) readSecret(p string) []byte {
	f, err := d.fs.Open(p)
	if err != nil {
		return nil
	}
	defer f.Close()
	b := make([]byte, secretSize+1)
	if n, _ := io.ReadFull(f, b); n != secretSize {
		return nil
	}
	return b[:secretSize]
}

// Root is the directory this build's units are in.
func (d *Dir) Root() string { return d.root }

func (d *Dir) path(k Key) string { return filepath.Join(d.root, hex.EncodeToString(k[:])+".unit") }

// Get is the unit under k: one waiting for the writer, else the file.
func (d *Dir) Get(k Key) []byte {
	d.mu.Lock()
	b, ok := d.pending[k]
	d.mu.Unlock()
	if ok {
		return b
	}
	f, err := d.fs.Open(d.path(k))
	if err != nil {
		return nil
	}
	defer f.Close()
	b, err = io.ReadAll(f)
	if err != nil {
		return nil
	}
	return b
}

// Put queues the unit for the writer, which it starts when none runs.
func (d *Dir) Put(k Key, b []byte) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if _, ok := d.pending[k]; ok || len(d.order) >= maxPending {
		return
	}
	d.pending[k] = b
	d.order = append(d.order, k)
	if !d.writing {
		d.writing = true
		go d.writer()
	}
}

// PutSync writes the unit before it returns.
func (d *Dir) PutSync(k Key, b []byte) error {
	d.prune()
	return d.write(k, b)
}

// Flush waits for the queued units to be written.
func (d *Dir) Flush() {
	d.mu.Lock()
	for d.writing {
		d.idle.Wait()
	}
	d.mu.Unlock()
}

func (d *Dir) writer() {
	d.prune()
	for {
		d.mu.Lock()
		if len(d.order) == 0 {
			d.writing = false
			d.idle.Broadcast()
			d.mu.Unlock()
			return
		}
		k := d.order[0]
		d.order = d.order[1:]
		b := d.pending[k]
		d.mu.Unlock()
		d.write(k, b)
		d.mu.Lock()
		delete(d.pending, k)
		d.mu.Unlock()
	}
}

// write writes a unit. A cache that cannot be written only costs the next compile.
func (d *Dir) write(k Key, b []byte) error {
	if err := d.MkdirRoot(); err != nil {
		return err
	}
	final := d.path(k)
	tmp := final + "." + strconv.FormatInt(time.Now().UnixNano(), 36) + ".tmp"
	f, err := d.fs.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = d.fs.Rename(tmp, final)
	}
	if err != nil {
		d.fs.Remove(tmp)
	}
	return err
}

// MkdirRoot makes Root and the directories above it that are missing.
func (d *Dir) MkdirRoot() error {
	var missing []string
	for p := d.root; ; p = filepath.Dir(p) {
		if _, err := d.fs.Stat(p); err == nil {
			break
		}
		missing = append(missing, p)
		if filepath.Dir(p) == p {
			break
		}
	}
	for i := len(missing) - 1; i >= 0; i-- {
		if err := d.fs.Mkdir(missing[i], 0o755); err != nil && !os.IsExist(err) && hostos.Errno(err) != hostos.Errno(fs.ErrExist) {
			return err
		}
	}
	return nil
}

// prune removes, once per Dir, the subdirectories of builds unused for StaleAge.
func (d *Dir) prune() {
	d.mu.Lock()
	done := d.pruned
	d.pruned = true
	d.mu.Unlock()
	if done {
		return
	}
	top, err := d.fs.Open(d.dir)
	if err != nil {
		return
	}
	entries, err := top.ReadDir(-1)
	top.Close()
	if err != nil {
		return
	}
	for _, e := range entries {
		sub := filepath.Join(d.dir, e.Name())
		if !e.IsDir() || sub == d.root {
			continue
		}
		fi, err := e.Info()
		if err != nil || time.Since(fi.ModTime()) < StaleAge {
			continue
		}
		d.removeTree(sub)
	}
}

// removeTree removes the directory dir and all it holds (the units, and what an embedder keeps
// beside them: see js.Runtime.CompileCacheRoot), as far as it can.
func (d *Dir) removeTree(dir string) {
	if f, err := d.fs.Open(dir); err == nil {
		entries, err := f.ReadDir(-1)
		f.Close()
		if err != nil {
			return
		}
		for _, e := range entries {
			p := filepath.Join(dir, e.Name())
			if e.IsDir() {
				d.removeTree(p)
			} else {
				d.fs.Remove(p)
			}
		}
	}
	d.fs.Remove(dir)
}

// DefaultDir is where units are kept when no directory is named: warp/units in the user's cache
// directory, or warp-units in the temporary directory when there is none.
func DefaultDir(h *hostos.Host) string {
	if d := UserCacheDir(h); d != "" {
		return filepath.Join(d, "warp", "units")
	}
	return filepath.Join(h.TempDir(), "warp-units")
}

// UserCacheDir is os.UserCacheDir over h's environment, "" when it has none.
func UserCacheDir(h *hostos.Host) string {
	env := func(k string) string { v, _ := h.LookupEnv(k); return v }
	switch goruntime.GOOS {
	case "windows":
		return env("LocalAppData")
	case "darwin":
		if home := env("HOME"); home != "" {
			return filepath.Join(home, "Library", "Caches")
		}
	default:
		if d := env("XDG_CACHE_HOME"); filepath.IsAbs(d) {
			return d
		}
		if home := env("HOME"); filepath.IsAbs(home) {
			return filepath.Join(home, ".cache")
		}
	}
	return ""
}

// BuildID names this build: its executable (path, size and modification time, which a rebuild
// changes) and the bytecode fingerprint.
func BuildID(h *hostos.Host) string {
	sum := sha256.New()
	var n [8]byte
	binary.LittleEndian.PutUint64(n[:], bytecode.BuildFingerprint())
	sum.Write(n[:])
	a, ok := h.Proc.(hostos.Argver)
	if !ok {
		return hex.EncodeToString(sum.Sum(nil)[:12])
	}
	if exe, err := a.Executable(); err == nil {
		sum.Write([]byte(exe))
		if fi, err := h.FS.Stat(exe); err == nil {
			binary.LittleEndian.PutUint64(n[:], uint64(fi.Size()))
			sum.Write(n[:])
			binary.LittleEndian.PutUint64(n[:], uint64(fi.ModTime().UnixNano()))
			sum.Write(n[:])
		}
	}
	return hex.EncodeToString(sum.Sum(nil)[:12])
}
