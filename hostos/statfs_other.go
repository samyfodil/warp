//go:build !linux && !darwin

package hostos

import "syscall"

func statfs(name string) (FSStat, error) { return FSStat{}, syscall.ENOSYS }
