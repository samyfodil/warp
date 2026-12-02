package runtime

import (
	"encoding/binary"
	"fmt"
	"math"
	"strings"
	"syscall"
	"unsafe"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"golang.org/x/sys/unix"
)

// The Linux address families socketmodule.c knows beyond inet and unix, as raw struct sockaddr_*
// bytes after the family field.

const (
	sunPathLen         = 108
	sunAbstract        = true
	gaiNumericServZero = false
)

// socketStrConsts are the module's str constants.
var socketStrConsts = map[string]string{"BDADDR_ANY": "00:00:00:00:00:00", "BDADDR_LOCAL": "00:00:00:FF:FF:FF"}

var ne = binary.NativeEndian

// rawSockaddr is a struct sockaddr of size bytes for family, the family field left out.
func rawSockaddr(family, size int) *hostos.SockaddrRaw {
	return &hostos.SockaddrRaw{Family: family, Data: make([]byte, size-2)}
}

// ifIndex is the SIOCGIFINDEX lookup: the index of the interface named name.
func (r *Runtime) ifIndex(name string) (int, error) {
	n, err := r.netHost()
	if err != nil {
		return 0, err
	}
	ifs, err := n.Interfaces()
	if err != nil {
		return 0, r.osErr(err)
	}
	for _, f := range ifs {
		if f.Name == name {
			return f.Index, nil
		}
	}
	return 0, r.osErr(syscall.ENODEV)
}

// ifName is the SIOCGIFNAME lookup: "" when no interface has the index.
func (r *Runtime) ifName(index int) string {
	n, err := r.netHost()
	if err != nil {
		return ""
	}
	ifs, err := n.Interfaces()
	if err != nil {
		return ""
	}
	for _, f := range ifs {
		if f.Index == index {
			return f.Name
		}
	}
	return ""
}

// setbdaddr is setbdaddr: "XX:XX:XX:XX:XX:XX" into bdaddr_t, which holds it backwards.
func setbdaddr(s string, b []byte) error {
	var o [6]uint
	var tail byte
	n, _ := fmt.Sscanf(s, "%X:%X:%X:%X:%X:%X%c", &o[5], &o[4], &o[3], &o[2], &o[1], &o[0], &tail)
	if n != 6 || (o[0]|o[1]|o[2]|o[3]|o[4]|o[5]) >= 256 {
		return raise("OSError", "bad bluetooth address")
	}
	for i := range o {
		b[i] = byte(o[i])
	}
	return nil
}

func makebdaddr(b []byte) string {
	return fmt.Sprintf("%02X:%02X:%02X:%02X:%02X:%02X", b[5], b[4], b[3], b[2], b[1], b[0])
}

// canIfIndex resolves an AF_CAN interface name, "" meaning any.
func (r *Runtime) canIfIndex(name string) (int, error) {
	switch {
	case name == "":
		return 0, nil
	case len(name) < unix.IFNAMSIZ:
		return r.ifIndex(name)
	}
	return 0, raise("OSError", "AF_CAN interface name too long")
}

