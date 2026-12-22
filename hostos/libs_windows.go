package hostos

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// moduleNameUnits is the buffer node's GetLoadedLibraries gives GetModuleFileNameExW: a MAX_PATH
// array's arraysize over sizeof(WCHAR), so a longer path is cut to 129 units and its NUL.
const moduleNameUnits = windows.MAX_PATH / 2

// LoadedLibraries is the process's modules by path (EnumProcessModules, GetModuleFileNameExW), the
// executable first.
func (realProc) LoadedLibraries() ([]string, error) {
	p := windows.CurrentProcess()
	var need uint32
	if err := windows.EnumProcessModules(p, nil, 0, &need); err != nil {
		return nil, err
	}
	mods := make([]windows.Handle, need/uint32(unsafe.Sizeof(windows.Handle(0))))
	if len(mods) == 0 {
		return []string{}, nil
	}
	var got uint32
	if err := windows.EnumProcessModules(p, &mods[0], need, &got); err != nil {
		return nil, err
	}
	mods = mods[:min(len(mods), int(got/uint32(unsafe.Sizeof(windows.Handle(0)))))]
	names := make([]string, 0, len(mods))
	var buf [moduleNameUnits]uint16
	for _, m := range mods {
		if err := windows.GetModuleFileNameEx(p, m, &buf[0], uint32(len(buf))); err == nil {
			names = append(names, windows.UTF16ToString(buf[:]))
		}
	}
	return names, nil
}
