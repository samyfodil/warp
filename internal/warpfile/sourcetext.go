package warpfile

import "strings"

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