// familySockaddrArg is getsockaddrarg for the families past inet and unix.
func (r *Runtime) familySockaddrArg(st mem.Ref, family int, v Value, caller string) (hostos.Sockaddr, error) {
	isTuple := r.unwrap(v)[0] == model.KTuple
	var items []Value
	if isTuple {
		items = r.tupleItems(r.unwrap(v))
	}
	mustTuple := func(what string) error {
		return raise("TypeError", "%s(): %s address must be tuple, not %s", caller, what, r.typeName(v))
	}
	fsName := func(dst *string) func(Value) error {
		return func(x Value) error {
			s, err := r.fsConverter(x)
			*dst = s
			return err
		}
	}
	proto := r.ioInt(st, skProto)
	notTuple := raise("SystemError", "new style getargs format but argument is not a tuple")
	switch family {
	case unix.AF_NETLINK:
		if !isTuple {
			return nil, mustTuple("AF_NETLINK")
		}
		var pid, groups uint64
		if err := r.parseTuple(items, "II;AF_NETLINK address must be a pair (pid, groups)", &pid, &groups); err != nil {
			return nil, err
		}
		sa := rawSockaddr(family, unix.SizeofSockaddrNetlink)
		ne.PutUint32(sa.Data[2:], uint32(pid))
		ne.PutUint32(sa.Data[6:], uint32(groups))
		return sa, nil
	case unix.AF_QIPCRTR, unix.AF_VSOCK:
		name := map[int]string{unix.AF_QIPCRTR: "AF_QIPCRTR", unix.AF_VSOCK: "AF_VSOCK"}[family]
		if !isTuple {
			return nil, raise("TypeError", "getsockaddrarg: %s address must be tuple, not %s", name, r.typeName(v))
		}
		var a, b uint64
		if err := r.parseTuple(items, "II:getsockaddrarg", &a, &b); err != nil {
			return nil, err
		}
		if family == unix.AF_QIPCRTR {
			sa := rawSockaddr(family, 12)
			ne.PutUint32(sa.Data[2:], uint32(a))
			ne.PutUint32(sa.Data[6:], uint32(b))
			return sa, nil
		}
		sa := rawSockaddr(family, unix.SizeofSockaddrVM)
		ne.PutUint32(sa.Data[2:], uint32(b))
		ne.PutUint32(sa.Data[6:], uint32(a))
		return sa, nil
	case unix.AF_BLUETOOTH:
		wrong := func(error) error { return raise("OSError", "%s(): wrong format", caller) }
		switch proto {
		case unix.BTPROTO_L2CAP, unix.BTPROTO_RFCOMM:
			if !isTuple {
				return nil, wrong(nil)
			}
			var s string
			var n int
			if err := r.parseTuple(items, "si", &s, &n); err != nil {
				return nil, wrong(err)
			}
			if proto == unix.BTPROTO_L2CAP {
				sa := rawSockaddr(family, unix.SizeofSockaddrL2)
				ne.PutUint16(sa.Data[0:], uint16(n))
				return sa, setbdaddr(s, sa.Data[2:8])
			}
			sa := rawSockaddr(family, unix.SizeofSockaddrRFCOMM)
			sa.Data[6] = byte(n)
			return sa, setbdaddr(s, sa.Data[0:6])
		case unix.BTPROTO_HCI:
			if !isTuple {
				return nil, wrong(nil)
			}
			var dev int
			if err := r.parseTuple(items, "i", &dev); err != nil {
				return nil, wrong(err)
			}
			// "i" stores a C int over the unsigned short hci_dev, and so over hci_channel too.
			sa := rawSockaddr(family, unix.SizeofSockaddrHCI)
			ne.PutUint32(sa.Data[0:], uint32(int32(dev)))
			return sa, nil
		case unix.BTPROTO_SCO:
			if r.unwrap(v)[0] != model.KBytes {
				return nil, wrong(nil)
			}
			sa := rawSockaddr(family, 8)
			return sa, setbdaddr(strings.SplitN(r.bytesOf(r.unwrap(v)), "\x00", 2)[0], sa.Data[0:6])
		}
		return nil, raise("OSError", "%s(): unknown Bluetooth protocol", caller)
	case unix.AF_PACKET:
		if !isTuple {
			return nil, mustTuple("AF_PACKET")
		}
		var ifname, haddr string
		var protoNumber int
		pkttype, hatype := unix.PACKET_HOST, 0
		hasAddr := false
		if len(items) == 5 {
			hasAddr = true
		}
		if err := r.parseTuple(items, "si|iiy*;AF_PACKET address must be a tuple of two to five elements",
			&ifname, &protoNumber, &pkttype, &hatype, &haddr); err != nil {
			if r.errIs(err, "OverflowError") {
				return nil, raise("OverflowError", "%s(): address argument out of range", caller)
			}
			return nil, err
		}
		if len(ifname) >= unix.IFNAMSIZ {
			ifname = ifname[:unix.IFNAMSIZ-1]
		}
		idx, err := r.ifIndex(ifname)
		if err != nil {
			return nil, err
		}
		if hasAddr && len(haddr) > 8 {
			return nil, raise("ValueError", "Hardware address must be 8 bytes or less")
		}
		if protoNumber < 0 || protoNumber > 0xffff {
			return nil, raise("OverflowError", "%s(): proto must be 0-65535.", caller)
		}
		sa := rawSockaddr(family, unix.SizeofSockaddrLinklayer)
		binary.BigEndian.PutUint16(sa.Data[0:], uint16(protoNumber))
		ne.PutUint32(sa.Data[2:], uint32(int32(idx)))
		ne.PutUint16(sa.Data[6:], uint16(hatype))
		sa.Data[8] = byte(pkttype)
		sa.Data[9] = byte(len(haddr))
		copy(sa.Data[10:], haddr)
		return sa, nil
	case unix.AF_TIPC:
		if !isTuple {
			return nil, mustTuple("AF_TIPC")
		}
		var atype, v1, v2, v3 uint64
		scope := uint64(unix.TIPC_CLUSTER_SCOPE)
		if err := r.parseTuple(items, "IIII|I;AF_TIPC address must be a tuple (addr_type, v1, v2, v3[, scope])",
			&atype, &v1, &v2, &v3, &scope); err != nil {
			return nil, err
		}
		sa := rawSockaddr(family, unix.SizeofSockaddrTIPC)
		sa.Data[0], sa.Data[1] = byte(atype), byte(scope)
		switch atype {
		case unix.TIPC_ADDR_NAMESEQ:
			ne.PutUint32(sa.Data[2:], uint32(v1))
			ne.PutUint32(sa.Data[6:], uint32(v2))
			ne.PutUint32(sa.Data[10:], uint32(v3))
		case unix.TIPC_ADDR_NAME:
			ne.PutUint32(sa.Data[2:], uint32(v1))
			ne.PutUint32(sa.Data[6:], uint32(v2))
		case unix.TIPC_ADDR_ID:
			ne.PutUint32(sa.Data[6:], uint32(v1))
			ne.PutUint32(sa.Data[2:], uint32(v2))
		default:
			return nil, raise("TypeError", "Invalid address type")
		}
		return sa, nil
	case unix.AF_CAN:
		var ifname string
		sa := rawSockaddr(family, unix.SizeofSockaddrCAN)
		switch proto {
		case unix.CAN_RAW, unix.CAN_BCM:
			if !isTuple {
				return nil, mustTuple("AF_CAN")
			}
			if err := r.parseTuple(items, "O&;AF_CAN address must be a tuple (interface, )", fsName(&ifname)); err != nil {
				return nil, err
			}
		case unix.CAN_ISOTP:
			if !isTuple {
				return nil, notTuple
			}
			var rx, tx uint64
			if err := r.parseTuple(items, "O&kk", fsName(&ifname), &rx, &tx); err != nil {
				return nil, err
			}
			ne.PutUint32(sa.Data[6:], uint32(rx))
			ne.PutUint32(sa.Data[10:], uint32(tx))
		case unix.CAN_J1939:
			if !isTuple {
				return nil, notTuple
			}
			var name, pgn, addr uint64
			if err := r.parseTuple(items, "O&KIB", fsName(&ifname), &name, &pgn, &addr); err != nil {
				return nil, err
			}
			ne.PutUint64(sa.Data[6:], name)
			ne.PutUint32(sa.Data[14:], uint32(pgn))
			sa.Data[18] = byte(addr)
		default:
			return nil, raise("OSError", "%s(): unsupported CAN protocol", caller)
		}
		idx, err := r.canIfIndex(ifname)
		if err != nil {
			return nil, err
		}
		ne.PutUint32(sa.Data[2:], uint32(int32(idx)))
		return sa, nil
	case unix.AF_ALG:
		if !isTuple {
			return nil, mustTuple("AF_ALG")
		}
		var typ, name string
		var feat, mask uint64
		if err := r.parseTuple(items, "ss|HH;AF_ALG address must be a tuple (type, name[, feat[, mask]])",
			&typ, &name, &feat, &mask); err != nil {
			return nil, err
		}
		sa := rawSockaddr(family, unix.SizeofSockaddrALG)
		if len(typ) >= 14 {
			return nil, raise("ValueError", "AF_ALG type too long.")
		}
		copy(sa.Data[0:14], typ)
		if len(name) >= 64 {
			return nil, raise("ValueError", "AF_ALG name too long.")
		}
		ne.PutUint32(sa.Data[14:], uint32(feat))
		ne.PutUint32(sa.Data[18:], uint32(mask))
		copy(sa.Data[22:], name)
		return sa, nil
	case unix.AF_RDS:
		return r.inetSockaddrArg(v, unix.AF_INET, caller)
	}
	return nil, raise("OSError", "%s(): bad family", caller)
}

