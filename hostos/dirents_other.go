//go:build !(linux || darwin)

package hostos

import "os"

func readDirents(*os.File) ([]Dirent, bool, error) { return nil, false, nil }
