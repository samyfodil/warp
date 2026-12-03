package runtime

import (
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/unitcache"
	"github.com/samyfodil/warp/internal/warpfile"
)

// Cached module code (CPython's __pycache__, PEP 3147, 552): an imported module's compiled code is
// named by a .pyc beside its source, found as importlib.util.cache_from_source finds it, and read
// back while its source's mtime and size, or its hash, still match. With a unit store
// (Options.UnitStore) the code is kept there and the .pyc is a stub naming its unit (marshal type
// 'C'); without one the .pyc holds the full unit ('c', what py_compile and compileall write too).
// The embedded standard library and the frozen modules have no directory to write to: their code
// is kept in the unit store when there is one, and at sys.pycache_prefix when that is set.

const (
	pycHeader    = 16
	pycHashBased = 1
	pycCheckHash = 2
)

// A pycSite is where one module's code is cached and what says the cache is current.
type pycSite struct {
	path        string
	src         string
	hashed      bool
	unchecked   bool // hash-based without check_source, as the .pyc it rewrites was
	mtime, size uint32
	hash        uint64 // the source's hash, once hashDone
	hashDone    bool
	mode        os.FileMode
}

var pycTmp atomic.Uint64

func (r *Runtime) rawMagic() uint64 {
	m := pycMagic()
	return uint64(binary.LittleEndian.Uint32([]byte{byte(m), byte(m >> 8), '\r', '\n'}))
}

// sysAttr is attribute name of the sys module, absent when it is not up or has none.
func (r *Runtime) sysAttr(name string) (Value, bool) {
	m, ok := r.modules["sys"]
	if !ok {
		return Value{}, false
	}
	return r.dictGetStr(r.moduleDict(m), name)
}

// pycPath is importlib.util.cache_from_source(file) with the optimization level -O sets; ok false
// when sys.implementation.cache_tag is None, where nothing is cached.
func (r *Runtime) pycPath(file string) (path string, ok bool) {
	tag := pycCacheTag()
	if impl, ok := r.sysAttr("implementation"); ok {
		v, err := r.getAttr(impl, "cache_tag")
		if err != nil {
			return "", false
		}
		if tag, ok = r.strValue(v); !ok {
			return "", false
		}
	}
	head, tail := filepath.Split(file)
	base := tail
	if i := strings.LastIndexByte(tail, '.'); i > 0 {
		base = tail[:i]
	}
	name := base + "." + tag
	if o := r.opts.Config.Flags.Optimize; o > 0 {
		name += fmt.Sprintf(".opt-%d", o)
	}
	name += ".pyc"
	if v, ok := r.sysAttr("pycache_prefix"); ok && v.Kind != model.KNone {
		if prefix, ok := r.strValue(v); ok && prefix != "" {
			// The source's directory made absolute, without a drive (X:) or its leading separators.
			seps := "/"
			if r.platform() == "windows" {
				seps = `\/`
			}
			isSep := func(i int) bool { return i < len(head) && strings.IndexByte(seps, head[i]) >= 0 }
			abs := isSep(0)
			if seps != "/" {
				abs = isSep(0) && isSep(1) || len(head) > 2 && head[1] == ':' && isSep(2)
			}
			if !abs {
				if wd, err := r.cwdPath(); err == nil {
					head = filepath.Join(wd, head)
				}
			}
			if len(head) > 1 && head[1] == ':' && !isSep(0) {
				head = head[2:]
			}
			return filepath.Join(prefix, strings.TrimLeft(head, seps), name), true
		}
	}
	return filepath.Join(head, "__pycache__", name), true
}

// pycSiteFor is where the code of the module file (a frozen module's <frozen name>) whose bytes
// are src is cached; nil when it is not.
func (r *Runtime) pycSiteFor(file, src string) *pycSite {
	if strings.HasPrefix(file, "<frozen ") {
		return nil
	}
	stdlib := r.inStdlib(file)
	if stdlib {
		if v, ok := r.sysAttr("pycache_prefix"); !ok || v.Kind == model.KNone {
			return nil
		}
	}
	path, ok := r.pycPath(file)
	if !ok {
		return nil
	}
	if stdlib {
		return r.hashSite(path, src)
	}
	st, err := r.hostOS().FS.Stat(r.resolve(file))
	if err != nil || !st.Mode().IsRegular() {
		return nil
	}
	return &pycSite{path: r.resolve(path), src: src, mtime: uint32(st.ModTime().Unix()), size: uint32(st.Size()), mode: (st.Mode().Perm() | 0o200) & 0o666}
}