// makeFamilySockaddr is makesockaddr for the families past inet and unix; false for one it does not
// know, which makesockaddr gives as (family, sa_data).
func (r *Runtime) makeFamilySockaddr(a *hostos.SockaddrRaw, proto int) (Value, bool, error) {
	d := a.Data
	need := func(n int) []byte {
		if len(d) < n {
			d = append(d, make([]byte, n-len(d))...)
		}
		return d
	}
	tuple := func(vals ...any) (Value, bool, error) {
		out := make([]Value, len(vals))
		for i, x := range vals {
			switch x := x.(type) {
			case int:
				out[i] = Int(int64(x))
			case uint32:
				out[i] = Int(int64(x))
			case uint64:
				v, err := r.newUint64(x)
				if err != nil {
					return Value{}, true, err
				}
				out[i] = v
			case string:
				v, err := r.newStr(x)
				if err != nil {
					return Value{}, true, err
				}
				out[i] = v
			case Value:
				out[i] = x
			case []byte:
				v, err := r.newBytes(string(x))
				if err != nil {
					return Value{}, true, err
				}
				out[i] = v
			}
			r.hold(out[i])
		}
		v, err := r.newTuple(out)
		return v, true, err
	}
	u32 := func(off int) uint32 { return ne.Uint32(need(off + 4)[off:]) }
	switch a.Family {
	case unix.AF_NETLINK, unix.AF_QIPCRTR:
		return tuple(u32(2), u32(6))
	case unix.AF_VSOCK:
		return tuple(u32(6), u32(2))
	case unix.AF_BLUETOOTH:
		switch proto {
		case unix.BTPROTO_L2CAP:
			need(8)
			return tuple(makebdaddr(d[2:8]), int(ne.Uint16(d[0:])))
		case unix.BTPROTO_RFCOMM:
			need(7)
			return tuple(makebdaddr(d[0:6]), int(d[6]))
		case unix.BTPROTO_HCI:
			need(2)
			return tuple(int(ne.Uint16(d[0:])))
		case unix.BTPROTO_SCO:
			need(6)
			v, err := r.newStr(makebdaddr(d[0:6]))
			return v, true, err
		}
		return Value{}, true, raise("ValueError", "Unknown Bluetooth protocol")
	case unix.AF_PACKET:
		need(18)
		ifname := ""
		if idx := int(int32(ne.Uint32(d[2:]))); idx != 0 {
			ifname = r.ifName(idx)
		}
		halen := min(int(d[9]), 8)
		return tuple(ifname, int(binary.BigEndian.Uint16(d[0:])), int(d[8]), int(ne.Uint16(d[6:])), d[10:10+halen])
	case unix.AF_TIPC:
		need(14)
		scope := uint32(int32(int8(d[1])))
		switch d[0] {
		case unix.TIPC_ADDR_NAMESEQ:
			return tuple(int(d[0]), u32(2), u32(6), u32(10), scope)
		case unix.TIPC_ADDR_NAME:
			return tuple(int(d[0]), u32(2), u32(6), u32(6), scope)
		case unix.TIPC_ADDR_ID:
			return tuple(int(d[0]), u32(6), u32(2), 0, scope)
		}
		return Value{}, true, raise("ValueError", "Invalid address type")
	case unix.AF_CAN:
		need(22)
		ifname := ""
		if idx := int(int32(ne.Uint32(d[2:]))); idx != 0 {
			ifname = r.ifName(idx)
		}
		name := r.fsDecode(ifname)
		switch proto {
		case unix.CAN_ISOTP:
			return tuple(name, uint64(u32(6)), uint64(u32(10)))
		case unix.CAN_J1939:
			return tuple(name, ne.Uint64(d[6:]), u32(14), int(d[18]))
		}
		return tuple(name)
	case unix.AF_ALG:
		need(86)
		cstr := func(b []byte) []byte {
			if i := strings.IndexByte(string(b), 0); i >= 0 {
				return b[:i]
			}
			return b
		}
		typ, err := r.decodeFrom(string(cstr(d[0:14])), "utf-8", "strict")
		if err != nil {
			return Value{}, true, err
		}
		r.hold(typ)
		name, err := r.decodeFrom(string(cstr(d[22:86])), "utf-8", "strict")
		if err != nil {
			return Value{}, true, err
		}
		r.hold(name)
		return tuple(typ, name, int(ne.Uint32(d[14:])&0xffff), int(ne.Uint32(d[18:])&0xffff))
	}
	return Value{}, false, nil
}

