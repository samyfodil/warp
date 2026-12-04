package runtime

import (
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// Windows' address families socketmodule.c knows beyond inet, as raw sockaddr bytes after the
// family field: Bluetooth RFCOMM (SOCKADDR_BTH, packed: a 64-bit address, the service class GUID,
// the port) and Hyper-V sockets (SOCKADDR_HV: a reserved word, the VM's and the service's GUIDs).

const (
	// Windows' _socket has no AF_UNIX: the shared AF_UNIX code never runs there.
	sunPathLen         = 108
	sunAbstract        = false
	gaiNumericServZero = false
	sockaddrBthSize    = 30
	sockaddrHvSize     = 36
)

var socketStrConsts = map[string]string{
	"BDADDR_ANY": "00:00:00:00:00:00", "BDADDR_LOCAL": "00:00:00:FF:FF:FF",
	"HV_GUID_BROADCAST": "FFFFFFFF-FFFF-FFFF-FFFF-FFFFFFFFFFFF", "HV_GUID_CHILDREN": "90DB8B89-0D35-4F79-8CE9-49EA0AC8B7CD",
	"HV_GUID_LOOPBACK": "E0E16197-DD56-4A10-9195-5EE7A155A838", "HV_GUID_PARENT": "A42E7CDA-D03F-480C-9CC2-A4DE20ABB878",
	"HV_GUID_WILDCARD": "00000000-0000-0000-0000-000000000000", "HV_GUID_ZERO": "00000000-0000-0000-0000-000000000000",
}

func (r *Runtime) familySockaddrArg(st mem.Ref, family int, v Value, caller string) (hostos.Sockaddr, error) {
	proto := r.ioInt(st, skProto)
	u := r.unwrap(v)
	switch family {
	case r.sockConst("AF_BLUETOOTH"):
		if proto != r.sockConst("BTPROTO_RFCOMM") {
			return nil, raise("OSError", "%s(): unknown Bluetooth protocol", caller)
		}
		var s string
		var n int
		if u.Kind != model.KTuple || r.parseTuple(r.tupleItems(u), "si", &s, &n) != nil {
			return nil, raise("OSError", "%s(): wrong format", caller)
		}
		sa := &hostos.SockaddrRaw{Family: family, Data: make([]byte, sockaddrBthSize-2)}
		binary.LittleEndian.PutUint32(sa.Data[24:], uint32(n))
		return sa, setbdaddr(s, sa.Data[0:6])
	case r.sockConst("AF_HYPERV"):
		if proto != r.sockConst("HV_PROTOCOL_RAW") {
			return nil, raise("OSError", "%s(): unsupported AF_HYPERV protocol: %d", caller, proto)
		}
		if u.Kind != model.KTuple {
			return nil, raise("TypeError", "%s(): AF_HYPERV address must be tuple, not %s", caller, r.typeName(v))
		}
		items := r.tupleItems(u)
		if len(items) != 2 || r.unwrap(items[0]).Kind != value.KindString || r.unwrap(items[1]).Kind != value.KindString {
			return nil, raise("TypeError", "AF_HYPERV address must be a str tuple (vm_id, service_id)")
		}
		sa := &hostos.SockaddrRaw{Family: family, Data: make([]byte, sockaddrHvSize-2)}
		for i, name := range []string{"vm_id", "service_id"} {
			if !uuidFromString(r.m.ReadString(mem.Ref(r.unwrap(items[i]).Payload)), sa.Data[2+16*i:18+16*i]) {
				return nil, raise("ValueError", "%s(): AF_HYPERV address %s is not a valid UUID string", caller, name)
			}
		}
		return sa, nil
	}
	return nil, raise("OSError", "%s(): bad family", caller)
}

func (r *Runtime) makeFamilySockaddr(a *hostos.SockaddrRaw, proto int) (Value, bool, error) {
	d := a.Data
	switch a.Family {
	case r.sockConst("AF_BLUETOOTH"):
		if proto != r.sockConst("BTPROTO_RFCOMM") {
			return Value{}, true, raise("ValueError", "Unknown Bluetooth protocol")
		}
		d = append(d, make([]byte, max(0, sockaddrBthSize-2-len(d)))...)
		s, err := r.newStr(makebdaddr(d[0:6]))
		if err != nil {
			return Value{}, true, err
		}
		r.hold(s)
		v, err := r.newTuple([]Value{s, Int(int64(int32(binary.LittleEndian.Uint32(d[24:]))))})
		return v, true, err
	case r.sockConst("AF_HYPERV"):
		d = append(d, make([]byte, max(0, sockaddrHvSize-2-len(d)))...)
		var ids [2]Value
		for i := range ids {
			s, err := r.newStr(uuidToString(d[2+16*i : 18+16*i]))
			if err != nil {
				return Value{}, true, err
			}
			r.hold(s)
			ids[i] = s
		}
		v, err := r.newTuple(ids[:])
		return v, true, err
	}
	return Value{}, false, nil
}

// uuidFromString is UuidFromStringW: "xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx" into a GUID, whose first
// three fields are little-endian.
func uuidFromString(s string, g []byte) bool {
	if len(s) != 36 || s[8] != '-' || s[13] != '-' || s[18] != '-' || s[23] != '-' {
		return false
	}
	raw, err := hex.DecodeString(strings.ReplaceAll(s, "-", ""))
	if err != nil || len(raw) != 16 {
		return false
	}
	binary.LittleEndian.PutUint32(g[0:], binary.BigEndian.Uint32(raw[0:]))
	binary.LittleEndian.PutUint16(g[4:], binary.BigEndian.Uint16(raw[4:]))
	binary.LittleEndian.PutUint16(g[6:], binary.BigEndian.Uint16(raw[6:]))
	copy(g[8:16], raw[8:])
	return true
}

// uuidToString is UuidToStringW: the GUID in lowercase hex.
func uuidToString(g []byte) string {
	return fmt.Sprintf("%08x-%04x-%04x-%x-%x", binary.LittleEndian.Uint32(g[0:]), binary.LittleEndian.Uint16(g[4:]),
		binary.LittleEndian.Uint16(g[6:]), g[8:10], g[10:16])
}

// acceptsAddr is accept()'s address buffer, which every family takes here.
func acceptsAddr(family int) bool { return true }

// sendmsgAfalgDef registers socket.sendmsg_afalg, which only Linux has.
func sendmsgAfalgDef(cls string) {}
