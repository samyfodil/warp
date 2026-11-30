package hostos

import (
	"syscall"
	"unsafe"
)

// The system proxy settings, as Modules/_scproxy.c reads them: SCDynamicStoreCopyProxies and the
// CoreFoundation accessors, called through trampolines as sysconf is.

//go:linkname syscall_syscall6 syscall.syscall6
func syscall_syscall6(fn, a1, a2, a3, a4, a5, a6 uintptr) (r1, r2 uintptr, err syscall.Errno)

var (
	warpSCCopyProxiesAddr      uintptr
	warpCFReleaseAddr          uintptr
	warpCFDictGetValueAddr     uintptr
	warpCFNumberGetValueAddr   uintptr
	warpCFStringCreateAddr     uintptr
	warpCFStringGetCStrPtrAddr uintptr
	warpCFStringGetLengthAddr  uintptr
	warpCFStringGetCStringAddr uintptr
	warpCFArrayGetCountAddr    uintptr
	warpCFArrayGetValueAddr    uintptr
)

//go:cgo_import_dynamic warp_sc_copyproxies SCDynamicStoreCopyProxies "/System/Library/Frameworks/SystemConfiguration.framework/Versions/A/SystemConfiguration"
//go:cgo_import_dynamic warp_cf_release CFRelease "/System/Library/Frameworks/CoreFoundation.framework/Versions/A/CoreFoundation"
//go:cgo_import_dynamic warp_cf_dictgetvalue CFDictionaryGetValue "/System/Library/Frameworks/CoreFoundation.framework/Versions/A/CoreFoundation"
//go:cgo_import_dynamic warp_cf_numbergetvalue CFNumberGetValue "/System/Library/Frameworks/CoreFoundation.framework/Versions/A/CoreFoundation"
//go:cgo_import_dynamic warp_cf_stringcreate CFStringCreateWithCString "/System/Library/Frameworks/CoreFoundation.framework/Versions/A/CoreFoundation"
//go:cgo_import_dynamic warp_cf_stringgetcstrptr CFStringGetCStringPtr "/System/Library/Frameworks/CoreFoundation.framework/Versions/A/CoreFoundation"
//go:cgo_import_dynamic warp_cf_stringgetlength CFStringGetLength "/System/Library/Frameworks/CoreFoundation.framework/Versions/A/CoreFoundation"
//go:cgo_import_dynamic warp_cf_stringgetcstring CFStringGetCString "/System/Library/Frameworks/CoreFoundation.framework/Versions/A/CoreFoundation"
//go:cgo_import_dynamic warp_cf_arraygetcount CFArrayGetCount "/System/Library/Frameworks/CoreFoundation.framework/Versions/A/CoreFoundation"
//go:cgo_import_dynamic warp_cf_arraygetvalue CFArrayGetValueAtIndex "/System/Library/Frameworks/CoreFoundation.framework/Versions/A/CoreFoundation"

const (
	cfNumberSInt32Type    = 3
	cfStringEncodingUTF8  = 0x08000100
	cfBooleanMask         = 0xFF
	scProxyExcludeSimple  = "ExcludeSimpleHostnames"
	scProxyExceptionsList = "ExceptionsList"
)

func cfCall(fn uintptr, args ...uintptr) uintptr {
	var a [6]uintptr
	copy(a[:], args)
	r, _, _ := syscall_syscall6(fn, a[0], a[1], a[2], a[3], a[4], a[5])
	return r
}

// cfKey is a CFString for a SystemConfiguration key, released by the caller.
func cfKey(s string) uintptr {
	b := append([]byte(s), 0)
	return cfCall(warpCFStringCreateAddr, 0, uintptr(unsafe.Pointer(&b[0])), cfStringEncodingUTF8)
}

func cfValue(dict uintptr, key string) uintptr {
	k := cfKey(key)
	defer cfCall(warpCFReleaseAddr, k)
	return cfCall(warpCFDictGetValueAddr, dict, k)
}

func cfInt32(num uintptr) int32 {
	var v int32
	cfCall(warpCFNumberGetValueAddr, num, cfNumberSInt32Type, uintptr(unsafe.Pointer(&v)))
	return v
}

// cfString is a CFString's UTF-8 text; ok is false where CoreFoundation cannot give it.
func cfString(ref uintptr) (string, bool) {
	if p := cfCall(warpCFStringGetCStrPtrAddr, ref, cfStringEncodingUTF8); p != 0 {
		return cString(p), true
	}
	n := int(cfCall(warpCFStringGetLengthAddr, ref)) * 4
	if n <= 0 {
		return "", false
	}
	buf := make([]byte, n)
	if cfCall(warpCFStringGetCStringAddr, ref, uintptr(unsafe.Pointer(&buf[0])), uintptr(n), cfStringEncodingUTF8)&cfBooleanMask == 0 {
		return "", false
	}
	for i, c := range buf {
		if c == 0 {
			return string(buf[:i]), true
		}
	}
	return string(buf), true
}

func cString(p uintptr) string {
	n := 0
	for *(*byte)(unsafe.Add(unsafe.Pointer(nil), p+uintptr(n))) != 0 {
		n++
	}
	return string(unsafe.Slice((*byte)(unsafe.Add(unsafe.Pointer(nil), p)), n))
}

func (realProc) SystemProxies() *Proxies {
	dict := cfCall(warpSCCopyProxiesAddr, 0)
	if dict == 0 {
		return nil
	}
	defer cfCall(warpCFReleaseAddr, dict)
	var p Proxies
	if n := cfValue(dict, scProxyExcludeSimple); n != 0 {
		p.ExcludeSimple = cfInt32(n) != 0
	}
	if arr := cfValue(dict, scProxyExceptionsList); arr != 0 {
		n := int(cfCall(warpCFArrayGetCountAddr, arr))
		p.Exceptions = make([]ProxyException, n)
		for i := range p.Exceptions {
			if s := cfCall(warpCFArrayGetValueAddr, arr, uintptr(i)); s != 0 {
				p.Exceptions[i].Host, p.Exceptions[i].OK = cfString(s)
			}
		}
	}
	for _, sc := range [...]struct{ scheme, key string }{{"http", "HTTP"}, {"https", "HTTPS"}, {"ftp", "FTP"}, {"gopher", "Gopher"}, {"socks", "SOCKS"}} {
		en := cfValue(dict, sc.key+"Enable")
		if en == 0 || cfInt32(en) == 0 {
			continue
		}
		hs := cfValue(dict, sc.key+"Proxy")
		if hs == 0 {
			continue
		}
		host, ok := cfString(hs)
		if !ok {
			continue
		}
		s := ProxyServer{Scheme: sc.scheme, Host: host}
		if port := cfValue(dict, sc.key+"Port"); port != 0 {
			s.Port, s.HasPort = cfInt32(port), true
		}
		p.Servers = append(p.Servers, s)
	}
	return &p
}
