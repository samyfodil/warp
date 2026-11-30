package hostos

import (
	"syscall"
	"unsafe"
)

// The user and group databases on macOS are Directory Services', which libSystem's getpwnam_r,
// getpwuid_r, getpwent and their group kin answer: called through trampolines as sysconf is.

var (
	warpLibcGetpwnamRAddr uintptr
	warpLibcGetpwuidRAddr uintptr
	warpLibcSetpwentAddr  uintptr
	warpLibcGetpwentAddr  uintptr
	warpLibcEndpwentAddr  uintptr
	warpLibcGetgrnamRAddr uintptr
	warpLibcGetgrgidRAddr uintptr
	warpLibcSetgrentAddr  uintptr
	warpLibcGetgrentAddr  uintptr
	warpLibcEndgrentAddr  uintptr
)

//go:cgo_import_dynamic warp_libc_getpwnam_r getpwnam_r "/usr/lib/libSystem.B.dylib"
//go:cgo_import_dynamic warp_libc_getpwuid_r getpwuid_r "/usr/lib/libSystem.B.dylib"
//go:cgo_import_dynamic warp_libc_setpwent setpwent "/usr/lib/libSystem.B.dylib"
//go:cgo_import_dynamic warp_libc_getpwent getpwent "/usr/lib/libSystem.B.dylib"
//go:cgo_import_dynamic warp_libc_endpwent endpwent "/usr/lib/libSystem.B.dylib"
//go:cgo_import_dynamic warp_libc_getgrnam_r getgrnam_r "/usr/lib/libSystem.B.dylib"
//go:cgo_import_dynamic warp_libc_getgrgid_r getgrgid_r "/usr/lib/libSystem.B.dylib"
//go:cgo_import_dynamic warp_libc_setgrent setgrent "/usr/lib/libSystem.B.dylib"
//go:cgo_import_dynamic warp_libc_getgrent getgrent "/usr/lib/libSystem.B.dylib"
//go:cgo_import_dynamic warp_libc_endgrent endgrent "/usr/lib/libSystem.B.dylib"

// struct passwd and struct group, as <pwd.h> and <grp.h> lay them out on both architectures.
type cPasswd struct {
	name, passwd      uintptr
	uid, gid          uint32
	change            int64
	class             uintptr
	gecos, dir, shell uintptr
	expire            int64
}

type cGroup struct {
	name, passwd uintptr
	gid          uint32
	_            uint32
	mem          uintptr
}

func cStr(p uintptr) string {
	if p == 0 {
		return ""
	}
	return cString(p)
}

func (p *cPasswd) entry() *Passwd {
	return &Passwd{Name: cStr(p.name), Passwd: cStr(p.passwd), UID: p.uid, GID: p.gid, Gecos: cStr(p.gecos), Dir: cStr(p.dir), Shell: cStr(p.shell)}
}

func (g *cGroup) entry() *Group {
	out := &Group{Name: cStr(g.name), Passwd: cStr(g.passwd), GID: g.gid}
	for p := g.mem; p != 0; p += unsafe.Sizeof(uintptr(0)) {
		m := *(*uintptr)(unsafe.Add(unsafe.Pointer(nil), p))
		if m == 0 {
			break
		}
		out.Members = append(out.Members, cString(m))
	}
	return out
}

// lookupR runs a getpw*_r or getgr*_r with a buffer that grows on ERANGE: nil result, no error,
// when there is no entry.
func lookupR(fn, key uintptr, entry unsafe.Pointer) (bool, error) {
	buf := make([]byte, 4096)
	for {
		var result uintptr
		r, _, _ := syscall_syscall6(fn, key, uintptr(entry), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), uintptr(unsafe.Pointer(&result)), 0)
		switch {
		case syscall.Errno(r) == syscall.ERANGE && len(buf) < 1<<20:
			buf = make([]byte, 2*len(buf))
			continue
		case r != 0:
			return false, syscall.Errno(r)
		}
		return result != 0, nil
	}
}

func (realProc) Getpwnam(name string) (*Passwd, error) {
	b, err := syscall.BytePtrFromString(name)
	if err != nil {
		return nil, nil
	}
	var p cPasswd
	if ok, err := lookupR(warpLibcGetpwnamRAddr, uintptr(unsafe.Pointer(b)), unsafe.Pointer(&p)); !ok || err != nil {
		return nil, err
	}
	return p.entry(), nil
}

func (realProc) Getpwuid(uid uint32) (*Passwd, error) {
	var p cPasswd
	if ok, err := lookupR(warpLibcGetpwuidRAddr, uintptr(uid), unsafe.Pointer(&p)); !ok || err != nil {
		return nil, err
	}
	return p.entry(), nil
}

func (realProc) Getpwall() ([]Passwd, error) {
	var out []Passwd
	syscall_syscall(warpLibcSetpwentAddr, 0, 0, 0)
	for {
		p, _, _ := syscall_syscall(warpLibcGetpwentAddr, 0, 0, 0)
		if p == 0 {
			break
		}
		out = append(out, *(*cPasswd)(unsafe.Add(unsafe.Pointer(nil), p)).entry())
	}
	syscall_syscall(warpLibcEndpwentAddr, 0, 0, 0)
	return out, nil
}

func (realProc) Getgrnam(name string) (*Group, error) {
	b, err := syscall.BytePtrFromString(name)
	if err != nil {
		return nil, nil
	}
	var g cGroup
	if ok, err := lookupR(warpLibcGetgrnamRAddr, uintptr(unsafe.Pointer(b)), unsafe.Pointer(&g)); !ok || err != nil {
		return nil, err
	}
	return g.entry(), nil
}

func (realProc) Getgrgid(gid uint32) (*Group, error) {
	var g cGroup
	if ok, err := lookupR(warpLibcGetgrgidRAddr, uintptr(gid), unsafe.Pointer(&g)); !ok || err != nil {
		return nil, err
	}
	return g.entry(), nil
}

func (realProc) Getgrall() ([]Group, error) {
	var out []Group
	syscall_syscall(warpLibcSetgrentAddr, 0, 0, 0)
	for {
		g, _, _ := syscall_syscall(warpLibcGetgrentAddr, 0, 0, 0)
		if g == 0 {
			break
		}
		out = append(out, *(*cGroup)(unsafe.Add(unsafe.Pointer(nil), g)).entry())
	}
	syscall_syscall(warpLibcEndgrentAddr, 0, 0, 0)
	return out, nil
}
