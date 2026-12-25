package hostos

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var procSetConsoleTitleW = kernel32.NewProc("SetConsoleTitleW")

// setProcessTitle is libuv's uv_set_process_title on Windows: the console's title, which a process
// with no console has none of.
func setProcessTitle(title string) {
	p, err := windows.UTF16PtrFromString(title)
	if err != nil {
		return
	}
	procSetConsoleTitleW.Call(uintptr(unsafe.Pointer(p)))
}
