//go:build !linux && !darwin && !windows

package hostos

import (
	"io/fs"
	"os"
	"runtime"
	"syscall"
)

func access(name string, mode uint32) error {
	if _, err := os.Stat(name); err != nil {
		return err
	}
	return nil
}

func getwd() (string, error) { return os.Getwd() }

func umask(mask int) int { return syscall.Umask(mask) }

func terminal(fd uintptr) (bool, int, int) { return false, 0, 0 }

func sysOf(fi fs.FileInfo) (StatSys, bool) { return StatSys{}, false }

func uname() [5]string {
	h, _ := os.Hostname()
	return [5]string{runtime.GOOS, h, "", "", runtime.GOARCH}
}
