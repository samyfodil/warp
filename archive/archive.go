// Package archive reads and writes the warp archive (docs/61): a zip of a project's modules, each
// compiled to bytecode, its resource files and a manifest naming the entry point.
//
// A compiled module is stored, not deflated, under its source path plus the unit extension (.wjs or
// .wpy); a resource is stored under its own path. The manifest is warp.json at the root. Open checks
// every name, the limits and the build fingerprint before any entry is read, and FS presents the
// archive as a read-only tree in which a unit appears under its source name.
package archive

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/samyfodil/warp/internal/bytecode"
)

// Version is the archive format this build writes and reads (the manifest's "warp").
const Version = 1

// ManifestName is the manifest's entry name.
const ManifestName = "warp.json"

// UnitExt is the extension a compiled module of each language is stored under.
var UnitExt = map[string]string{"js": ".wjs", "py": ".wpy"}

// Manifest is warp.json.
type Manifest struct {
	Warp        int                 `json:"warp"`
	Fingerprint string              `json:"fingerprint"`
	Entry       string              `json:"entry"`
	Sealed      bool                `json:"sealed"`
	Units       map[string]UnitInfo `json:"units"`
	Limits      Limits              `json:"limits"`
}

// UnitInfo describes one compiled module, keyed by its source path in Manifest.Units.
type UnitInfo struct {
	Lang string `json:"lang"`           // "js" or "py"
	Kind string `json:"kind,omitempty"` // a JS unit's: "module" (ES) or "script" (CommonJS)
	// Exports and Reexports are what cjs-module-lexer found in a CommonJS unit's source: the names an
	// ES module importing it sees, without the source.
	Exports   []string `json:"exports,omitempty"`
	Reexports []string `json:"reexports,omitempty"`
}

// Limits are the archive's own counts, checked against its directory before anything is read.
type Limits struct {
	Files int   `json:"files"`
	Bytes int64 `json:"bytes"`
}

// Fingerprint names the bytecode this build writes and reads: an archive opens only under the build
// that wrote it, as a single unit does.
func Fingerprint() string {
	return fmt.Sprintf("%016x", bytecode.BuildFingerprint())
}

// Errors of Open, each matched with errors.Is.
var (
	ErrFormat       = errors.New("archive: not a warp archive")
	ErrVersion      = errors.New("archive: written by another build")
	ErrName         = errors.New("archive: invalid entry name")
	ErrLimit        = errors.New("archive: over its limits")
	ErrNotExist     = fs.ErrNotExist
	errStoredOnly   = errors.New("a compiled module is stored, not compressed")
	errSizeMismatch = errors.New("entry sizes disagree")
)

// Options bound what Open accepts, whatever the manifest claims. Zero values take the defaults.
type Options struct {
	MaxFiles int   // default 100,000 entries
	MaxBytes int64 // default 4 GiB uncompressed
}

// Archive is an open warp archive.
type Archive struct {
	r        *zip.Reader
	closer   io.Closer
	manifest Manifest
	files    map[string]*zip.File // every entry but the manifest, by name
	units    map[string]*zip.File // every compiled module, by source path

	mu   sync.Mutex
	data map[string][]byte // units read so far
}

// ValidName reports whether name is an entry name an archive may hold: a slash-separated relative
// path of non-empty components, none of them "." or "..", with no backslash and no NUL.
func ValidName(name string) bool {
	if name == "" || strings.ContainsAny(name, "\\\x00") || strings.HasPrefix(name, "/") {
		return false
	}
	for _, c := range strings.Split(name, "/") {
		if c == "" || c == "." || c == ".." {
			return false
		}
	}
	return true
}

// Open opens the archive at path.
func Open(path string, opts Options) (*Archive, error) {
	z, err := zip.OpenReader(path)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrFormat, err)
	}
	a, err := newArchive(&z.Reader, opts)
	if err != nil {
		z.Close()
		return nil, err
	}
	a.closer = z
	return a, nil
}

// OpenReader opens the archive in r, size bytes long.
func OpenReader(r io.ReaderAt, size int64, opts Options) (*Archive, error) {
	z, err := zip.NewReader(r, size)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrFormat, err)
	}
	return newArchive(z, opts)
}

