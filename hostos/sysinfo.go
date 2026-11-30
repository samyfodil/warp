package hostos

import (
	"net"
	"runtime"
)

// SysInfo is a host that describes its machine and its user as libuv does for Node's os module:
// uv_os_uname, uv_uptime, uv_get_total_memory, uv_get_free_memory, uv_cpu_info, uv_loadavg,
// uv_available_parallelism, uv_interface_addresses, uv_os_getpriority / setpriority (nice values)
// and uv_os_get_passwd.
type SysInfo interface {
	OSInfo() (OSInfo, error)
	Uptime() (float64, error)
	TotalMem() uint64
	FreeMem() uint64
	CPUs() ([]CPU, error)
	LoadAvg() [3]float64
	AvailableParallelism() int
	InterfaceAddrs() ([]InterfaceAddr, error)
	ProcessPriority(pid int) (int, error)
	SetProcessPriority(pid, prio int) error
	UserInfo() (UserInfo, error)
}

// OSInfo is uv_utsname_t.
type OSInfo struct{ Sysname, Version, Release, Machine string }

// CPU is uv_cpu_info_t, its times in milliseconds.
type CPU struct {
	Model                      string
	Speed                      int
	User, Nice, Sys, Idle, Irq float64
}

// UserInfo is uv_passwd_t; Shell is nil where the system has none (Windows).
type UserInfo struct {
	UID, GID          int64
	Username, Homedir string
	Shell             *string
}

// InterfaceAddr is uv_interface_address_t: one address of an interface that is up and running.
type InterfaceAddr struct {
	Name, Addr, Mask, Family, MAC string
	Internal                      bool
	Scope                         int // an IPv6 link-local address's interface; 0 for other IPv6, -1 for IPv4
}

func (realProc) AvailableParallelism() int { return runtime.NumCPU() }

// InterfaceAddrs is uv_interface_addresses: an entry per address of every interface that is up and
// running, with the interface's MAC; IPv6 link-local addresses carry the interface as scope id.
func (realProc) InterfaceAddrs() ([]InterfaceAddr, error) {
	ifs, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	var out []InterfaceAddr
	for _, ifc := range ifs {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagRunning == 0 {
			continue
		}
		addrs, err := ifc.Addrs()
		if err != nil {
			continue
		}
		mac := "00:00:00:00:00:00"
		if len(ifc.HardwareAddr) == 6 {
			mac = ifc.HardwareAddr.String()
		}
		for _, a := range addrs {
			ipn, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			e := InterfaceAddr{Name: ifc.Name, MAC: mac, Internal: ifc.Flags&net.FlagLoopback != 0, Scope: -1}
			if v4 := ipn.IP.To4(); v4 != nil {
				e.Addr, e.Family = v4.String(), "IPv4"
				m := ipn.Mask
				if len(m) == 16 {
					m = m[12:]
				}
				e.Mask = net.IP(m).String()
			} else {
				e.Addr, e.Family = ipn.IP.String(), "IPv6"
				e.Mask = net.IP(ipn.Mask).String()
				e.Scope = 0
				if ipn.IP.IsLinkLocalUnicast() {
					e.Scope = ifc.Index
				}
			}
			out = append(out, e)
		}
	}
	return out, nil
}