func (r *Runtime) hashSite(path, src string) *pycSite {
	return &pycSite{path: path, src: src, hashed: true, mode: 0o644}
}

// sourceHash is _imp.source_hash of the site's source, computed once.
func (r *Runtime) sourceHash(s *pycSite) uint64 {
	if !s.hashDone {
		s.hash, s.hashDone = sipHash13(r.rawMagic(), 0, []byte(s.src)), true
	}
	return s.hash
}

// checkHash is whether a hash-based .pyc is checked against its source, its check_source flag
// being checked, under _imp.check_hash_based_pycs (--check-hash-based-pycs), read as
// SourceLoader.get_code reads it.
func (r *Runtime) checkHash(checked bool) bool {
	mode := r.opts.Config.CheckHashPycs
	if imp, ok := r.modules["_imp"]; ok {
		if v, ok := r.dictGetStr(r.moduleDict(imp), "check_hash_based_pycs"); ok {
			mode, _ = r.strValue(v)
		}
	}
	switch mode {
	case "always":
		return true
	case "never":
		return false
	}
	return checked
}

// readPyc is the code a current .pyc of the module file compiled with package pkg holds: a full
// unit (art), or for a stub the key of its unit in the unit store (stub true). Neither is a .pyc
// that is missing, stale, not warp's or for another package. A current .pyc whose payload is no
// code is the error marshal.loads raises for it, or ImportError, as from CPython's SourceLoader.
func (r *Runtime) readPyc(s *pycSite, file, pkg string) (art *bytecode.Artifact, key unitcache.Key, stub bool, err error) {
	f, err := r.hostOS().FS.Open(s.path)
	if err != nil {
		return nil, key, false, nil
	}
	defer f.Close()
	b, err := io.ReadAll(f)
	if err != nil || len(b) < pycHeader {
		return nil, key, false, nil
	}
	m := pycMagic()
	if b[0] != byte(m) || b[1] != byte(m>>8) || b[2] != '\r' || b[3] != '\n' {
		return nil, key, false, nil
	}
	flags := binary.LittleEndian.Uint32(b[4:])
	if flags&^(pycHashBased|pycCheckHash) != 0 {
		return nil, key, false, nil
	}
	// A hash-based .pyc is written again hash-based, keeping its check_source flag.
	if flags&pycHashBased != 0 {
		s.hashed, s.unchecked = true, flags&pycCheckHash == 0
	}
	switch {
	case flags&pycHashBased == 0:
		if s.hashed || binary.LittleEndian.Uint32(b[8:]) != s.mtime || binary.LittleEndian.Uint32(b[12:]) != s.size {
			return nil, key, false, nil
		}
	case r.checkHash(flags&pycCheckHash != 0) && binary.LittleEndian.Uint64(b[8:]) != r.sourceHash(s):
		return nil, key, false, nil
	}
	p := b[pycHeader:]
	if len(p) == 0 || p[0]&^0x80 != 'c' && p[0] != 'C' {
		return nil, key, false, r.badPyc(p, s.path, file, pkg)
	}
	if p[0]&^0x80 == 'C' {
		if len(p) < 1+len(key)+14 {
			return nil, key, false, nil
		}
		copy(key[:], p[1:])
		rest := p[1+len(key):]
		n := int(binary.LittleEndian.Uint32(rest[6:]))
		if binary.LittleEndian.Uint32(rest) != 0 || bytecode.Lang(binary.LittleEndian.Uint16(rest[4:])) != bytecode.LangPy || len(rest) < 14+n || string(rest[10:10+n]) != file {
			return nil, key, false, nil
		}
		if rest = rest[10+n:]; int(binary.LittleEndian.Uint32(rest)) != len(rest)-4 {
			return nil, key, false, nil
		}
		return nil, key, true, nil
	}
	if len(p) < 5 {
		return nil, key, false, r.badPyc(p, s.path, file, pkg)
	}
	n := int(binary.LittleEndian.Uint32(p[1:]))
	if n < 0 || len(p) < 5+n+8 {
		return nil, key, false, r.badPyc(p, s.path, file, pkg)
	}
	blob, rest := p[5:5+n], p[5+n:]
	if binary.LittleEndian.Uint32(rest) != 0 || binary.LittleEndian.Uint32(rest[4:]) != 0 {
		return nil, key, false, nil
	}
	// A unit without the package it was compiled for (py_compile, compileall: compile() code) resolves
	// its relative imports when they run, so it serves any package.
	if rest = rest[8:]; len(rest) > 0 && (len(rest) < 4 || int(binary.LittleEndian.Uint32(rest)) != len(pkg) || len(rest) != 4+len(pkg) || string(rest[4:]) != pkg) {
		return nil, key, false, nil
	}
	if art, err = warpfile.DecodeCode(blob); err != nil || art.Lang != bytecode.LangPy {
		return nil, key, false, r.badPyc(p, s.path, file, pkg)
	}
	// importlib's _fix_co_filename: the code reports the file it was loaded from (py_compile -d).
	art.SourceName = file
	return art, key, false, nil
}

