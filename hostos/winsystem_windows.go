package hostos

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// WindowsVersion is RtlGetVersion's account, which a program's lack of a compatibility manifest
// does not lower, and kernel32.dll's file version, read as CPython reads it.
func (realProc) WindowsVersion() (WindowsVersion, error) {
	v := windows.RtlGetVersion()
	out := WindowsVersion{
		Major: v.MajorVersion, Minor: v.MinorVersion, Build: v.BuildNumber, Platform: v.PlatformId,
		ServicePack: windows.UTF16ToString(v.CsdVersion[:]), ServicePackMajor: v.ServicePackMajor,
		ServicePackMinor: v.ServicePackMinor, SuiteMask: v.SuiteMask, ProductType: v.ProductType,
		PlatformVersion: [3]uint32{v.MajorVersion, v.MinorVersion, v.BuildNumber},
	}
	if pv, ok := kernel32Version(); ok {
		out.PlatformVersion = pv
	}
	return out, nil
}

// kernel32Version is the product version in kernel32.dll's version resource.
func kernel32Version() ([3]uint32, bool) {
	var h windows.Handle
	name, err := windows.UTF16PtrFromString("kernel32.dll")
	if err != nil || windows.GetModuleHandleEx(windows.GET_MODULE_HANDLE_EX_FLAG_UNCHANGED_REFCOUNT, name, &h) != nil {
		return [3]uint32{}, false
	}
	buf := make([]uint16, windows.MAX_PATH)
	n, err := windows.GetModuleFileName(h, &buf[0], uint32(len(buf)))
	if err != nil {
		return [3]uint32{}, false
	}
	path := windows.UTF16ToString(buf[:n])
	size, err := windows.GetFileVersionInfoSize(path, nil)
	if err != nil || size == 0 {
		return [3]uint32{}, false
	}
	block := make([]byte, size)
	if windows.GetFileVersionInfo(path, 0, size, unsafe.Pointer(&block[0])) != nil {
		return [3]uint32{}, false
	}
	var ffi *windows.VS_FIXEDFILEINFO
	var l uint32
	if windows.VerQueryValue(unsafe.Pointer(&block[0]), `\`, unsafe.Pointer(&ffi), &l) != nil || ffi == nil {
		return [3]uint32{}, false
	}
	return [3]uint32{ffi.ProductVersionMS >> 16, ffi.ProductVersionMS & 0xFFFF, ffi.ProductVersionLS >> 16}, true
}

// ModuleHandle is the program's executable's: the runtime is linked into it.
func (realProc) ModuleHandle() uintptr {
	var h windows.Handle
	if windows.GetModuleHandleEx(windows.GET_MODULE_HANDLE_EX_FLAG_UNCHANGED_REFCOUNT, nil, &h) != nil {
		return 0
	}
	return uintptr(h)
}
