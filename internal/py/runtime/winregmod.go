package runtime

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math/big"
	"syscall"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/wtf8"
)

// The winreg module (PC/winreg.c): the Windows registry, over the host's hostos.Registry. A program
// whose platform is Windows has it, as its standard library imports it at startup; a host that
// grants no registry refuses each call with ENOSYS.
//
// A PyHKEY keeps its handle in its state record. One holding an open handle is in r.hostHeld, so
// that the handle is closed when the object dies (PyHKEY_deallocFunc), whichever way it dies.

const hkeyCls = "winreg.PyHKEY"

// The registry's numbers winreg.c uses (winreg.h, winerror.h); the predefined keys are HKEY
// pointers, sign-extended from their LONG values.
const (
	hkeyClassesRoot     = 0xFFFFFFFF80000000
	hkeyPerformanceData = 0xFFFFFFFF80000004

	regNone        = 0
	regSZ          = 1
	regExpandSZ    = 2
	regBinary      = 3
	regDWORD       = 4
	regMultiSZ     = 7
	regQWORD       = 11
	keyQueryValue  = 1
	keySetValue    = 2
	keyRead        = 0x20019
	keyWrite       = 0x20006
	keyWow64Key64  = 0x100
	errFileMissing = 2
	errBadHandle   = 6
	errBadData     = 13
)

var winregConsts = []struct {
	name string
	v    int64
}{
	{"KEY_QUERY_VALUE", 1}, {"KEY_SET_VALUE", 2}, {"KEY_CREATE_SUB_KEY", 4}, {"KEY_ENUMERATE_SUB_KEYS", 8},
	{"KEY_NOTIFY", 16}, {"KEY_CREATE_LINK", 32}, {"KEY_READ", keyRead}, {"KEY_WRITE", keyWrite},
	{"KEY_EXECUTE", keyRead}, {"KEY_ALL_ACCESS", 0xF003F}, {"KEY_WOW64_64KEY", keyWow64Key64}, {"KEY_WOW64_32KEY", 0x200},
	{"REG_OPTION_RESERVED", 0}, {"REG_OPTION_NON_VOLATILE", 0}, {"REG_OPTION_VOLATILE", 1}, {"REG_OPTION_CREATE_LINK", 2},
	{"REG_OPTION_BACKUP_RESTORE", 4}, {"REG_OPTION_OPEN_LINK", 8}, {"REG_LEGAL_OPTION", 31}, {"REG_CREATED_NEW_KEY", 1},
	{"REG_OPENED_EXISTING_KEY", 2}, {"REG_WHOLE_HIVE_VOLATILE", 1}, {"REG_REFRESH_HIVE", 2}, {"REG_NO_LAZY_FLUSH", 4},
	{"REG_NOTIFY_CHANGE_NAME", 1}, {"REG_NOTIFY_CHANGE_ATTRIBUTES", 2}, {"REG_NOTIFY_CHANGE_LAST_SET", 4},
	{"REG_NOTIFY_CHANGE_SECURITY", 8}, {"REG_LEGAL_CHANGE_FILTER", 0x1000000F}, {"REG_NONE", regNone}, {"REG_SZ", regSZ},
	{"REG_EXPAND_SZ", regExpandSZ}, {"REG_BINARY", regBinary}, {"REG_DWORD", regDWORD}, {"REG_DWORD_LITTLE_ENDIAN", regDWORD},
	{"REG_DWORD_BIG_ENDIAN", 5}, {"REG_QWORD", regQWORD}, {"REG_QWORD_LITTLE_ENDIAN", regQWORD}, {"REG_LINK", 6},
	{"REG_MULTI_SZ", regMultiSZ}, {"REG_RESOURCE_LIST", 8}, {"REG_FULL_RESOURCE_DESCRIPTOR", 9},
	{"REG_RESOURCE_REQUIREMENTS_LIST", 10},
}

// registry is the host's registry; ENOSYS when it grants none.
func (r *Runtime) registry() (hostos.Registry, error) {
	reg, ok := hostCap[hostos.Registry](r)
	if !ok {
		return nil, syscall.ENOSYS
	}
	return reg, nil
}

