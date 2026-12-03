package runtime

import (
	"encoding/binary"
	"syscall"
	"unsafe"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
	"golang.org/x/sys/unix"
)

// macOS's PF_SYSTEM control sockets, the one family socketmodule.c knows there beyond inet and
// unix: struct sockaddr_ctl's bytes after sc_len and sc_family.

const (
	sunPathLen      = 104
	sunAbstract     = false
	sysprotoControl = 2 // SYSPROTO_CONTROL, <sys/sys_domain.h>
	// gaiNumericServZero is socketmodule.c's workaround for getaddrinfo crashing on a NULL or "0"
	// service with AI_NUMERICSERV: "00" is passed instead.
	gaiNumericServZero = true
)

var socketStrConsts = map[string]string{}

func (r *Runtime) familySockaddrArg(st mem.Ref, family int, v Value, caller string) (hostos.Sockaddr, error) {
	if family != unix.AF_SYSTEM {
		return nil, raise("OSError", "%s(): bad family", caller)
	}
	if r.ioInt(st, skProto) != sysprotoControl {
		return nil, raise("OSError", "%s(): unsupported PF_SYSTEM protocol", caller)
	}
	var id, unit uint64
	if u := r.unwrap(v); u.Kind == value.KindString {
		name, err := r.fsConverter(v)
		if err != nil {
			return nil, err
		}
		// struct ctl_info: a 32-bit id, then the name.
		var info [unsafe.Sizeof(unix.CtlInfo{})]byte
		if len(name) > len(info)-4 {
			return nil, raise("ValueError", "provided string is too long")
		}
		copy(info[4:], name)
		h, err := r.sockHost(st)
		if err != nil {
			return nil, err
		}
		fc, ok := hostCap[hostos.FileControl](r)
		if !ok {
			return nil, r.osErr(syscall.ENOSYS)
		}
		if _, err := fc.IoctlBuf(h, unix.CTLIOCGINFO, info[:]); err != nil {
			return nil, raise("OSError", "cannot find kernel control with provided name")
		}
		id = uint64(binary.NativeEndian.Uint32(info[:4]))
	} else if u.Kind != model.KTuple || r.parseTuple(r.tupleItems(u), "II", &id, &unit) != nil {
		return nil, raise("TypeError", "%s(): PF_SYSTEM address must be a str or a pair (id, unit)", caller)
	}
	sa := &hostos.SockaddrRaw{Family: unix.AF_SYSTEM, Data: make([]byte, unix.SizeofSockaddrCtl-2)}
	binary.NativeEndian.PutUint16(sa.Data[0:], unix.AF_SYS_CONTROL)
	binary.NativeEndian.PutUint32(sa.Data[2:], uint32(id))
	binary.NativeEndian.PutUint32(sa.Data[6:], uint32(unit))
	return sa, nil
}

func (r *Runtime) makeFamilySockaddr(a *hostos.SockaddrRaw, proto int) (Value, bool, error) {
	if a.Family != unix.AF_SYSTEM {
		return Value{}, false, nil
	}
	if proto != sysprotoControl || len(a.Data) < 10 {
		return Value{}, true, raise("ValueError", "Invalid address type")
	}
	v, err := r.newTuple([]Value{Int(int64(binary.NativeEndian.Uint32(a.Data[2:]))), Int(int64(binary.NativeEndian.Uint32(a.Data[6:])))})
	return v, true, err
}

// acceptsAddr is accept()'s address buffer, which every family takes here.
func acceptsAddr(family int) bool { return true }

// sendmsgAfalgDef registers socket.sendmsg_afalg, which only Linux has.
func sendmsgAfalgDef(cls string) {}
