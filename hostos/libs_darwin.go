package hostos

import "unsafe"

var (
	warpLibcDyldImageCountAddr   uintptr
	warpLibcDyldGetImageNameAddr uintptr
)

//go:cgo_import_dynamic warp_libc_dyld_image_count _dyld_image_count "/usr/lib/libSystem.B.dylib"
//go:cgo_import_dynamic warp_libc_dyld_get_image_name _dyld_get_image_name "/usr/lib/libSystem.B.dylib"

// LoadedLibraries is dyld's images by path, the executable first.
func (realProc) LoadedLibraries() ([]string, error) {
	n, _, _ := syscall_syscall(warpLibcDyldImageCountAddr, 0, 0, 0)
	names := []string{}
	for i := range uint32(n) {
		p, _, _ := syscall_syscall(warpLibcDyldGetImageNameAddr, uintptr(i), 0, 0)
		if p == 0 {
			continue
		}
		s := (*byte)(unsafe.Add(unsafe.Pointer(nil), p))
		k := 0
		for *(*byte)(unsafe.Add(unsafe.Pointer(s), k)) != 0 {
			k++
		}
		names = append(names, string(unsafe.Slice(s, k)))
	}
	return names, nil
}
