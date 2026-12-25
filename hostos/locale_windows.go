package hostos

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var procGetUserDefaultLocaleName = kernel32.NewProc("GetUserDefaultLocaleName")

// UserLocale is GetUserDefaultLocaleName, the name ICU takes from GetLocaleInfoEx's LOCALE_SNAME of
// the user default locale.
func (realProc) UserLocale() (string, error) {
	var buf [85]uint16 // LOCALE_NAME_MAX_LENGTH
	n, _, err := procGetUserDefaultLocaleName.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 {
		return "", err
	}
	return windows.UTF16ToString(buf[:]), nil
}
