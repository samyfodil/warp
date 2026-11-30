package warpfile

import (
	"strings"
	"unsafe"
)

// sourceOffset is s's offset in src when s is a substring of src's memory (a function's
// [[SourceText]], which the compiler slices from the program text).
func sourceOffset(s, src string) (int, bool) {
	if s == "" || src == "" {
		return 0, false
	}
	p, base := uintptr(unsafe.Pointer(unsafe.StringData(s))), uintptr(unsafe.Pointer(unsafe.StringData(src)))
	if p < base || p+uintptr(len(s)) > base+uintptr(len(src)) {
		return 0, false
	}
	return int(p - base), true
}

// sourceWrap is the text before and after src when s is src inside a wrapper (a CommonJS module
// function's text is the program inside its header).
func sourceWrap(s, src string) (pre, post string, ok bool) {
	if src == "" || len(s) <= len(src) {
		return "", "", false
	}
	k := strings.Index(s, src)
	if k < 0 {
		return "", "", false
	}
	return s[:k], s[k+len(src):], true
}
