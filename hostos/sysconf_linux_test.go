package hostos

import (
	"encoding/json"
	"os/exec"
	"runtime"
	"strconv"
	"testing"

	"golang.org/x/sys/unix"
)

// TestSysconfMatchesGlibc compares Sysconf, Confstr and Pathconf with the host's glibc, read through
// python3's ctypes, name by name. glibc's version strings are left out: warp links no C library.
// Both run on one CPU: a hybrid processor's cores answer the cache leaves differently.
func TestSysconfMatchesGlibc(t *testing.T) {
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("no python3")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var set unix.CPUSet
	if err := unix.SchedGetaffinity(0, &set); err != nil {
		t.Fatal(err)
	}
	for cpu := 0; cpu < len(set)*64; cpu++ {
		if set.IsSet(cpu) {
			var one unix.CPUSet
			one.Set(cpu)
			if err := unix.SchedSetaffinity(0, &one); err != nil {
				t.Fatal(err)
			}
			defer unix.SchedSetaffinity(0, &set)
			break
		}
	}
	out, err := exec.Command(py, "-I", "-c", `import ctypes, json
libc = ctypes.CDLL(None, use_errno=True)
libc.sysconf.restype = ctypes.c_long
libc.pathconf.restype = ctypes.c_long
libc.confstr.restype = ctypes.c_size_t
r = {"sysconf": {}, "confstr": {}, "pathconf": {}}
for i in range(400):
    ctypes.set_errno(0)
    r["sysconf"][i] = [libc.sysconf(i), ctypes.get_errno()]
for i in range(1200):
    b = ctypes.create_string_buffer(4096)
    ctypes.set_errno(0)
    n = libc.confstr(i, b, 4096)
    r["confstr"][i] = [b.value.decode() if n else None, ctypes.get_errno()]
for p in ["/", "/proc", "/dev", "/tmp"]:
    for i in range(24):
        ctypes.set_errno(0)
        r["pathconf"][p + ":" + str(i)] = [libc.pathconf(p.encode(), i), ctypes.get_errno()]
print(json.dumps(r))`).Output()
	if err != nil {
		t.Skip("python3 ctypes:", err)
	}
	var want struct {
		Sysconf  map[string][2]int64       `json:"sysconf"`
		Confstr  map[string][2]interface{} `json:"confstr"`
		Pathconf map[string][2]int64       `json:"pathconf"`
	}
	if err := json.Unmarshal(out, &want); err != nil {
		t.Fatal(err)
	}
	var p realProc
	errno := func(err error) int64 {
		if err == nil {
			return 0
		}
		return int64(Errno(err))
	}
	for k, w := range want.Sysconf {
		n, _ := strconv.Atoi(k)
		if n == scAvphysPages || n == scOpenMax {
			// Free memory moves between the reads; RLIMIT_NOFILE's soft limit is raised by Go at
			// start-up, and the python child runs with the original.
			continue
		}
		v, err := p.Sysconf(n)
		if w[1] != 0 && w[1] != 22 {
			continue
		}
		if v != w[0] || errno(err) != w[1] {
			t.Errorf("sysconf(%d) = %d, %v; glibc %d, errno %d", n, v, err, w[0], w[1])
		}
	}
	for k, w := range want.Confstr {
		n, _ := strconv.Atoi(k)
		if n == csGNULibc || n == csGNUPthread {
			continue
		}
		v, ok, err := p.Confstr(n)
		werr := int64(w[1].(float64))
		if werr == 22 {
			if err == nil {
				t.Errorf("confstr(%d) = %q; glibc EINVAL", n, v)
			}
			continue
		}
		ws, _ := w[0].(string)
		if !ok || v != ws {
			t.Errorf("confstr(%d) = %q, %v; glibc %q", n, v, ok, ws)
		}
	}
	for k, w := range want.Pathconf {
		var path string
		var n int
		for i := len(k) - 1; i >= 0; i-- {
			if k[i] == ':' {
				path, n = k[:i], func() int { x, _ := strconv.Atoi(k[i+1:]); return x }()
				break
			}
		}
		v, err := p.Pathconf(path, n)
		if v != w[0] || errno(err) != w[1] {
			t.Errorf("pathconf(%q, %d) = %d, %v; glibc %d, errno %d", path, n, v, err, w[0], w[1])
		}
	}
}
