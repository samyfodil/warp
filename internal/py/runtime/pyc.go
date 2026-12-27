package runtime

import (
	"encoding/binary"
	"fmt"
	"hash/fnv"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/compiler"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/warpfile"
)

// A .pyc warp writes holds its own code (marshal's 'c' is a .warp artifact), which loads only into
// a build with the same container format, artifact format and Python compiler (docs/56 §7.95).
// pycStamp names the three and the .pyc payloads (pycFormat); the cache tag carries it, so builds
// keep apart in __pycache__, and so does the magic number, so a sourceless or zipped .pyc from
// another build reads as one of another version.
func pycStamp() uint64 {
	h := fnv.New64a()
	var b [32]byte
	binary.LittleEndian.PutUint64(b[:8], bytecode.BuildFingerprint())
	binary.LittleEndian.PutUint64(b[8:], compiler.Generation)
	binary.LittleEndian.PutUint64(b[16:], uint64(warpfile.Version))
	binary.LittleEndian.PutUint64(b[24:], pycFormat)
	h.Write(b[:])
	return h.Sum64()
}

// pycFormat is the version of what a .pyc warp writes holds: 2 adds the stub ('C'), 3 its package.
const pycFormat = 3

// pycCacheTag is sys.implementation.cache_tag.
func pycCacheTag() string { return fmt.Sprintf("warp-312-%08x", uint32(pycStamp())) }

// pycMagic is the magic number's 16-bit word, above every CPython's (3.12 is 3531).
func pycMagic() uint16 { return 0x8000 | uint16(pycStamp()>>32)&0x7fff }

// installPycMagic sets importlib's MAGIC_NUMBER and _RAW_MAGIC_NUMBER to warp's once
// _frozen_importlib_external is up, before anything reads them; CPython's file keeps its literal.
func (r *Runtime) installPycMagic() error {
	ext, err := r.importModule("_frozen_importlib_external")
	if err != nil {
		return err
	}
	m := pycMagic()
	word := []byte{byte(m), byte(m >> 8), '\r', '\n'}
	b, err := r.newBytes(string(word))
	if err != nil {
		return err
	}
	if err := r.dictSetStr(r.moduleDict(ext), "MAGIC_NUMBER", b); err != nil {
		return err
	}
	if err := r.dictSetStr(r.moduleDict(ext), "_RAW_MAGIC_NUMBER", Int(int64(binary.LittleEndian.Uint32(word)))); err != nil {
		return err
	}
	return r.installCacheBytecode(ext)
}

// cacheBytecodeSrc is SourceFileLoader._cache_bytecode as CPython has it, with the .pyc it is
// given passed through stubPyc, so the modules importlib's SourceLoader.get_code compiles keep
// their code in the unit store as the import statement's do. It is made in a closure over the
// builtin that calls stubPyc, which no module holds.
const cacheBytecodeSrc = `def _make(stub_pyc):
    def _cache_bytecode(self, source_path, bytecode_path, data):
        # Adapt between the two APIs
        mode = _calc_mode(source_path)
        return self.set_data(bytecode_path, stub_pyc(source_path, data), _mode=mode)
    return _cache_bytecode
`

var stubPycID int

func lazyInit77() {
	stubPycID = len(builtins)
	builtins = append(builtins, builtin{name: "_stub_pyc", fn: func(r *Runtime, args []Value) (Value, error) {
		if err := arity("_stub_pyc", args, 2, 2); err != nil {
			return Value{}, err
		}
		file, ok := r.strValue(args[0])
		if !ok {
			return args[1], nil
		}
		return r.stubPyc(file, args[1])
	}})
}

// installCacheBytecode puts the _cache_bytecode of cacheBytecodeSrc on ext's SourceFileLoader,
// compiled in ext's globals.
func (r *Runtime) installCacheBytecode(ext Value) error {
	cls, ok := r.dictGetStr(r.moduleDict(ext), "SourceFileLoader")
	if !ok {
		return nil
	}
	u, err := r.compileSource(cacheBytecodeSrc, "<frozen importlib._bootstrap_external>", compiler.ModeExec, "")
	if err != nil {
		return err
	}
	ns, err := r.newDict()
	if err != nil {
		return err
	}
	g := r.moduleDict(ext)
	if _, err := r.runCode(u.base, g, globalsValue(g), ns, Value{}); err != nil {
		return err
	}
	mk, ok := r.dictGetStr(mem.Ref(ns.Payload), "_make")
	if !ok {
		return raise("SystemError", "_cache_bytecode not made")
	}
	fn, err := r.call(mk, []Value{{Kind: model.KBuiltin, Payload: uint64(stubPycID)}})
	if err != nil {
		return err
	}
	q, err := r.newStr("SourceFileLoader._cache_bytecode")
	if err != nil {
		return err
	}
	if err := r.setAttr(fn, "__qualname__", q); err != nil {
		return err
	}
	return r.setAttr(cls, "_cache_bytecode", fn)
}

func init() { lazyInits = append(lazyInits, lazyInit77) }
