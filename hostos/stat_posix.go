//go:build !windows

package hostos

import (
	"io/fs"
	"os"
)

func stat(name string) (fs.FileInfo, error)  { return os.Stat(name) }
func lstat(name string) (fs.FileInfo, error) { return os.Lstat(name) }
