package hostos

import (
	"errors"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	advapi32                    = windows.NewLazySystemDLL("advapi32.dll")
	procRegOpenKeyExW           = advapi32.NewProc("RegOpenKeyExW")
	procRegCreateKeyW           = advapi32.NewProc("RegCreateKeyW")
	procRegCreateKeyExW         = advapi32.NewProc("RegCreateKeyExW")
	procRegCloseKey             = advapi32.NewProc("RegCloseKey")
	procRegDeleteKeyW           = advapi32.NewProc("RegDeleteKeyW")
	procRegDeleteKeyExW         = advapi32.NewProc("RegDeleteKeyExW")
	procRegDeleteValueW         = advapi32.NewProc("RegDeleteValueW")
	procRegQueryValueExW        = advapi32.NewProc("RegQueryValueExW")
	procRegSetValueExW          = advapi32.NewProc("RegSetValueExW")
	procRegEnumKeyExW           = advapi32.NewProc("RegEnumKeyExW")
	procRegEnumValueW           = advapi32.NewProc("RegEnumValueW")
	procRegQueryInfoKeyW        = advapi32.NewProc("RegQueryInfoKeyW")
	procRegFlushKey             = advapi32.NewProc("RegFlushKey")
	procRegConnectRegistryW     = advapi32.NewProc("RegConnectRegistryW")
	procRegLoadKeyW             = advapi32.NewProc("RegLoadKeyW")
	procRegSaveKeyW             = advapi32.NewProc("RegSaveKeyW")
	procRegDisableReflectionKey = advapi32.NewProc("RegDisableReflectionKey")
	procRegEnableReflectionKey  = advapi32.NewProc("RegEnableReflectionKey")
	procRegQueryReflectionKey   = advapi32.NewProc("RegQueryReflectionKey")
)

// regCall calls a Reg* function, which returns its error code.
func regCall(p *windows.LazyProc, args ...uintptr) error {
	if err := p.Find(); err != nil {
		return errors.ErrUnsupported
	}
	rc, _, _ := p.Call(args...)
	if uint32(rc) != 0 {
		// A LONG: the register's upper half is not the result's.
		return syscall.Errno(uint32(rc))
	}
	return nil
}

// wide is s as a NUL-terminated UTF-16 string, 0 for a nil name.
func wide(s *string) (uintptr, []uint16, error) {
	if s == nil {
		return 0, nil, nil
	}
	w, err := windows.UTF16FromString(*s)
	if err != nil {
		return 0, nil, err
	}
	return uintptr(unsafe.Pointer(&w[0])), w, nil
}

func wideOf(s string) (uintptr, []uint16, error) { return wide(&s) }

func (realProc) RegOpenKeyEx(key uintptr, sub *string, options, access uint32) (uintptr, error) {
	p, w, err := wide(sub)
	if err != nil {
		return 0, err
	}
	var h uintptr
	err = regCall(procRegOpenKeyExW, key, p, uintptr(options), uintptr(access), uintptr(unsafe.Pointer(&h)))
	runtime.KeepAlive(w)
	return h, err
}

func (realProc) RegCreateKey(key uintptr, sub *string) (uintptr, error) {
	p, w, err := wide(sub)
	if err != nil {
		return 0, err
	}
	var h uintptr
	err = regCall(procRegCreateKeyW, key, p, uintptr(unsafe.Pointer(&h)))
	runtime.KeepAlive(w)
	return h, err
}

func (realProc) RegCreateKeyEx(key uintptr, sub *string, reserved, options, access uint32) (uintptr, error) {
	p, w, err := wide(sub)
	if err != nil {
		return 0, err
	}
	var h uintptr
	err = regCall(procRegCreateKeyExW, key, p, uintptr(reserved), 0, uintptr(options), uintptr(access), 0, uintptr(unsafe.Pointer(&h)), 0)
	runtime.KeepAlive(w)
	return h, err
}

func (realProc) RegCloseKey(key uintptr) error { return regCall(procRegCloseKey, key) }

func (realProc) RegDeleteKey(key uintptr, sub string) error {
	p, w, err := wideOf(sub)
	if err != nil {
		return err
	}
	err = regCall(procRegDeleteKeyW, key, p)
	runtime.KeepAlive(w)
	return err
}

func (realProc) RegDeleteKeyEx(key uintptr, sub string, access, reserved uint32) error {
	p, w, err := wideOf(sub)
	if err != nil {
		return err
	}
	err = regCall(procRegDeleteKeyExW, key, p, uintptr(access), uintptr(reserved))
	runtime.KeepAlive(w)
	return err
}

func (realProc) RegDeleteValue(key uintptr, name *string) error {
	p, w, err := wide(name)
	if err != nil {
		return err
	}
	err = regCall(procRegDeleteValueW, key, p)
	runtime.KeepAlive(w)
	return err
}