// hkeyOf is PyHKEY_AsHKEY: the handle of a PyHKEY, of an int (PyLong_AsVoidPtr), or none (0) for
// None where noneOK.
func (r *Runtime) hkeyOf(v Value, noneOK bool) (uintptr, error) {
	if v.Kind == model.KNone {
		if !noneOK {
			return 0, raise("TypeError", "None is not a valid HKEY in this context")
		}
		return 0, nil
	}
	if st, k, ok := r.ioKind(v); ok && k == ioHKEY {
		return uintptr(r.ioInt(st, 0)), nil
	}
	u := r.unwrap(v)
	if !isIntLike(u) {
		return 0, raise("TypeError", "The object is not a PyHKEY object")
	}
	n := r.bigOf(u)
	if n.Sign() < 0 && !n.IsInt64() || n.Sign() >= 0 && !n.IsUint64() {
		return 0, raise("OverflowError", "int too big to convert")
	}
	if n.Sign() < 0 {
		return uintptr(n.Int64()), nil
	}
	return uintptr(n.Uint64()), nil
}

// newHKEY is PyHKEY_FromHKEY: a PyHKEY holding h.
func (r *Runtime) newHKEY(h uintptr) (Value, error) {
	obj, err := r.ioNew(r.hostClasses[hkeyCls], ioHKEY, rawInt(int64(h)))
	if err != nil {
		return Value{}, err
	}
	if h != 0 {
		r.holdHost(mem.Ref(obj.Payload), hkeyHeld{})
	}
	return obj, nil
}

// hkeyDetach takes the handle out of PyHKEY obj, which then holds none.
func (r *Runtime) hkeyDetach(obj mem.Ref) uintptr {
	delete(r.hostHeld, obj)
	cell, off, ok := r.privateEntry(obj, pkIOState)
	if !ok {
		return 0
	}
	st := mem.Ref(r.heap.EntryRaw(cell, off).Pair()[1])
	h := uintptr(r.ioInt(st, 0))
	r.ioSetInt(st, 0, 0)
	return h
}

// hkeyHeld is a PyHKEY's open handle, which the PyHKEY closes when it dies, as PyHKEY_deallocFunc
// does: what the close returns goes nowhere.
type hkeyHeld struct{}

func (hkeyHeld) release(r *Runtime, obj mem.Ref) {
	if h := r.hkeyDetach(obj); h != 0 {
		if reg, err := r.registry(); err == nil {
			reg.RegCloseKey(h)
		}
	}
}

// hkeyClose is PyHKEY_Close: a PyHKEY lets go of its handle, then the handle is closed.
func (r *Runtime) hkeyClose(v Value) error {
	h, err := r.hkeyOf(v, true)
	if err != nil {
		return err
	}
	if _, k, ok := r.ioKind(v); ok && k == ioHKEY {
		r.hkeyDetach(mem.Ref(v.Payload))
	}
	if h == 0 {
		return nil
	}
	reg, err := r.registry()
	if err == nil {
		err = reg.RegCloseKey(h)
	}
	if err != nil {
		return r.osErr(err)
	}
	return nil
}

// regStr is a Py_UNICODE argument: a str without NUL (PyUnicode_AsWideCharString), or nil for None
// where noneOK; arg names it in the TypeError ("argument 2", "argument 'sub_key'", "argument").
func (r *Runtime) regStr(fname, arg string, v Value, noneOK bool) (*string, error) {
	if v.Kind == model.KNone && noneOK {
		return nil, nil
	}
	s, ok := r.strValue(v)
	if !ok {
		want := "str"
		if noneOK {
			want = "str or None"
		}
		return nil, raise("TypeError", "%s() %s must be %s, not %s", fname, arg, want, r.argTypeName(v))
	}
	for i := 0; i < len(s); i++ {
		if s[i] == 0 {
			return nil, raise("ValueError", "embedded null character")
		}
	}
	return &s, nil
}

// regText is a registry string as a Python str: UTF-16 up to its first NUL (wcsnlen).
func (r *Runtime) regText(units []uint16) (Value, error) {
	for i, u := range units {
		if u == 0 {
			units = units[:i]
			break
		}
	}
	return r.newStr(wtf8.Encode(units))
}

func regUnits(data []byte) []uint16 {
	u := make([]uint16, len(data)/2)
	for i := range u {
		u[i] = binary.LittleEndian.Uint16(data[2*i:])
	}
	return u
}

func appendUnits(b []byte, s string) []byte {
	for _, u := range wtf8.Decode(s) {
		b = binary.LittleEndian.AppendUint16(b, u)
	}
	return b
}

// optStr is a "u" audit argument: the str, None for none.
func (r *Runtime) optStr(s *string) (Value, error) {
	if s == nil {
		return None, nil
	}
	return r.newStr(*s)
}

