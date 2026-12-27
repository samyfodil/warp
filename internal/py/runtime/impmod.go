package runtime

import (
	"encoding/binary"
	"math/bits"
	"sort"
	"strings"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/py/stdlib"
)

// _imp is CPython's Python/import.c module (docs/56 §7.55), for CPython's importlib, vendored over
// it. A program's compiled-in Python modules are what CPython calls frozen modules: code built into
// the program, which FrozenImporter finds with find_frozen and runs with get_frozen_object and
// exec. The Go modules are its built-in modules. Nothing loads from a file: that needs compiling
// Python at run time.

const pkCodeFn = "\x00PyCodeFn"

// moduleCode is the code object of compiled-in module idx, which exec runs in a module's dict.
func (r *Runtime) moduleCode(idx int) (Value, error) { return r.codeObject(r.pyModuleFunc[idx]) }

// codeModule is the compiled-in module whose body code c is, ok false for any other value.
func (r *Runtime) codeModule(c Value) (int, bool) {
	fi, ok := r.codeFunc(c)
	if !ok || fi >= len(r.art.PyFuncs) || r.art.PyFuncs[fi].Module == "" {
		return 0, false
	}
	idx, ok := r.pyModules[r.art.PyFuncs[fi].Module]
	return idx, ok && r.pyModuleFunc[idx] == fi
}

// execModule runs compiled-in module idx's body with globals as its namespace: the module in
// sys.modules whose dict that is, or a module made around it.
func (r *Runtime) execModule(idx int, globals Value) error {
	if globals.Kind != model.KDict {
		return raise("TypeError", "exec() globals must be a dict, not %s", r.typeName(globals))
	}
	var m Value
	if r.sysModules != 0 {
		_, mods := r.dictRecords(r.sysModules)
		for _, x := range mods {
			if x.Kind == model.KModule && r.moduleDictValue(x) == globals {
				m = x
				break
			}
		}
	}
	if m.Kind == 0 {
		name := r.pyFunc(r.pyModuleFunc[idx]).Module
		n, err := r.newStr(name)
		if err != nil {
			return err
		}
		if m, err = r.newModuleObj(n, globals); err != nil {
			return err
		}
	}
	r.setModule(r.pyFunc(r.pyModuleFunc[idx]).Module, m)
	if pf := r.pyFunc(r.pyModuleFunc[idx]); pf.Source != "" {
		f, err := r.newStr(pf.File)
		if err != nil {
			return err
		}
		if err := r.dictSetStr(mem.Ref(globals.Payload), "__file__", f); err != nil {
			return err
		}
	}
	body, err := r.newFunctionIn(r.pyModuleFunc[idx], 0, mem.Ref(globals.Payload))
	if err != nil {
		return err
	}
	_, err = r.call(body, nil)
	return err
}

// frozenArg is the frozen module a name argument names.
func (r *Runtime) frozenArg(v Value, fn string) (frozenMod, bool, error) {
	name, isStr := r.strValue(v)
	if !isStr {
		return frozenMod{}, false, raise("TypeError", "%s() argument must be str, not %s", fn, r.typeName(v))
	}
	f, ok := r.frozenModule(name)
	return f, ok, nil
}

// sipHash13 is CPython's _Py_KeyedHash: SipHash-1-3 with the key as k0 and zero as k1.
func sipHash13(k0, k1 uint64, src []byte) uint64 {
	v0, v1, v2, v3 := k0^0x736f6d6570736575, k1^0x646f72616e646f6d, k0^0x6c7967656e657261, k1^0x7465646279746573
	round := func() {
		v0 += v1
		v1 = bits.RotateLeft64(v1, 13) ^ v0
		v0 = bits.RotateLeft64(v0, 32)
		v2 += v3
		v3 = bits.RotateLeft64(v3, 16) ^ v2
		v0 += v3
		v3 = bits.RotateLeft64(v3, 21) ^ v0
		v2 += v1
		v1 = bits.RotateLeft64(v1, 17) ^ v2
		v2 = bits.RotateLeft64(v2, 32)
	}
	n := len(src)
	for len(src) >= 8 {
		m := binary.LittleEndian.Uint64(src)
		v3 ^= m
		round()
		v0 ^= m
		src = src[8:]
	}
	var last [8]byte
	copy(last[:], src)
	last[7] = byte(n)
	m := binary.LittleEndian.Uint64(last[:])
	v3 ^= m
	round()
	v0 ^= m
	v2 ^= 0xff
	round()
	round()
	round()
	return v0 ^ v1 ^ v2 ^ v3
}

