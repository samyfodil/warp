package hostos

import (
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

var procGetDiskFreeSpaceW = kernel32.NewProc("GetDiskFreeSpaceW")

// statfs is libuv's fs__statfs: GetDiskFreeSpaceW of the path, or of the directory holding it when
// the path is a file; clusters as blocks, the cluster size as both block sizes, no file counts.
func statfs(name string) (FSStat, error) {
	st, err := diskFreeSpace(name)
	if err != windows.ERROR_DIRECTORY {
		return st, err
	}
	full, ferr := windows.FullPath(name)
	if ferr != nil {
		return FSStat{}, ferr
	}
	return diskFreeSpace(full[:strings.LastIndexByte(full, '\\')+1])
}

func diskFreeSpace(name string) (FSStat, error) {
	p, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return FSStat{}, err
	}
	var sectorsPerCluster, bytesPerSector, freeClusters, totalClusters uint32
	r, _, e := procGetDiskFreeSpaceW.Call(uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&sectorsPerCluster)),
		uintptr(unsafe.Pointer(&bytesPerSector)), uintptr(unsafe.Pointer(&freeClusters)), uintptr(unsafe.Pointer(&totalClusters)))
	if r == 0 {
		return FSStat{}, e
	}
	bsize := uint64(sectorsPerCluster) * uint64(bytesPerSector)
	return FSStat{Bsize: bsize, Frsize: bsize, Blocks: uint64(totalClusters), Bfree: uint64(freeClusters),
		Bavail: uint64(freeClusters)}, nil
}