func newArchive(z *zip.Reader, opts Options) (*Archive, error) {
	if opts.MaxFiles <= 0 {
		opts.MaxFiles = 100_000
	}
	if opts.MaxBytes <= 0 {
		opts.MaxBytes = 4 << 30
	}
	if len(z.File) > opts.MaxFiles {
		return nil, fmt.Errorf("%w: %d entries", ErrLimit, len(z.File))
	}
	a := &Archive{r: z, files: map[string]*zip.File{}, units: map[string]*zip.File{}, data: map[string][]byte{}}
	var total uint64
	var man *zip.File
	for _, f := range z.File {
		if !ValidName(f.Name) {
			return nil, fmt.Errorf("%w: %q", ErrName, f.Name)
		}
		if !f.Mode().IsRegular() {
			return nil, fmt.Errorf("%w: %q is not a regular file", ErrName, f.Name)
		}
		if _, dup := a.files[f.Name]; dup || (f.Name == ManifestName && man != nil) {
			return nil, fmt.Errorf("%w: %q twice", ErrName, f.Name)
		}
		total += f.UncompressedSize64
		if total > uint64(opts.MaxBytes) {
			return nil, fmt.Errorf("%w: more than %d bytes", ErrLimit, opts.MaxBytes)
		}
		if f.Name == ManifestName {
			man = f
			continue
		}
		a.files[f.Name] = f
	}
	if man == nil {
		return nil, fmt.Errorf("%w: no %s", ErrFormat, ManifestName)
	}
	b, err := readAll(man, 1<<24)
	if err != nil {
		return nil, fmt.Errorf("%w: %s: %w", ErrFormat, ManifestName, err)
	}
	if err := json.Unmarshal(b, &a.manifest); err != nil {
		return nil, fmt.Errorf("%w: %s: %w", ErrFormat, ManifestName, err)
	}
	m := &a.manifest
	switch {
	case m.Warp != Version:
		return nil, fmt.Errorf("%w: format %d, this build reads %d", ErrVersion, m.Warp, Version)
	case m.Fingerprint != Fingerprint():
		return nil, fmt.Errorf("%w: fingerprint %s, this build's %s", ErrVersion, m.Fingerprint, Fingerprint())
	case len(z.File) > m.Limits.Files || total > uint64(m.Limits.Bytes):
		return nil, fmt.Errorf("%w: %d entries and %d bytes, the manifest says %d and %d", ErrLimit, len(z.File), total, m.Limits.Files, m.Limits.Bytes)
	}
	if _, ok := m.Units[m.Entry]; !ok {
		return nil, fmt.Errorf("%w: the entry %q is not a unit", ErrFormat, m.Entry)
	}
	for src, u := range m.Units {
		ext, ok := UnitExt[u.Lang]
		if !ValidName(src) || !ok {
			return nil, fmt.Errorf("%w: unit %q (%q)", ErrName, src, u.Lang)
		}
		f, ok := a.files[src+ext]
		if !ok {
			return nil, fmt.Errorf("%w: unit %q has no entry %q", ErrFormat, src, src+ext)
		}
		if f.Method != zip.Store {
			return nil, fmt.Errorf("%w: %q: %w", ErrFormat, f.Name, errStoredOnly)
		}
		if _, clash := a.files[src]; clash {
			return nil, fmt.Errorf("%w: %q is both a unit and a resource", ErrName, src)
		}
		a.units[src] = f
	}
	for name := range a.files {
		for _, ext := range UnitExt {
			if src, ok := strings.CutSuffix(name, ext); ok && a.units[src] == nil {
				return nil, fmt.Errorf("%w: %q is not in the manifest", ErrFormat, name)
			}
		}
	}
	return a, nil
}

// readAll reads f whole, refusing more than its directory size or max: the stored size bounds what
// inflating it may produce.
func readAll(f *zip.File, max uint64) ([]byte, error) {
	if f.UncompressedSize64 > max {
		return nil, ErrLimit
	}
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	b, err := io.ReadAll(io.LimitReader(rc, int64(f.UncompressedSize64)+1))
	if err != nil {
		return nil, err
	}
	if uint64(len(b)) != f.UncompressedSize64 {
		return nil, errSizeMismatch
	}
	return b, nil
}

// Close releases the file Open opened.
func (a *Archive) Close() error {
	if a.closer != nil {
		return a.closer.Close()
	}
	return nil
}

// Manifest is the archive's manifest.
func (a *Archive) Manifest() Manifest { return a.manifest }