func lazyInit26() {
	impFn := func(name string, lo, hi int, fn func(r *Runtime, args []Value) (Value, error)) {
		modFn("_imp", name, func(r *Runtime, args []Value) (Value, error) {
			if err := arity(name, args, lo, hi); err != nil {
				return Value{}, err
			}
			return fn(r, args)
		})
	}
	impFn("acquire_lock", 0, 0, func(r *Runtime, args []Value) (Value, error) {
		return None, r.acquireImportLock()
	})
	impFn("release_lock", 0, 0, func(r *Runtime, args []Value) (Value, error) {
		if r.importLockOwner != r.cur {
			return Value{}, raise("RuntimeError", "not holding the import lock")
		}
		r.importLockLevel--
		if r.importLockLevel == 0 {
			r.importLockOwner = nil
			close(r.importLockFree)
		}
		return None, nil
	})
	impFn("lock_held", 0, 0, func(r *Runtime, args []Value) (Value, error) { return Bool(r.importLockOwner != nil), nil })
	impFn("is_builtin", 1, 1, func(r *Runtime, args []Value) (Value, error) {
		name, ok := r.strValue(args[0])
		if !ok {
			return Value{}, raise("TypeError", "is_builtin() argument must be str, not %s", r.typeName(args[0]))
		}
		switch {
		case name == "sys" || name == "builtins":
			// CPython's answer for the modules that cannot be initialized again.
			return Int(-1), nil
		case strings.Contains(name, "."):
			// An embedding may give a package's submodules as built-in modules, as CPython's
			// inittab may hold dotted names.
			if _, ok := r.opts.Modules[name]; ok {
				return Int(1), nil
			}
			return Int(0), nil
		}
		if _, ok := r.goModule(name); ok {
			return Int(1), nil
		}
		return Int(0), nil
	})
	impFn("create_builtin", 1, 1, func(r *Runtime, args []Value) (Value, error) {
		nv, err := r.getAttr(args[0], "name")
		if err != nil {
			return Value{}, err
		}
		name, ok := r.strValue(nv)
		if !ok {
			return Value{}, raise("TypeError", "name must be string, not %s", r.typeName(nv))
		}
		if _, ok := r.goModule(name); !ok && name != "builtins" {
			return None, nil
		}
		return r.importModule(name)
	})
	impFn("exec_builtin", 1, 1, func(r *Runtime, args []Value) (Value, error) { return Int(0), nil })
	// is_frozen answers for the stdlib modules frozen into the program, which have no file, as
	// CPython's; find_frozen and get_frozen_object serve every compiled-in module, so importlib loads
	// a program's own modules too.
	impFn("is_frozen", 1, 1, func(r *Runtime, args []Value) (Value, error) {
		f, ok, err := r.frozenArg(args[0], "is_frozen")
		return Bool(ok && f.stdlib), err
	})
	impFn("is_frozen_package", 1, 1, func(r *Runtime, args []Value) (Value, error) {
		f, ok, err := r.frozenArg(args[0], "is_frozen_package")
		if err != nil || !ok {
			if err == nil {
				err = raise("ImportError", "No such frozen object named %s", r.repr(args[0]))
			}
			return Value{}, err
		}
		return Bool(f.pkg), nil
	})
	modKw("_imp", "find_frozen", []string{"withdata"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		if err := arity("find_frozen", args, 1, 1); err != nil {
			return Value{}, err
		}
		f, ok, err := r.frozenArg(args[0], "find_frozen")
		if err != nil || !ok {
			return None, err
		}
		// The origname FrozenImporter makes __file__ of under sys._stdlib_dir: none for a module
		// compiled in from the program's files or for code that has no file.
		orig := None
		if f.orig != "" {
			if orig, err = r.newStr(f.orig); err != nil {
				return Value{}, err
			}
		}
		return r.newTuple([]Value{None, Bool(f.pkg), orig})
	})
	impFn("get_frozen_object", 1, 2, func(r *Runtime, args []Value) (Value, error) {
		f, ok, err := r.frozenArg(args[0], "get_frozen_object")
		if err != nil || !ok {
			if err == nil {
				err = raise("ImportError", "No such frozen object named %s", r.repr(args[0]))
			}
			return Value{}, err
		}
		fi, err := r.frozenCode(f)
		if err != nil {
			return Value{}, err
		}
		return r.codeObject(fi)
	})
	impFn("init_frozen", 1, 1, func(r *Runtime, args []Value) (Value, error) {
		_, ok, err := r.frozenArg(args[0], "init_frozen")
		if err != nil || !ok {
			return None, err
		}
		return r.importModule(r.m.ReadString(mem.Ref(args[0].Payload)))
	})
	impFn("_frozen_module_names", 0, 0, func(r *Runtime, args []Value) (Value, error) {
		names := stdlib.FrozenNames()
		for n := range r.pyModules {
			if _, _, ok := stdlib.Frozen(n); !ok {
				names = append(names, n)
			}
		}
		sort.Strings(names)
		vals := make([]Value, len(names))
		for i, n := range names {
			v, err := r.newStr(n)
			if err != nil {
				return Value{}, err
			}
			vals[i] = r.held(v)
		}
		return r.newList(vals)
	})
	impFn("extension_suffixes", 0, 0, func(r *Runtime, args []Value) (Value, error) { return r.newList(nil) })
	impFn("_fix_co_filename", 2, 2, func(r *Runtime, args []Value) (Value, error) {
		fi, ok := r.codeFunc(args[0])
		if !ok {
			return Value{}, raise("TypeError", "_fix_co_filename() argument 1 must be code, not %s", r.typeName(args[0]))
		}
		path, ok := r.strValue(args[1])
		if !ok {
			return Value{}, raise("TypeError", "_fix_co_filename() argument 2 must be str, not %s", r.typeName(args[1]))
		}
		return None, r.fixCodeFile(fi, path)
	})
	impFn("_override_frozen_modules_for_tests", 1, 1, func(r *Runtime, args []Value) (Value, error) { return None, nil })
	impFn("_override_multi_interp_extensions_check", 1, 1, func(r *Runtime, args []Value) (Value, error) {
		old := r.multiInterpCheck
		n, err := r.clinicInt(args[0])
		if err != nil {
			return Value{}, err
		}
		r.multiInterpCheck = int64(n)
		return Int(old), nil
	})
	modKw("_imp", "source_hash", []string{"key", "source"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		key, err := r.clinicLong(kwOr(kw, args, 0, "key", Value{}))
		if err != nil {
			return Value{}, err
		}
		src, err := r.bytesArg(kwOr(kw, args, 1, "source", Value{}))
		if err != nil {
			return Value{}, err
		}
		var out [8]byte
		binary.LittleEndian.PutUint64(out[:], sipHash13(uint64(key), 0, []byte(src)))
		return r.newBytes(string(out[:]))
	})
	spec("_imp").consts = func(r *Runtime) ([]moduleConst, error) {
		mode := r.opts.Config.CheckHashPycs
		if mode == "" {
			mode = "default"
		}
		v, err := r.newStr(mode)
		if err != nil {
			return nil, err
		}
		return []moduleConst{{"check_hash_based_pycs", v}}, nil
	}
}

// acquireImportLock is _PyImport_AcquireLock: again by the thread that holds it, else once the
// holder lets it go, waited for without the GIL.
func (r *Runtime) acquireImportLock() error {
	for r.importLockOwner != nil && r.importLockOwner != r.cur {
		free, t := r.importLockFree, r.cur
		r.releaseGIL()
		<-free
		if err := r.takeGIL(t); err != nil {
			return err
		}
	}
	if r.importLockOwner == r.cur {
		r.importLockLevel++
		return nil
	}
	r.importLockOwner, r.importLockLevel = r.cur, 1
	r.importLockFree = make(chan struct{})
	return nil
}

func init() { lazyInits = append(lazyInits, lazyInit26) }