// badPyc is the error of importing the module file from the current .pyc at path whose payload p
// holds no code: what marshal.loads raises for p, else ImportError naming the module.
func (r *Runtime) badPyc(p []byte, path, file, pkg string) error {
	if _, err := (&marshalR{r: r, in: string(p)}).value(); err != nil {
		return err
	}
	name := strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))
	switch {
	case name == "__init__":
		name = pkg
	case pkg != "":
		name = pkg + "." + name
	}
	return r.importErrPath("Non-code object in "+strRepr(path), name, path)
}

// fixCodeFile is CPython's update_compiled_module: the code of function fi's unit, loaded from a
// file whose name differs from the one it was compiled under, reports path, in its code objects
// made already and the ones made later.
func (r *Runtime) fixCodeFile(fi int, path string) error {
	u := r.unitOf(fi)
	if u.art == nil || u.art.SourceName == path || u == r.units[0] {
		return nil
	}
	art := *u.art
	art.SourceName = path
	u.art = &art
	v, err := r.newStr(path)
	if err != nil {
		return err
	}
	for i := range art.Funcs {
		c, ok := r.codeObjs[u.base+i]
		if !ok {
			continue
		}
		if rec := r.tbRecord(c); rec != 0 {
			r.setElem(rec, tbIndex["co_filename"], v)
		}
	}
	return nil
}

// pycStart is the 16-byte header of a .pyc at s.
func (r *Runtime) pycStart(s *pycSite, size int) []byte {
	out := make([]byte, pycHeader, pycHeader+size)
	m := pycMagic()
	out[0], out[1], out[2], out[3] = byte(m), byte(m>>8), '\r', '\n'
	if s.hashed {
		flags := uint32(pycHashBased | pycCheckHash)
		if s.unchecked {
			flags = pycHashBased
		}
		binary.LittleEndian.PutUint32(out[4:], flags)
		binary.LittleEndian.PutUint64(out[8:], r.sourceHash(s))
	} else {
		binary.LittleEndian.PutUint32(out[8:], s.mtime)
		binary.LittleEndian.PutUint32(out[12:], s.size)
	}
	return out
}

// writePyc caches art, the code of the module compiled with package pkg, as importlib's
// SourceLoader does: not under sys.dont_write_bytecode, and a failure to write is no error.
func (r *Runtime) writePyc(s *pycSite, art *bytecode.Artifact, pkg string) {
	if r.dontWriteBytecode() {
		return
	}
	blob, err := warpfile.EncodeCode(art)
	if err != nil {
		return
	}
	out := r.pycStart(s, len(blob)+len(pkg)+17)
	out = append(out, 'c'|0x80)
	out = binary.LittleEndian.AppendUint32(out, uint32(len(blob)))
	out = append(out, blob...)
	out = binary.LittleEndian.AppendUint32(out, 0)
	out = binary.LittleEndian.AppendUint32(out, 0)
	out = binary.LittleEndian.AppendUint32(out, uint32(len(pkg)))
	out = append(out, pkg...)
	r.writeAtomic(s.path, out, s.mode)
}

