package hostos

import "os"

// setProcessTitle names the process as libuv's uv_set_process_title does on Linux (prctl
// PR_SET_NAME): its name in /proc/self/comm, which ps and top show and the kernel cuts to 15 bytes.
// The thread group leader's comm is the process's, and any of its threads may write it. The command
// line's area libuv also writes over stays as it is: Go's os.Args and environment strings are that
// memory, which a write would change under them.
func setProcessTitle(title string) {
	f, err := os.OpenFile("/proc/self/comm", os.O_WRONLY, 0)
	if err != nil {
		return
	}
	// A name the kernel does not take leaves the old one, as a failed prctl does for libuv.
	f.WriteString(title)
	f.Close()
}