// Unit is the compiled module of source path src: the bytes -o writes for that file, for the
// language's decoder. ErrNotExist when src is not a unit.
func (a *Archive) Unit(src string) ([]byte, UnitInfo, error) {
	f, ok := a.units[src]
	if !ok {
		return nil, UnitInfo{}, &fs.PathError{Op: "unit", Path: src, Err: ErrNotExist}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if b, ok := a.data[src]; ok {
		return b, a.manifest.Units[src], nil
	}
	b, err := readAll(f, f.UncompressedSize64)
	if err != nil {
		return nil, UnitInfo{}, fmt.Errorf("archive: %s: %w", f.Name, err)
	}
	a.data[src] = b
	return b, a.manifest.Units[src], nil
}

// FS is the archive as a read-only tree: resources under their names and units under their source
// names (reading one gives its compiled bytes), with the directories their names imply. The
// manifest is not in it.
func (a *Archive) FS() fs.FS { return archiveFS{a} }

type archiveFS struct{ a *Archive }

func (t archiveFS) Open(name string) (fs.File, error) {
	if name == "." {
		return &dirFile{a: t.a, name: "."}, nil
	}
	if !ValidName(name) {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrInvalid}
	}
	if f, ok := t.a.units[name]; ok {
		return &entryFile{f: f, name: path.Base(name)}, nil
	}
	if f, ok := t.a.files[name]; ok && !t.isUnitEntry(name) {
		return &entryFile{f: f, name: path.Base(name)}, nil
	}
	if t.isDir(name) {
		return &dirFile{a: t.a, name: name}, nil
	}
	return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
}

func (t archiveFS) isUnitEntry(name string) bool {
	for _, ext := range UnitExt {
		if src, ok := strings.CutSuffix(name, ext); ok && t.a.units[src] != nil {
			return true
		}
	}
	return false
}

func (t archiveFS) isDir(name string) bool {
	p := name + "/"
	for n := range t.a.files {
		if strings.HasPrefix(n, p) {
			return true
		}
	}
	return false
}

// entries lists dir's children, units under their source names.
func (t archiveFS) entries(dir string) []fs.DirEntry {
	p := ""
	if dir != "." {
		p = dir + "/"
	}
	seen := map[string]fs.DirEntry{}
	add := func(name string, f *zip.File) {
		rest, ok := strings.CutPrefix(name, p)
		if !ok {
			return
		}
		if first, _, sub := strings.Cut(rest, "/"); sub {
			seen[first] = fs.FileInfoToDirEntry(dirInfo(first))
		} else {
			seen[rest] = fs.FileInfoToDirEntry(entryInfo{f, rest})
		}
	}
	for src, f := range t.a.units {
		add(src, f)
	}
	for name, f := range t.a.files {
		if !t.isUnitEntry(name) {
			add(name, f)
		}
	}
	out := make([]fs.DirEntry, 0, len(seen))
	for _, e := range seen {
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name() < out[j].Name() })
	return out
}

type entryInfo struct {
	f    *zip.File
	name string
}

func (i entryInfo) Name() string       { return i.name }
func (i entryInfo) Size() int64        { return int64(i.f.UncompressedSize64) }
func (i entryInfo) Mode() fs.FileMode  { return 0o444 }
func (i entryInfo) ModTime() time.Time { return time.Time{} }
func (i entryInfo) IsDir() bool        { return false }
func (i entryInfo) Sys() any           { return nil }

type dirInfo string

func (d dirInfo) Name() string       { return string(d) }
func (d dirInfo) Size() int64        { return 0 }
func (d dirInfo) Mode() fs.FileMode  { return fs.ModeDir | 0o555 }
func (d dirInfo) ModTime() time.Time { return time.Time{} }
func (d dirInfo) IsDir() bool        { return true }
func (d dirInfo) Sys() any           { return nil }

type entryFile struct {
	f    *zip.File
	name string
	r    io.ReadCloser
	n    uint64
}

func (e *entryFile) Stat() (fs.FileInfo, error) { return entryInfo{e.f, e.name}, nil }

func (e *entryFile) Read(p []byte) (int, error) {
	if e.r == nil {
		r, err := e.f.Open()
		if err != nil {
			return 0, err
		}
		e.r = r
	}
	if e.n >= e.f.UncompressedSize64 {
		// At the directory's size the entry must end: anything more it would inflate to, or an error
		// the zip reader reports for it, refuses the read.
		var one [1]byte
		if k, err := e.r.Read(one[:]); k > 0 || err != io.EOF {
			return 0, errSizeMismatch
		}
		return 0, io.EOF
	}
	if rest := e.f.UncompressedSize64 - e.n; uint64(len(p)) > rest {
		p = p[:rest]
	}
	k, err := e.r.Read(p)
	e.n += uint64(k)
	if err == io.EOF && e.n < e.f.UncompressedSize64 {
		err = io.ErrUnexpectedEOF
	}
	return k, err
}