// writeStub writes a .pyc at s that names the unit stored under key, code of the module file
// compiled for package pkg.
func (r *Runtime) writeStub(s *pycSite, key unitcache.Key, file, pkg string) {
	r.writeAtomic(s.path, appendStub(r.pycStart(s, 1+len(key)+14+len(file)+len(pkg)), key, file, pkg), s.mode)
}

// appendStub appends the payload of a .pyc stub: marshal type 'C', the unit's key, function 0,
// the language, the module file and the package it was compiled for.
func appendStub(out []byte, key unitcache.Key, file, pkg string) []byte {
	out = append(out, 'C')
	out = append(out, key[:]...)
	out = binary.LittleEndian.AppendUint32(out, 0)
	out = binary.LittleEndian.AppendUint16(out, uint16(bytecode.LangPy))
	out = binary.LittleEndian.AppendUint32(out, uint32(len(file)))
	out = append(out, file...)
	out = binary.LittleEndian.AppendUint32(out, uint32(len(pkg)))
	return append(out, pkg...)
}

// An execUnit is a unit compile() compiled from a file and the spec it was compiled under.
type execUnit struct {
	spec unitcache.Spec
	art  *bytecode.Artifact
}

// stubPyc is the .pyc importlib's SourceLoader.get_code writes for the module file, data, kept
// in the unit store as the import statement keeps it: when data is the .pyc of the unit compile()
// last compiled from file, the unit goes into the store and the .pyc, its header kept, names it.
// Any other data, or no store, is data itself.
func (r *Runtime) stubPyc(file string, data Value) (Value, error) {
	st := r.opts.UnitStore
	eu, ok := r.lastExec[file]
	if st == nil || !ok || data.Kind != model.KBytes && data.Kind != model.KByteArray {
		return data, nil
	}
	b := r.bytesOf(data)
	if len(b) < pycHeader+5 || b[pycHeader]&^0x80 != 'c' {
		return data, nil
	}
	n := int(binary.LittleEndian.Uint32([]byte(b[pycHeader+1:])))
	p := b[pycHeader+5:]
	if n < 0 || len(p) != n+8 || p[n:] != "\x00\x00\x00\x00\x00\x00\x00\x00" {
		return data, nil
	}
	blob, err := warpfile.EncodeCode(eu.art)
	if err != nil || string(blob) != p[:n] {
		return data, nil
	}
	key, err := unitcache.SaveSync(st, eu.spec, eu.art)
	if err != nil {
		return data, nil
	}
	out := appendStub([]byte(b[:pycHeader]), key, file, "")
	return r.newBytesKind(data.Kind, string(out))
}

// dontWriteBytecode is sys.dont_write_bytecode (-B before sys is up): compiled code is not
// written anywhere.
func (r *Runtime) dontWriteBytecode() bool {
	v, ok := r.sysAttr("dont_write_bytecode")
	if !ok {
		return r.opts.Config.Flags.DontWriteBytecode != 0
	}
	t, err := r.truth(v)
	return err != nil || t
}

// writeAtomic is importlib's _write_atomic, with the directories it needs made as SourceLoader does.
func (r *Runtime) writeAtomic(path string, data []byte, mode os.FileMode) {
	fsys := r.hostOS().FS
	var missing []string
	for d := filepath.Dir(path); ; d = filepath.Dir(d) {
		if _, err := fsys.Stat(d); err == nil {
			break
		}
		missing = append(missing, d)
		if filepath.Dir(d) == d {
			break
		}
	}
	for i := len(missing) - 1; i >= 0; i-- {
		if err := fsys.Mkdir(missing[i], 0o777); err != nil {
			return
		}
	}
	tmp := fmt.Sprintf("%s.%d", path, pycTmp.Add(1))
	f, err := fsys.OpenFile(tmp, os.O_EXCL|os.O_CREATE|os.O_WRONLY, mode)
	if err != nil {
		return
	}
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = fsys.Rename(tmp, path)
	}
	if err != nil {
		fsys.Remove(tmp)
	}
}
