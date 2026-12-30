package hostos

import (
	"encoding/json"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

// TestSysconfMatchesLibc compares Sysconf, Confstr and Pathconf with the C library's, read through
// python3's ctypes, name by name.
func TestSysconfMatchesLibc(t *testing.T) {
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("no python3")
	}
	args := []string{py}
	// Under Rosetta the C library answers for the translated process's architecture (4 KiB pages
	// on amd64), so the python3 it is compared with runs translated too: the system's, which is
	// universal.
	if s, err := syscall.Sysctl("sysctl.proc_translated"); err == nil && len(s) > 0 && s[0] == 1 {
		args = []string{"/usr/bin/arch", "-x86_64", "/usr/bin/python3"}
	}
	out, err := exec.Command(args[0], append(args[1:], "-I", "-c", `import ctypes, json
libc = ctypes.CDLL(None, use_errno=True)
libc.sysconf.restype = ctypes.c_long
libc.pathconf.restype = ctypes.c_long
libc.confstr.restype = ctypes.c_size_t
r = {"sysconf": {}, "confstr": {}, "pathconf": {}}
for i in range(300):
    ctypes.set_errno(0)
    r["sysconf"][i] = [libc.sysconf(i), ctypes.get_errno()]
for i in list(range(200)) + list(range(65536, 65540)):
    b = ctypes.create_string_buffer(4096)
    ctypes.set_errno(0)
    n = libc.confstr(i, b, 4096)
    r["confstr"][i] = [b.value.decode() if n else None, ctypes.get_errno()]
for p in ["/", "/dev", "/tmp"]:
    for i in range(32):
        ctypes.set_errno(0)
        r["pathconf"][p + ":" + str(i)] = [libc.pathconf(p.encode(), i), ctypes.get_errno()]
print(json.dumps(r))`)...).Output()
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
		if n == 5 || n == 26 {
			// _SC_OPEN_MAX and _SC_STREAM_MAX follow RLIMIT_NOFILE, whose soft limit Go raises at
			// start-up; the python child runs with the original.
			continue
		}
		v, err := p.Sysconf(n)
		if v != w[0] || errno(err) != w[1] {
			t.Errorf("sysconf(%d) = %d, %v; libc %d, errno %d", n, v, err, w[0], w[1])
		}
	}
	for k, w := range want.Confstr {
		n, _ := strconv.Atoi(k)
		v, ok, err := p.Confstr(n)
		ws, has := w[0].(string)
		if has != ok || v != ws || !has && errno(err) != int64(w[1].(float64)) {
			t.Errorf("confstr(%d) = %q, %v, %v; libc %q, errno %v", n, v, ok, err, ws, w[1])
		}
	}
	for k, w := range want.Pathconf {
		i := strings.LastIndexByte(k, ':')
		n, _ := strconv.Atoi(k[i+1:])
		v, err := p.Pathconf(k[:i], n)
		if v != w[0] || errno(err) != w[1] {
			t.Errorf("pathconf(%q, %d) = %d, %v; libc %d, errno %d", k[:i], n, v, err, w[0], w[1])
		}
	}
}
