package hostos

import (
	"fmt"
	"os"
	"os/user"
	"runtime"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// What libuv's src/win/util.c reads.

var (
	kernel32                 = windows.NewLazySystemDLL("kernel32.dll")
	procGlobalMemoryStatusEx = kernel32.NewProc("GlobalMemoryStatusEx")
	procGetTickCount64       = kernel32.NewProc("GetTickCount64")
	ntdll                    = windows.NewLazySystemDLL("ntdll.dll")
	procNtQuerySystemInfo    = ntdll.NewProc("NtQuerySystemInformation")
)

// osInformation is uv_os_uname: "Windows_NT", the product name from the registry (with Windows 11
// told apart by its build number, as libuv does), major.minor.build, and the machine.
func (realProc) OSInfo() (OSInfo, error) {
	v := windows.RtlGetVersion()
	release := fmt.Sprintf("%d.%d.%d", v.MajorVersion, v.MinorVersion, v.BuildNumber)
	version := "Windows"
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows NT\CurrentVersion`, registry.QUERY_VALUE); err == nil {
		if name, _, err := k.GetStringValue("ProductName"); err == nil {
			version = name
			if v.MajorVersion == 10 && v.BuildNumber >= 22000 && strings.HasPrefix(name, "Windows 10") {
				version = "Windows 11" + strings.TrimPrefix(name, "Windows 10")
			}
		}
		if csd, _, err := k.GetStringValue("CSDVersion"); err == nil && csd != "" {
			version += " " + csd
		}
		k.Close()
	}
	machine := "x86_64"
	switch runtime.GOARCH {
	case "arm64":
		machine = "arm64"
	case "386":
		machine = "i686"
	}
	return OSInfo{"Windows_NT", version, release, machine}, nil
}

func (realProc) Uptime() (float64, error) {
	ms, _, _ := procGetTickCount64.Call()
	return float64(ms / 1000), nil
}

type memoryStatusEx struct {
	length, memoryLoad                        uint32
	totalPhys, availPhys, totalPageFile       uint64
	availPageFile, totalVirtual, availVirtual uint64
	availExtendedVirtual                      uint64
}

func memoryStatus() memoryStatusEx {
	var m memoryStatusEx
	m.length = uint32(unsafe.Sizeof(m))
	procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&m)))
	return m
}

func (realProc) TotalMem() uint64 { return memoryStatus().totalPhys }

func (realProc) FreeMem() uint64 { return memoryStatus().availPhys }

// systemProcessorPerformanceInformation is SYSTEM_PROCESSOR_PERFORMANCE_INFORMATION; the times are
// in 100 ns units and KernelTime includes IdleTime.
type systemProcessorPerformanceInformation struct {
	idleTime, kernelTime, userTime, dpcTime, interruptTime int64
	interruptCount                                         uint32
	_                                                      uint32
}

func (realProc) CPUs() ([]CPU, error) {
	n := runtime.NumCPU()
	info := make([]systemProcessorPerformanceInformation, n)
	size := uint32(len(info)) * uint32(unsafe.Sizeof(info[0]))
	var got uint32
	const systemProcessorPerformanceInformationClass = 8
	status, _, _ := procNtQuerySystemInfo.Call(systemProcessorPerformanceInformationClass,
		uintptr(unsafe.Pointer(&info[0])), uintptr(size), uintptr(unsafe.Pointer(&got)))
	if status != 0 {
		return nil, windows.NTStatus(status)
	}
	info = info[:int(got)/int(unsafe.Sizeof(info[0]))]
	cpus := make([]CPU, len(info))
	for i, p := range info {
		c := CPU{
			User: float64(p.userTime / 10000),
			Sys:  float64((p.kernelTime - p.idleTime) / 10000),
			Idle: float64(p.idleTime / 10000),
			Irq:  float64(p.interruptTime / 10000),
		}
		key := fmt.Sprintf(`HARDWARE\DESCRIPTION\System\CentralProcessor\%d`, i)
		if k, err := registry.OpenKey(registry.LOCAL_MACHINE, key, registry.QUERY_VALUE); err == nil {
			if mhz, _, err := k.GetIntegerValue("~MHz"); err == nil {
				c.Speed = int(mhz)
			}
			if name, _, err := k.GetStringValue("ProcessorNameString"); err == nil {
				c.Model = name
			}
			k.Close()
		}
		cpus[i] = c
	}
	return cpus, nil
}

// loadAvg: Windows has no load average; node reports zeros.
func (realProc) LoadAvg() [3]float64 { return [3]float64{} }

// getPasswd is uv_os_get_passwd on Windows: the user name and profile directory, uid and gid -1,
// no shell.
func (realProc) UserInfo() (UserInfo, error) {
	u, err := user.Current()
	if err != nil {
		return UserInfo{}, err
	}
	name := u.Username
	if i := strings.LastIndexByte(name, '\\'); i >= 0 {
		name = name[i+1:]
	}
	home := u.HomeDir
	if home == "" {
		home = os.Getenv("USERPROFILE")
	}
	return UserInfo{UID: -1, GID: -1, Username: name, Homedir: home}, nil
}

// libuv's mapping between priority classes and the nice-style values node takes.
func (realProc) ProcessPriority(pid int) (int, error) {
	h, err := processHandle(pid, windows.PROCESS_QUERY_LIMITED_INFORMATION)
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(h)
	class, err := windows.GetPriorityClass(h)
	if err != nil {
		return 0, err
	}
	switch class {
	case windows.REALTIME_PRIORITY_CLASS:
		return -20, nil
	case windows.HIGH_PRIORITY_CLASS:
		return -14, nil
	case windows.ABOVE_NORMAL_PRIORITY_CLASS:
		return -7, nil
	case windows.NORMAL_PRIORITY_CLASS:
		return 0, nil
	case windows.BELOW_NORMAL_PRIORITY_CLASS:
		return 10, nil
	}
	return 19, nil
}

func (realProc) SetProcessPriority(pid, prio int) error {
	var class uint32
	switch {
	case prio < -14:
		class = windows.REALTIME_PRIORITY_CLASS
	case prio < -7:
		class = windows.HIGH_PRIORITY_CLASS
	case prio < 0:
		class = windows.ABOVE_NORMAL_PRIORITY_CLASS
	case prio < 10:
		class = windows.NORMAL_PRIORITY_CLASS
	case prio < 19:
		class = windows.BELOW_NORMAL_PRIORITY_CLASS
	default:
		class = windows.IDLE_PRIORITY_CLASS
	}
	h, err := processHandle(pid, windows.PROCESS_SET_INFORMATION)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	return windows.SetPriorityClass(h, class)
}

func processHandle(pid int, access uint32) (windows.Handle, error) {
	if pid == 0 {
		pid = os.Getpid()
	}
	return windows.OpenProcess(access, false, uint32(pid))
}