// acceptsAddr is false for AF_ALG, whose accept() aborts when given an address buffer.
func acceptsAddr(family int) bool { return family != unix.AF_ALG }

// sendmsgAfalgDef registers socket.sendmsg_afalg (sock_sendmsg_afalg): sendmsg with the AF_ALG
// operation, initialization vector and associated-data length as control messages.
func sendmsgAfalgDef(cls string) {
	p := &clinicParser{"sendmsg_afalg", 0, []string{"msg", "op", "iv", "assoclen", "flags"}}
	ioKw(cls, "sendmsg_afalg", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		st, err := r.sockSelf(args[0], "sendmsg_afalg")
		if err != nil {
			return Value{}, err
		}
		if r.ioInt(st, skFamily) != unix.AF_ALG {
			return Value{}, raise("OSError", "algset is only supported for AF_ALG")
		}
		a, err := p.unpackKw(args[1:], kwn, kwv, 0, 1, 0)
		if err != nil {
			return Value{}, err
		}
		mustInt := func(v Value, name string) error {
			if !isIntLike(r.unwrap(v)) {
				return raise("TypeError", "sendmsg_afalg() argument '%s' must be int, not %s", name, r.typeName(v))
			}
			return nil
		}
		op := -1
		if a[1][0] != 0 {
			if err := mustInt(a[1], "op"); err != nil {
				return Value{}, err
			}
			if n, err := r.clinicLong(a[1]); err == nil && n <= math.MaxInt32 && n >= 0 {
				op = int(n)
			}
		}
		var iv string
		hasIV := false
		if a[2][0] != 0 {
			var msg string
			if msg, err = r.convertSimple('y', "*", a[2], &iv); err != nil {
				return Value{}, err
			}
			if msg != "" {
				return Value{}, raise("TypeError", "sendmsg_afalg() argument 'iv' %s", msg)
			}
			hasIV = true
		}
		assoclen := -1
		if a[3][0] != 0 {
			if err := mustInt(a[3], "assoclen"); err != nil {
				return Value{}, err
			}
		}
		flags := 0
		if a[4][0] != 0 {
			if err := r.parseTuple(a[4:5], "i:sendmsg_afalg", &flags); err != nil {
				return Value{}, err
			}
		}
		if op < 0 {
			return Value{}, raise("TypeError", "Invalid or missing argument 'op'")
		}
		if a[3][0] != 0 {
			n, err := r.clinicLong(a[3])
			if err == nil && (n > math.MaxInt32 || n < math.MinInt32) {
				err = raise("OverflowError", "Python int too large to convert to C int")
			}
			if err != nil {
				return Value{}, err
			}
			if n < 0 {
				return Value{}, raise("TypeError", "assoclen must be positive")
			}
			assoclen = int(n)
		}
		var data []byte
		if a[0][0] != 0 {
			if data, err = r.sendmsgIovec(a[0]); err != nil {
				return Value{}, err
			}
		}
		u32 := make([]byte, 4)
		ne.PutUint32(u32, uint32(op))
		oob := cmsg(nil, unix.SOL_ALG, unix.ALG_SET_OP, u32, unix.CmsgLen(4))
		if hasIV {
			b := make([]byte, 4+len(iv))
			ne.PutUint32(b, uint32(len(iv)))
			copy(b[4:], iv)
			// socketmodule.c sets this one's cmsg_len to CMSG_SPACE, padding included.
			oob = cmsg(oob, unix.SOL_ALG, unix.ALG_SET_IV, b, unix.CmsgSpace(len(b)))
		}
		if assoclen >= 0 {
			ne.PutUint32(u32, uint32(assoclen))
			oob = cmsg(oob, unix.SOL_ALG, unix.ALG_SET_AEAD_ASSOCLEN, u32, unix.CmsgLen(4))
		}
		n, err := r.netHost()
		if err != nil {
			return Value{}, err
		}
		var sent int
		if err := r.sockCall(st, true, false, dontWait(r.sockTimeoutNow(st), flags), func(h int) error {
			var err error
			sent, err = n.Sendmsg(h, data, oob, nil, flags)
			return err
		}); err != nil {
			return Value{}, err
		}
		return Int(int64(sent)), nil
	})
}

// cmsg appends a control message of the given cmsg_len, padded to CMSG_SPACE.
func cmsg(oob []byte, level, typ int, data []byte, clen int) []byte {
	off := len(oob)
	oob = append(oob, make([]byte, unix.CmsgSpace(len(data)))...)
	h := (*unix.Cmsghdr)(unsafe.Pointer(&oob[off]))
	h.Level, h.Type = int32(level), int32(typ)
	h.SetLen(clen)
	copy(oob[off+cmsgDataOff:], data)
	return oob
}
