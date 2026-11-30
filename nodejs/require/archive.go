package require

import (
	"io/fs"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/samyfodil/warp/archive"
	"github.com/samyfodil/warp/js"
)

// ArchiveCompiled is the JavaScript units of a as the Compiled of a Registry whose runtime's host
// has a's SourceFS mounted at mount, an absolute path: a file under mount is the archive's.
func ArchiveCompiled(a *archive.Archive, mount string) *ArchiveFiles {
	return &ArchiveFiles{a: a, mount: filepath.Clean(mount), progs: map[string]*js.Program{}}
}

// ArchiveFiles is an archive's files for a runtime: its units' stored programs and its tree.
type ArchiveFiles struct {
	a     *archive.Archive
	mount string
	mu    sync.Mutex
	progs map[string]*js.Program
}

// rel is path's name in the archive, ok when it is under the mount.
func (c *ArchiveFiles) rel(path string) (string, bool) {
	r, err := filepath.Rel(c.mount, filepath.Clean(path))
	if err != nil || r == "." || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
		return "", false
	}
	return filepath.ToSlash(r), true
}

func (c *ArchiveFiles) unit(path string) (archive.UnitInfo, string, bool) {
	r, ok := c.rel(path)
	if !ok {
		return archive.UnitInfo{}, "", false
	}
	u, ok := c.a.Manifest().Units[r]
	return u, r, ok && u.Lang == "js"
}

func (c *ArchiveFiles) Program(path string) (*js.Program, error) {
	_, r, ok := c.unit(path)
	if !ok {
		return nil, nil
	}
	return c.program(r)
}

// program is the stored program of the unit named r.
func (c *ArchiveFiles) program(r string) (*js.Program, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if p, ok := c.progs[r]; ok {
		return p, nil
	}
	data, _, err := c.a.Unit(r)
	if err != nil {
		return nil, err
	}
	p, err := js.LoadProgram(data)
	if err != nil {
		return nil, err
	}
	c.progs[r] = p
	return p, nil
}

func (c *ArchiveFiles) Format(path string) (string, bool) {
	u, _, ok := c.unit(path)
	switch {
	case !ok:
		return "", false
	case u.Kind == "module":
		return fmtModule, true
	}
	return fmtCommonJS, true
}

func (c *ArchiveFiles) CJSExports(path string) ([]string, []string, bool) {
	u, _, ok := c.unit(path)
	if !ok || u.Kind == "module" {
		return nil, nil, false
	}
	return u.Exports, u.Reexports, true
}

func (c *ArchiveFiles) Contains(path string) bool {
	r, ok := c.rel(path)
	if !ok {
		return false
	}
	_, err := fs.Stat(c.a.FS(), r)
	return err == nil
}

// SourceFS is the archive's tree as a program reads it: a JavaScript unit reads as its source, the
// text its stored program was compiled from. node's loaders read a module's source and compile it,
// and the compile takes the stored program instead when the source is the unit's (CompiledFor), as
// V8 consumes a code cache.
func (c *ArchiveFiles) SourceFS() fs.FS { return sourceFS{c} }

type sourceFS struct{ c *ArchiveFiles }

func (s sourceFS) Open(name string) (fs.File, error) {
	f, err := s.c.a.FS().Open(name)
	if err != nil {
		return nil, err
	}
	if u, ok := s.c.a.Manifest().Units[name]; !ok || u.Lang != "js" {
		return f, nil
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	p, err := s.c.program(name)
	if err != nil {
		return nil, &fs.PathError{Op: "open", Path: name, Err: err}
	}
	src := p.Source()
	return &sourceFile{Reader: strings.NewReader(src), info: sourceInfo{fi, int64(len(src))}}, nil
}

type sourceFile struct {
	*strings.Reader
	info sourceInfo
}

func (f *sourceFile) Stat() (fs.FileInfo, error) { return f.info, nil }
func (f *sourceFile) Close() error               { return nil }

type sourceInfo struct {
	fi   fs.FileInfo
	size int64
}

func (i sourceInfo) Name() string       { return i.fi.Name() }
func (i sourceInfo) Size() int64        { return i.size }
func (i sourceInfo) Mode() fs.FileMode  { return i.fi.Mode() }
func (i sourceInfo) ModTime() time.Time { return i.fi.ModTime() }
func (i sourceInfo) IsDir() bool        { return false }
func (i sourceInfo) Sys() any           { return nil }