func (e *entryFile) Close() error {
	if e.r != nil {
		return e.r.Close()
	}
	return nil
}

type dirFile struct {
	a    *Archive
	name string
	rest []fs.DirEntry // what ReadDir has not returned yet, nil before the first call
	read bool
}

func (d *dirFile) Stat() (fs.FileInfo, error) { return dirInfo(path.Base(d.name)), nil }
func (d *dirFile) Read([]byte) (int, error) {
	return 0, &fs.PathError{Op: "read", Path: d.name, Err: errors.New("is a directory")}
}
func (d *dirFile) Close() error { return nil }
func (d *dirFile) ReadDir(n int) ([]fs.DirEntry, error) {
	if !d.read {
		d.rest, d.read = archiveFS{d.a}.entries(d.name), true
	}
	if n <= 0 {
		es := d.rest
		d.rest = nil
		return es, nil
	}
	if len(d.rest) == 0 {
		return nil, io.EOF
	}
	k := min(n, len(d.rest))
	es := d.rest[:k]
	d.rest = d.rest[k:]
	return es, nil
}

// Writer builds an archive in memory and writes it, deterministically, on Close.
type Writer struct {
	w        io.Writer
	manifest Manifest
	entries  map[string][]byte
	stored   map[string]bool
}

// NewWriter starts an archive whose entry point is the unit at source path entry.
func NewWriter(w io.Writer, entry string, sealed bool) *Writer {
	return &Writer{w: w, manifest: Manifest{Warp: Version, Fingerprint: Fingerprint(), Entry: entry, Sealed: sealed,
		Units: map[string]UnitInfo{}}, entries: map[string][]byte{}, stored: map[string]bool{}}
}

// AddUnit adds the compiled module of source path src.
func (w *Writer) AddUnit(src string, info UnitInfo, data []byte) error {
	ext, ok := UnitExt[info.Lang]
	if !ok {
		return fmt.Errorf("archive: unit %q: language %q", src, info.Lang)
	}
	if err := w.add(src+ext, data); err != nil {
		return err
	}
	w.manifest.Units[src] = info
	w.stored[src+ext] = true
	return nil
}

// AddResource adds the file name.
func (w *Writer) AddResource(name string, data []byte) error { return w.add(name, data) }

func (w *Writer) add(name string, data []byte) error {
	if !ValidName(name) || name == ManifestName {
		return fmt.Errorf("%w: %q", ErrName, name)
	}
	if _, dup := w.entries[name]; dup {
		return fmt.Errorf("%w: %q twice", ErrName, name)
	}
	w.entries[name] = data
	return nil
}

// Close writes the archive: the manifest first, then every entry by name, with no timestamps.
func (w *Writer) Close() error {
	if _, ok := w.manifest.Units[w.manifest.Entry]; !ok {
		return fmt.Errorf("archive: the entry %q is not a unit", w.manifest.Entry)
	}
	for src := range w.manifest.Units {
		if _, clash := w.entries[src]; clash {
			return fmt.Errorf("%w: %q is both a unit and a resource", ErrName, src)
		}
	}
	names := make([]string, 0, len(w.entries))
	var total int64
	for n, b := range w.entries {
		names = append(names, n)
		total += int64(len(b))
	}
	sort.Strings(names)
	m := w.manifest
	m.Limits = Limits{Files: len(names) + 1}
	// The manifest's own size counts toward the byte limit, and its size depends on the limit's
	// digits: settle it by growing the claim until it covers itself.
	var mb []byte
	for claim := total; ; {
		m.Limits.Bytes = claim
		b, err := json.MarshalIndent(m, "", "  ")
		if err != nil {
			return err
		}
		if total+int64(len(b)) <= claim {
			mb = b
			break
		}
		claim = total + int64(len(b))
	}
	z := zip.NewWriter(w.w)
	write := func(name string, data []byte, method uint16) error {
		f, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: method})
		if err != nil {
			return err
		}
		_, err = io.Copy(f, bytes.NewReader(data))
		return err
	}
	if err := write(ManifestName, mb, zip.Deflate); err != nil {
		return err
	}
	for _, n := range names {
		method := uint16(zip.Deflate)
		if w.stored[n] {
			method = zip.Store
		}
		if err := write(n, w.entries[n], method); err != nil {
			return err
		}
	}
	return z.Close()
}
