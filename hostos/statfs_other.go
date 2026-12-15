//go:build !linux && !darwin && !windows

package hostos

import "syscall"

func statfs(name string) (FSStat, error) { return FSStat{}, syscall.ENOSYS }