// auditKey raises audit event ev with a key's handle (Py_ssize_t), a str or None, and the rest.
func (r *Runtime) auditKey(ev string, key uintptr, s *string, rest ...Value) error {
	if len(r.auditHooks) == 0 {
		return nil
	}
	sv, err := r.optStr(s)
	if err != nil {
		return err
	}
	return r.audit(ev, append([]Value{Int(int64(key)), sv}, rest...))
}

// regData is Py2Reg: value as registry data of type typ, false (with no error) where it is not
// of the type's kind.
func (r *Runtime) regData(v Value, typ uint32) ([]byte, bool, error) {
	u := r.unwrap(v)
	switch typ {
	case regDWORD, regQWORD:
		if v.Kind != model.KNone && !isIntLike(u) {
			return nil, false, nil
		}
		var n uint64
		if v.Kind != model.KNone {
			b := r.bigOf(u)
			switch {
			case typ == regDWORD:
				var err error
				if n, err = r.asULong(v); err != nil {
					return nil, false, err
				}
			case b.Sign() < 0:
				return nil, false, raise("OverflowError", "can't convert negative int to unsigned")
			case !b.IsUint64():
				return nil, false, raise("OverflowError", "int too big to convert")
			default:
				n = b.Uint64()
			}
		}
		if typ == regDWORD {
			return binary.LittleEndian.AppendUint32(nil, uint32(n)), true, nil
		}
		return binary.LittleEndian.AppendUint64(nil, n), true, nil
	case regSZ, regExpandSZ:
		if v.Kind == model.KNone {
			return []byte{0, 0}, true, nil
		}
		s, ok := r.strValue(v)
		if !ok {
			return nil, false, nil
		}
		return append(appendUnits(nil, s), 0, 0), true, nil
	case regMultiSZ:
		var b []byte
		if v.Kind != model.KNone {
			if u.Kind != model.KList {
				return nil, false, nil
			}
			for _, it := range r.listItemsCopy(mem.Ref(u.Payload)) {
				s, ok := r.strValue(it)
				if !ok {
					return nil, false, nil
				}
				b = append(appendUnits(b, s), 0, 0)
			}
		}
		return append(b, 0, 0), true, nil
	}
	if v.Kind == model.KNone {
		return nil, true, nil
	}
	if !isBytesLike(u) && u.Kind != model.KMemView && !r.isBuffer(u) {
		return nil, false, raise("TypeError", "Objects of type '%s' can not be used as binary registry values", r.typeName(v))
	}
	b, err := r.ioBuffer(v, "")
	return b, err == nil, err
}

// regValue is Reg2Py: registry data of type typ as a Python value.
func (r *Runtime) regValue(data []byte, typ uint32) (Value, error) {
	switch typ {
	case regDWORD:
		var b [4]byte
		copy(b[:], data)
		return Int(int64(binary.LittleEndian.Uint32(b[:]))), nil
	case regQWORD:
		var b [8]byte
		copy(b[:], data)
		return r.newBig(new(big.Int).SetUint64(binary.LittleEndian.Uint64(b[:])))
	case regSZ, regExpandSZ:
		return r.regText(regUnits(data))
	case regMultiSZ:
		// fixupMultiSZ: the strings between NULs, a last NUL ending the list.
		u := regUnits(data)
		end := len(u)
		if end > 0 && u[end-1] == 0 {
			end--
		}
		var items []Value
		for p := 0; p < end; {
			e := p
			for e < end && u[e] != 0 {
				e++
			}
			s, err := r.newStr(wtf8.Encode(u[p:e]))
			if err != nil {
				return Value{}, err
			}
			items = append(items, r.held(s))
			p = e + 1
		}
		return r.newList(items)
	}
	if len(data) == 0 {
		return None, nil
	}
	return r.newBytes(string(data))
}

// regOpenResult is a new key's PyHKEY, after the winreg.OpenKey/result audit event.
func (r *Runtime) regOpenResult(h uintptr) (Value, error) {
	if len(r.auditHooks) != 0 {
		if err := r.audit("winreg.OpenKey/result", []Value{Int(int64(h))}); err != nil {
			return Value{}, err
		}
	}
	return r.newHKEY(h)
}

func (r *Runtime) regNone(err error) (Value, error) {
	if err != nil {
		return Value{}, r.osErr(err)
	}
	return None, nil
}

// optInt is an int converter's argument, def when not given.
func (r *Runtime) optInt(args []Value, i int, def int) (int, error) {
	if i >= len(args) || args[i].Kind == 0 {
		return def, nil
	}
	return r.clinicInt(args[i])
}