// RegQueryValueEx asks for the data's size, then reads it, a buffer twice as large each time the
// value grows between the calls (or, for HKEY_PERFORMANCE_DATA, which gives no size, from 256 bytes).
func (realProc) RegQueryValueEx(key uintptr, name *string) (uint32, []byte, error) {
	p, w, err := wide(name)
	if err != nil {
		return 0, nil, err
	}
	defer runtime.KeepAlive(w)
	var size uint32
	switch err := regCall(procRegQueryValueExW, key, p, 0, 0, 0, uintptr(unsafe.Pointer(&size))); {
	case err == syscall.Errno(windows.ERROR_MORE_DATA):
		size = 256
	case err != nil:
		return 0, nil, err
	}
	for {
		buf := make([]byte, max(size, 1))
		n := size
		var typ uint32
		err := regCall(procRegQueryValueExW, key, p, 0, uintptr(unsafe.Pointer(&typ)), uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n)))
		if err == syscall.Errno(windows.ERROR_MORE_DATA) {
			size *= 2
			continue
		}
		if err != nil {
			return 0, nil, err
		}
		return typ, buf[:n], nil
	}
}

func (realProc) RegSetValueEx(key uintptr, name *string, typ uint32, data []byte) error {
	p, w, err := wide(name)
	if err != nil {
		return err
	}
	var d uintptr
	if len(data) > 0 {
		d = uintptr(unsafe.Pointer(&data[0]))
	}
	err = regCall(procRegSetValueExW, key, p, 0, uintptr(typ), d, uintptr(len(data)))
	runtime.KeepAlive(w)
	runtime.KeepAlive(data)
	return err
}

// RegEnumKeyEx reads into 257 characters: a key's name can be 256 of them without the NUL.
func (realProc) RegEnumKeyEx(key uintptr, index uint32) (string, error) {
	var b [257]uint16
	n := uint32(len(b))
	if err := regCall(procRegEnumKeyExW, key, uintptr(index), uintptr(unsafe.Pointer(&b[0])), uintptr(unsafe.Pointer(&n)), 0, 0, 0, 0); err != nil {
		return "", err
	}
	return windows.UTF16ToString(b[:n]), nil
}

// RegEnumValue sizes its buffers by RegQueryInfoKey's longest name and data, the data buffer twice
// as large each time a value outgrows it.
func (realProc) RegEnumValue(key uintptr, index uint32) (string, uint32, []byte, error) {
	var nameMax, dataMax uint32
	if err := regCall(procRegQueryInfoKeyW, key, 0, 0, 0, 0, 0, 0, 0, uintptr(unsafe.Pointer(&nameMax)), uintptr(unsafe.Pointer(&dataMax)), 0, 0); err != nil {
		return "", 0, nil, err
	}
	nameMax++
	dataMax++
	name := make([]uint16, nameMax)
	data := make([]byte, dataMax)
	for {
		nn, dn := nameMax, uint32(len(data))
		var typ uint32
		err := regCall(procRegEnumValueW, key, uintptr(index), uintptr(unsafe.Pointer(&name[0])), uintptr(unsafe.Pointer(&nn)), 0,
			uintptr(unsafe.Pointer(&typ)), uintptr(unsafe.Pointer(&data[0])), uintptr(unsafe.Pointer(&dn)))
		if err == syscall.Errno(windows.ERROR_MORE_DATA) {
			data = make([]byte, 2*len(data))
			continue
		}
		if err != nil {
			return "", 0, nil, err
		}
		return windows.UTF16ToString(name[:nn]), typ, data[:dn], nil
	}
}

func (realProc) RegQueryInfoKey(key uintptr) (RegKeyInfo, error) {
	var info RegKeyInfo
	var ft windows.Filetime
	err := regCall(procRegQueryInfoKeyW, key, 0, 0, 0, uintptr(unsafe.Pointer(&info.SubKeys)), 0, 0, uintptr(unsafe.Pointer(&info.Values)), 0, 0, 0, uintptr(unsafe.Pointer(&ft)))
	info.LastWrite = int64(ft.HighDateTime)<<32 | int64(ft.LowDateTime)
	return info, err
}

func (realProc) RegFlushKey(key uintptr) error { return regCall(procRegFlushKey, key) }

func (realProc) RegConnectRegistry(machine *string, key uintptr) (uintptr, error) {
	p, w, err := wide(machine)
	if err != nil {
		return 0, err
	}
	var h uintptr
	err = regCall(procRegConnectRegistryW, p, key, uintptr(unsafe.Pointer(&h)))
	runtime.KeepAlive(w)
	return h, err
}

func (realProc) RegLoadKey(key uintptr, sub, file string) error {
	p, w, err := wideOf(sub)
	if err != nil {
		return err
	}
	f, fw, err := wideOf(file)
	if err != nil {
		return err
	}
	err = regCall(procRegLoadKeyW, key, p, f)
	runtime.KeepAlive(w)
	runtime.KeepAlive(fw)
	return err
}

func (realProc) RegSaveKey(key uintptr, file string) error {
	f, fw, err := wideOf(file)
	if err != nil {
		return err
	}
	err = regCall(procRegSaveKeyW, key, f, 0)
	runtime.KeepAlive(fw)
	return err
}

func (realProc) RegDisableReflectionKey(key uintptr) error {
	return regCall(procRegDisableReflectionKey, key)
}

func (realProc) RegEnableReflectionKey(key uintptr) error {
	return regCall(procRegEnableReflectionKey, key)
}

func (realProc) RegQueryReflectionKey(key uintptr) (bool, error) {
	var b int32
	err := regCall(procRegQueryReflectionKey, key, uintptr(unsafe.Pointer(&b)))
	return b != 0, err
}
