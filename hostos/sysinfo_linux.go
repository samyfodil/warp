package hostos

import (
	"bufio"
	"os"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

// What libuv's src/unix/linux.c reads.

func (realProc) OSInfo() (OSInfo, error) {
	var u unix.Utsname
	if err := unix.Uname(&u); err != nil {
		return OSInfo{}, err
	}
	return OSInfo{unix.ByteSliceToString(u.Sysname[:]), unix.ByteSliceToString(u.Version[:]),
		unix.ByteSliceToString(u.Release[:]), unix.ByteSliceToString(u.Machine[:])}, nil
}

// uptime is /proc/uptime's first field, in seconds, as uv_uptime reads it.
func (realProc) Uptime() (float64, error) {
	b, err := os.ReadFile("/proc/uptime")
	if err != nil {
		var info unix.Sysinfo_t
		if serr := unix.Sysinfo(&info); serr != nil {
			return 0, err
		}
		return float64(info.Uptime), nil
	}
	f := strings.Fields(string(b))
	if len(f) == 0 {
		return 0, syscall.ENOSYS
	}
	return strconv.ParseFloat(f[0], 64)
}

// meminfo is a /proc/meminfo field in bytes, 0 when it is missing.
func meminfo(field string) uint64 {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		name, rest, ok := strings.Cut(sc.Text(), ":")
		if !ok || name != field {
			continue
		}
		kb, err := strconv.ParseUint(strings.TrimSuffix(strings.TrimSpace(rest), " kB"), 10, 64)
		if err != nil {
			return 0
		}
		return kb * 1024
	}
	return 0
}

func (realProc) TotalMem() uint64 {
	if n := meminfo("MemTotal"); n != 0 {
		return n
	}
	var info unix.Sysinfo_t
	if unix.Sysinfo(&info) == nil {
		return uint64(info.Totalram) * uint64(info.Unit)
	}
	return 0
}

// freeMem is MemAvailable, which uv_get_free_memory reports.
func (realProc) FreeMem() uint64 {
	if n := meminfo("MemAvailable"); n != 0 {
		return n
	}
	var info unix.Sysinfo_t
	if unix.Sysinfo(&info) == nil {
		return uint64(info.Freeram) * uint64(info.Unit)
	}
	return 0
}

// cpuInfos is uv_cpu_info: the online CPUs of /proc/stat, their times in milliseconds (clock
// ticks at 100 Hz), their model from /proc/cpuinfo and speed from cpufreq.
func (realProc) CPUs() ([]CPU, error) {
	stat, err := os.ReadFile("/proc/stat")
	if err != nil {
		return nil, err
	}
	var models []string
	if b, err := os.ReadFile("/proc/cpuinfo"); err == nil {
		for _, line := range strings.Split(string(b), "\n") {
			k, v, ok := strings.Cut(line, ":")
			if !ok {
				continue
			}
			switch strings.TrimSpace(k) {
			case "model name", "Processor":
				models = append(models, strings.TrimSpace(v))
			}
		}
	}
	const msPerTick = 1000 / 100 // sysconf(_SC_CLK_TCK) is 100 on Linux
	var cpus []CPU
	for _, line := range strings.Split(string(stat), "\n") {
		f := strings.Fields(line)
		if len(f) < 8 || !strings.HasPrefix(f[0], "cpu") || f[0] == "cpu" {
			continue
		}
		n, err := strconv.Atoi(f[0][3:])
		if err != nil {
			continue
		}
		t := make([]float64, 7)
		for i := range t {
			v, _ := strconv.ParseUint(f[i+1], 10, 64)
			t[i] = float64(v * msPerTick)
		}
		c := CPU{User: t[0], Nice: t[1], Sys: t[2], Idle: t[3], Irq: t[5], Model: "unknown"}
		if n < len(models) {
			c.Model = models[n]
		} else if len(models) > 0 {
			c.Model = models[len(models)-1]
		}
		if b, err := os.ReadFile("/sys/devices/system/cpu/cpu" + strconv.Itoa(n) + "/cpufreq/scaling_cur_freq"); err == nil {
			if khz, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil {
				c.Speed = khz / 1000
			}
		}
		cpus = append(cpus, c)
	}
	return cpus, nil
}

// loadAvg is /proc/loadavg's three averages.
func (realProc) LoadAvg() [3]float64 {
	var avg [3]float64
	b, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return avg
	}
	f := strings.Fields(string(b))
	for i := 0; i < 3 && i < len(f); i++ {
		avg[i], _ = strconv.ParseFloat(f[i], 64)
	}
	return avg
}

// The getpriority system call answers 20 - nice (1..40); the C library's, which libuv calls,
// answers the nice value.
func (realProc) ProcessPriority(pid int) (int, error) {
	p, err := unix.Getpriority(unix.PRIO_PROCESS, pid)
	if err != nil {
		return 0, err
	}
	return 20 - p, nil
}