func lazyInit117() {
	spec("winreg").present = func(r *Runtime) bool { return r.platform() == "windows" }
	fail := func(r *Runtime, args []Value) (Value, error) { return Value{}, raise("TypeError", "bad operand type") }
	for _, n := range []string{"__add__", "__radd__", "__sub__", "__rsub__", "__mul__", "__rmul__", "__mod__", "__rmod__",
		"__divmod__", "__rdivmod__", "__pow__", "__rpow__", "__neg__", "__pos__", "__abs__", "__invert__", "__lshift__",
		"__rlshift__", "__rshift__", "__rrshift__", "__and__", "__rand__", "__xor__", "__rxor__", "__or__", "__ror__",
		"__float__"} {
		ioDef(hkeyCls, n, fail)
	}
	hkeySelf := func(r *Runtime, args []Value, method string, n int) (mem.Ref, error) {
		st, k, ok := r.ioKind(args[0])
		if !ok || k != ioHKEY {
			return 0, raise("TypeError", "descriptor '%s' for 'winreg.PyHKEY' objects doesn't apply to a '%s' object", method, r.typeName(args[0]))
		}
		if len(args) != n+1 {
			return 0, raise("TypeError", "PyHKEY.%s() takes no arguments (%d given)", method, len(args)-1)
		}
		return st, nil
	}
	ioDef(hkeyCls, "__bool__", func(r *Runtime, args []Value) (Value, error) {
		st, err := hkeySelf(r, args, "__bool__", 0)
		if err != nil {
			return Value{}, err
		}
		return Bool(r.ioInt(st, 0) != 0), nil
	})
	ioDef(hkeyCls, "__int__", func(r *Runtime, args []Value) (Value, error) {
		st, err := hkeySelf(r, args, "__int__", 0)
		if err != nil {
			return Value{}, err
		}
		return r.newBig(new(big.Int).SetUint64(uint64(r.ioInt(st, 0))))
	})
	ioDef(hkeyCls, "__str__", func(r *Runtime, args []Value) (Value, error) {
		st, err := hkeySelf(r, args, "__str__", 0)
		if err != nil {
			return Value{}, err
		}
		// %p as the C runtime CPython builds with writes it.
		return r.newStr(fmt.Sprintf("<PyHKEY:0x%016X>", uint64(r.ioInt(st, 0))))
	})
	ioDef(hkeyCls, "Close", func(r *Runtime, args []Value) (Value, error) {
		if _, err := hkeySelf(r, args, "Close", 0); err != nil {
			return Value{}, err
		}
		return None, r.hkeyClose(args[0])
	})
	ioDef(hkeyCls, "Detach", func(r *Runtime, args []Value) (Value, error) {
		st, err := hkeySelf(r, args, "Detach", 0)
		if err != nil {
			return Value{}, err
		}
		if len(r.auditHooks) != 0 {
			if err := r.audit("winreg.PyHKEY.Detach", []Value{Int(int64(r.ioInt(st, 0)))}); err != nil {
				return Value{}, err
			}
		}
		return r.newBig(new(big.Int).SetUint64(uint64(r.hkeyDetach(mem.Ref(args[0].Payload)))))
	})
	ioDef(hkeyCls, "__enter__", func(r *Runtime, args []Value) (Value, error) {
		if _, err := hkeySelf(r, args, "__enter__", 0); err != nil {
			return Value{}, err
		}
		return args[0], nil
	})
	exitParser := &clinicParser{"__exit__", 0, []string{"exc_type", "exc_value", "traceback"}}
	ioKw(hkeyCls, "__exit__", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		if _, err := hkeySelf(r, args[:1], "__exit__", 0); err != nil {
			return Value{}, err
		}
		if _, err := exitParser.unpack(args[1:], kwn, kwv, 3, 3); err != nil {
			return Value{}, err
		}
		return None, r.hkeyClose(args[0])
	})
	ioMember(hkeyCls, "handle", func(r *Runtime, self Value) (Value, error) {
		st, k, ok := r.ioKind(self)
		if !ok || k != ioHKEY {
			return Value{}, raise("TypeError", "descriptor 'handle' for 'winreg.PyHKEY' objects doesn't apply to a '%s' object", r.typeName(self))
		}
		// A T_INT member: the handle's low 32 bits.
		return Int(int64(int32(r.ioInt(st, 0)))), nil
	})

	spec("winreg").consts = func(r *Runtime) ([]moduleConst, error) {
		cls, err := r.goClass("winreg", "PyHKEY", typeValue(tyObject), ioMembers[hkeyCls])
		if err != nil {
			return nil, err
		}
		r.hold(cls)
		if err := r.addNativeAttrs(cls, ioPropIDs[hkeyCls]); err != nil {
			return nil, err
		}
		r.forever(cls)
		if r.hostClasses == nil {
			r.hostClasses = map[string]Value{}
		}
		r.hostClasses[hkeyCls] = cls
		r.markFinal(cls, hkeyCls)
		if err := r.markNoDict(cls); err != nil {
			return nil, err
		}
		r.markNoNew(cls)
		out := []moduleConst{{"HKEYType", cls}, {"error", typeValue(typeIDs["OSError"])}}
		for i, name := range []string{"HKEY_CLASSES_ROOT", "HKEY_CURRENT_USER", "HKEY_LOCAL_MACHINE", "HKEY_USERS",
			"HKEY_PERFORMANCE_DATA", "HKEY_CURRENT_CONFIG", "HKEY_DYN_DATA"} {
			v, err := r.newBig(new(big.Int).SetUint64(hkeyClassesRoot + uint64(i)))
			if err != nil {
				return nil, err
			}
			r.hold(v)
			out = append(out, moduleConst{name, v})
		}
		for _, c := range winregConsts {
			out = append(out, moduleConst{c.name, Int(c.v)})
		}
		return out, nil
	}

	modFn("winreg", "CloseKey", func(r *Runtime, args []Value) (Value, error) {
		return None, r.hkeyClose(args[0])
	})
	modFn("winreg", "ConnectRegistry", func(r *Runtime, args []Value) (Value, error) {
		name, err := r.regStr("ConnectRegistry", "argument 1", args[0], true)
		if err != nil {
			return Value{}, err
		}
		key, err := r.hkeyOf(args[1], false)
		if err != nil {
			return Value{}, err
		}
		if len(r.auditHooks) != 0 {
			nv, err := r.optStr(name)
			if err != nil {
				return Value{}, err
			}
			if err := r.audit("winreg.ConnectRegistry", []Value{nv, Int(int64(key))}); err != nil {
				return Value{}, err
			}
		}
		reg, err := r.registry()
		if err != nil {
			return Value{}, r.osErr(err)
		}
		h, err := reg.RegConnectRegistry(name, key)
		if err != nil {
			return Value{}, r.osErr(err)
		}
		return r.newHKEY(h)
	})
	modFn("winreg", "CreateKey", func(r *Runtime, args []Value) (Value, error) {
		key, err := r.hkeyOf(args[0], false)
		if err != nil {
			return Value{}, err
		}
		sub, err := r.regStr("CreateKey", "argument 2", args[1], true)
		if err != nil {
			return Value{}, err
		}
		if err := r.auditKey("winreg.CreateKey", key, sub, Int(keyWrite)); err != nil {
			return Value{}, err
		}
		reg, err := r.registry()
		if err != nil {
			return Value{}, r.osErr(err)
		}
		h, err := reg.RegCreateKey(key, sub)
		if err != nil {
			return Value{}, r.osErr(err)
		}
		return r.regOpenResult(h)
	})
	// CreateKeyEx, OpenKey and OpenKeyEx: key, sub_key, then two C ints.
	keyCall := func(name, ev string, defAccess int, call func(reg hostos.Registry, key uintptr, sub *string, reserved, access int) (uintptr, error)) {
		modFn("winreg", name, func(r *Runtime, args []Value) (Value, error) {
			key, err := r.hkeyOf(args[0], false)
			if err != nil {
				return Value{}, err
			}
			sub, err := r.regStr(name, "argument 'sub_key'", args[1], true)
			if err != nil {
				return Value{}, err
			}
			reserved, err := r.optInt(args, 2, 0)
			if err != nil {
				return Value{}, err
			}
			access, err := r.optInt(args, 3, defAccess)
			if err != nil {
				return Value{}, err
			}
			if err := r.auditKey(ev, key, sub, Int(int64(access))); err != nil {
				return Value{}, err
			}
			reg, err := r.registry()
			if err != nil {
				return Value{}, r.osErr(err)
			}
			h, err := call(reg, key, sub, reserved, access)
			if err != nil {
				return Value{}, r.osErr(err)
			}
			return r.regOpenResult(h)
		})
	}
	keyCall("CreateKeyEx", "winreg.CreateKey", keyWrite, func(reg hostos.Registry, key uintptr, sub *string, reserved, access int) (uintptr, error) {
		return reg.RegCreateKeyEx(key, sub, uint32(reserved), 0, uint32(access))
	})
	for _, name := range []string{"OpenKey", "OpenKeyEx"} {
		keyCall(name, "winreg.OpenKey", keyRead, func(reg hostos.Registry, key uintptr, sub *string, reserved, access int) (uintptr, error) {
			return reg.RegOpenKeyEx(key, sub, uint32(reserved), uint32(access))
		})
	}
	modFn("winreg", "DeleteKey", func(r *Runtime, args []Value) (Value, error) {
		key, err := r.hkeyOf(args[0], false)
		if err != nil {
			return Value{}, err
		}
		sub, err := r.regStr("DeleteKey", "argument 2", args[1], false)
		if err != nil {
			return Value{}, err
		}
		if err := r.auditKey("winreg.DeleteKey", key, sub, Int(0)); err != nil {
			return Value{}, err
		}
		reg, err := r.registry()
		if err == nil {
			err = reg.RegDeleteKey(key, *sub)
		}
		return r.regNone(err)
	})
	modFn("winreg", "DeleteKeyEx", func(r *Runtime, args []Value) (Value, error) {
		key, err := r.hkeyOf(args[0], false)
		if err != nil {
			return Value{}, err
		}
		sub, err := r.regStr("DeleteKeyEx", "argument 'sub_key'", args[1], false)
		if err != nil {
			return Value{}, err
		}
		access, err := r.optInt(args, 2, keyWow64Key64)
		if err != nil {
			return Value{}, err
		}
		reserved, err := r.optInt(args, 3, 0)
		if err != nil {
			return Value{}, err
		}
		if err := r.auditKey("winreg.DeleteKey", key, sub, Int(int64(access))); err != nil {
			return Value{}, err
		}
		reg, err := r.registry()
		if err == nil {
			err = reg.RegDeleteKeyEx(key, *sub, uint32(access), uint32(reserved))
		}
		return r.regNone(err)
	})
	modFn("winreg", "DeleteValue", func(r *Runtime, args []Value) (Value, error) {
		key, err := r.hkeyOf(args[0], false)
		if err != nil {
			return Value{}, err
		}
		name, err := r.regStr("DeleteValue", "argument 2", args[1], true)
		if err != nil {
			return Value{}, err
		}
		if err := r.auditKey("winreg.DeleteValue", key, name); err != nil {
			return Value{}, err
		}
		reg, err := r.registry()
		if err == nil {
			err = reg.RegDeleteValue(key, name)
		}
		return r.regNone(err)
	})
	// EnumKey and EnumValue: key, then a C int index.
	enumArgs := func(r *Runtime, ev string, args []Value) (hostos.Registry, uintptr, int, error) {
		key, err := r.hkeyOf(args[0], false)
		if err != nil {
			return nil, 0, 0, err
		}
		index, err := r.clinicInt(args[1])
		if err != nil {
			return nil, 0, 0, err
		}
		if len(r.auditHooks) != 0 {
			if err := r.audit(ev, []Value{Int(int64(key)), Int(int64(index))}); err != nil {
				return nil, 0, 0, err
			}
		}
		reg, err := r.registry()
		if err != nil {
			return nil, 0, 0, r.osErr(err)
		}
		return reg, key, index, nil
	}
	modFn("winreg", "EnumKey", func(r *Runtime, args []Value) (Value, error) {
		reg, key, index, err := enumArgs(r, "winreg.EnumKey", args)
		if err != nil {
			return Value{}, err
		}
		name, err := reg.RegEnumKeyEx(key, uint32(index))
		if err != nil {
			return Value{}, r.osErr(err)
		}
		return r.newStr(name)
	})
	modFn("winreg", "EnumValue", func(r *Runtime, args []Value) (Value, error) {
		reg, key, index, err := enumArgs(r, "winreg.EnumValue", args)
		if err != nil {
			return Value{}, err
		}
		name, typ, data, err := reg.RegEnumValue(key, uint32(index))
		if err != nil {
			return Value{}, r.osErr(err)
		}
		n, err := r.newStr(name)
		if err != nil {
			return Value{}, err
		}
		r.hold(n)
		d, err := r.regValue(data, typ)
		if err != nil {
			return Value{}, err
		}
		r.hold(d)
		return r.newTuple([]Value{n, d, Int(int64(int32(typ)))})
	})
	modFn("winreg", "ExpandEnvironmentStrings", func(r *Runtime, args []Value) (Value, error) {
		s, err := r.regStr("ExpandEnvironmentStrings", "argument", args[0], false)
		if err != nil {
			return Value{}, err
		}
		if len(r.auditHooks) != 0 {
			if err := r.audit("winreg.ExpandEnvironmentStrings", []Value{args[0]}); err != nil {
				return Value{}, err
			}
		}
		return r.newStr(hostos.ExpandEnvironmentStrings(*s, r.hostOS().Env.Environ()))
	})
	modFn("winreg", "FlushKey", func(r *Runtime, args []Value) (Value, error) {
		key, err := r.hkeyOf(args[0], false)
		if err != nil {
			return Value{}, err
		}
		reg, err := r.registry()
		if err == nil {
			err = reg.RegFlushKey(key)
		}
		return r.regNone(err)
	})
	modFn("winreg", "LoadKey", func(r *Runtime, args []Value) (Value, error) {
		key, err := r.hkeyOf(args[0], false)
		if err != nil {
			return Value{}, err
		}
		sub, err := r.regStr("LoadKey", "argument 2", args[1], false)
		if err != nil {
			return Value{}, err
		}
		file, err := r.regStr("LoadKey", "argument 3", args[2], false)
		if err != nil {
			return Value{}, err
		}
		if len(r.auditHooks) != 0 {
			if err := r.audit("winreg.LoadKey", []Value{Int(int64(key)), args[1], args[2]}); err != nil {
				return Value{}, err
			}
		}
		reg, err := r.registry()
		if err == nil {
			err = reg.RegLoadKey(key, *sub, *file)
		}
		return r.regNone(err)
	})
	modFn("winreg", "QueryInfoKey", func(r *Runtime, args []Value) (Value, error) {
		key, err := r.hkeyOf(args[0], false)
		if err != nil {
			return Value{}, err
		}
		if len(r.auditHooks) != 0 {
			if err := r.audit("winreg.QueryInfoKey", []Value{Int(int64(key))}); err != nil {
				return Value{}, err
			}
		}
		reg, err := r.registry()
		if err != nil {
			return Value{}, r.osErr(err)
		}
		info, err := reg.RegQueryInfoKey(key)
		if err != nil {
			return Value{}, r.osErr(err)
		}
		return r.newTuple([]Value{Int(int64(int32(info.SubKeys))), Int(int64(int32(info.Values))), Int(info.LastWrite)})
	})
	modFn("winreg", "QueryValue", func(r *Runtime, args []Value) (Value, error) {
		key, err := r.hkeyOf(args[0], false)
		if err != nil {
			return Value{}, err
		}
		sub, err := r.regStr("QueryValue", "argument 2", args[1], true)
		if err != nil {
			return Value{}, err
		}
		if err := r.auditKey("winreg.QueryValue", key, sub, None); err != nil {
			return Value{}, err
		}
		if key == hkeyPerformanceData {
			return Value{}, r.winErr(errBadHandle)
		}
		reg, err := r.registry()
		if err != nil {
			return Value{}, r.osErr(err)
		}
		child := key
		if sub != nil && *sub != "" {
			if child, err = reg.RegOpenKeyEx(key, sub, 0, keyQueryValue); err != nil {
				return Value{}, r.osErr(err)
			}
			defer reg.RegCloseKey(child)
		}
		typ, data, err := reg.RegQueryValueEx(child, nil)
		switch code, _ := hostos.WinError(err); {
		case err == nil && typ != regSZ:
			return Value{}, r.winErr(errBadData)
		case err == nil:
			return r.regText(regUnits(data))
		case code == errFileMissing:
			// No default value: an empty string.
			return r.newStr("")
		}
		return Value{}, r.osErr(err)
	})
	modFn("winreg", "QueryValueEx", func(r *Runtime, args []Value) (Value, error) {
		key, err := r.hkeyOf(args[0], false)
		if err != nil {
			return Value{}, err
		}
		name, err := r.regStr("QueryValueEx", "argument 2", args[1], true)
		if err != nil {
			return Value{}, err
		}
		if len(r.auditHooks) != 0 {
			nv, err := r.optStr(name)
			if err != nil {
				return Value{}, err
			}
			if err := r.audit("winreg.QueryValue", []Value{Int(int64(key)), None, nv}); err != nil {
				return Value{}, err
			}
		}
		reg, err := r.registry()
		if err != nil {
			return Value{}, r.osErr(err)
		}
		typ, data, err := reg.RegQueryValueEx(key, name)
		if err != nil {
			return Value{}, r.osErr(err)
		}
		d, err := r.regValue(data, typ)
		if err != nil {
			return Value{}, err
		}
		r.hold(d)
		return r.newTuple([]Value{d, Int(int64(int32(typ)))})
	})
	modFn("winreg", "SaveKey", func(r *Runtime, args []Value) (Value, error) {
		key, err := r.hkeyOf(args[0], false)
		if err != nil {
			return Value{}, err
		}
		file, err := r.regStr("SaveKey", "argument 2", args[1], false)
		if err != nil {
			return Value{}, err
		}
		if err := r.auditKey("winreg.SaveKey", key, file); err != nil {
			return Value{}, err
		}
		reg, err := r.registry()
		if err == nil {
			err = reg.RegSaveKey(key, *file)
		}
		return r.regNone(err)
	})
	modFn("winreg", "SetValue", func(r *Runtime, args []Value) (Value, error) {
		key, err := r.hkeyOf(args[0], false)
		if err != nil {
			return Value{}, err
		}
		sub, err := r.regStr("SetValue", "argument 2", args[1], true)
		if err != nil {
			return Value{}, err
		}
		typ, err := r.clinicULong(args[2])
		if err != nil {
			return Value{}, err
		}
		s, ok := r.strValue(args[3])
		if !ok {
			return Value{}, raise("TypeError", "SetValue() argument 4 must be str, not %s", r.argTypeName(args[3]))
		}
		if typ != regSZ {
			return Value{}, raise("TypeError", "type must be winreg.REG_SZ")
		}
		tv, err := r.newUint64(typ)
		if err != nil {
			return Value{}, err
		}
		if err := r.auditKey("winreg.SetValue", key, sub, tv, args[3]); err != nil {
			return Value{}, err
		}
		if key == hkeyPerformanceData {
			return Value{}, r.winErr(errBadHandle)
		}
		reg, err := r.registry()
		if err != nil {
			return Value{}, r.osErr(err)
		}
		child := key
		if sub != nil && *sub != "" {
			if child, err = reg.RegCreateKeyEx(key, sub, 0, 0, keySetValue); err != nil {
				return Value{}, r.osErr(err)
			}
			defer reg.RegCloseKey(child)
		}
		return r.regNone(reg.RegSetValueEx(child, nil, regSZ, append(appendUnits(nil, s), 0, 0)))
	})
	modFn("winreg", "SetValueEx", func(r *Runtime, args []Value) (Value, error) {
		key, err := r.hkeyOf(args[0], false)
		if err != nil {
			return Value{}, err
		}
		name, err := r.regStr("SetValueEx", "argument 2", args[1], true)
		if err != nil {
			return Value{}, err
		}
		typ, err := r.clinicULong(args[3])
		if err != nil {
			return Value{}, err
		}
		data, ok, err := r.regData(args[4], uint32(typ))
		if err != nil {
			return Value{}, err
		}
		if !ok {
			return Value{}, raise("ValueError", "Could not convert the data to the specified type.")
		}
		tv, err := r.newUint64(typ)
		if err != nil {
			return Value{}, err
		}
		if err := r.auditKey("winreg.SetValue", key, name, tv, args[4]); err != nil {
			return Value{}, err
		}
		reg, err := r.registry()
		if err == nil {
			err = reg.RegSetValueEx(key, name, uint32(typ), data)
		}
		return r.regNone(err)
	})
	// The reflection calls, which CPython looks up in advapi32: NotImplementedError where the
	// system has none.
	reflection := func(name string, call func(r *Runtime, reg hostos.Registry, key uintptr) (Value, error)) {
		modFn("winreg", name, func(r *Runtime, args []Value) (Value, error) {
			key, err := r.hkeyOf(args[0], false)
			if err != nil {
				return Value{}, err
			}
			if len(r.auditHooks) != 0 {
				if err := r.audit("winreg."+name, []Value{Int(int64(key))}); err != nil {
					return Value{}, err
				}
			}
			reg, err := r.registry()
			if err != nil {
				return Value{}, r.osErr(err)
			}
			v, err := call(r, reg, key)
			if errors.Is(err, errors.ErrUnsupported) {
				return Value{}, raise("NotImplementedError", "not implemented on this platform")
			}
			if err != nil {
				return Value{}, r.osErr(err)
			}
			return v, nil
		})
	}
	reflection("DisableReflectionKey", func(r *Runtime, reg hostos.Registry, key uintptr) (Value, error) {
		return None, reg.RegDisableReflectionKey(key)
	})
	reflection("EnableReflectionKey", func(r *Runtime, reg hostos.Registry, key uintptr) (Value, error) {
		return None, reg.RegEnableReflectionKey(key)
	})
	reflection("QueryReflectionKey", func(r *Runtime, reg hostos.Registry, key uintptr) (Value, error) {
		on, err := reg.RegQueryReflectionKey(key)
		return Bool(on), err
	})
}

func init() { lazyInits = append(lazyInits, lazyInit117) }
