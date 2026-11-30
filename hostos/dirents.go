package hostos

import (
	"io/fs"
	"os"
)

// Dirent is a directory entry as readdir(3) gives it: its name, its inode, and its type as the
// S_IFMT bits of a mode, 0 where the directory does not say (DT_UNKNOWN).
type Dirent struct {
	Name string
	Ino  uint64
	Type uint32
}

// ReadDirents reads directory f's entries as readdir(3) gives them. A host directory's own records
// name each entry's type and inode, with no stat per entry: one can fail where the name is listed (a
// kqueue's under macOS's /dev/fd). Another file system's entries are typed and stat'ed as it lists them.
func ReadDirents(f File) ([]Dirent, error) {
	if of, ok := f.(*os.File); ok {
		if ds, ok, err := readDirents(of); ok {
			return ds, err
		}
	}
	es, err := f.ReadDir(-1)
	if err != nil {
		return nil, err
	}
	ds := make([]Dirent, len(es))
	for i, e := range es {
		ds[i] = Dirent{Name: e.Name(), Type: typeBits(e.Type())}
		if info, err := e.Info(); err == nil {
			ds[i].Ino = SysOf(info).Ino
		}
	}
	return ds, nil
}

// typeBits are the S_IFMT bits of a file type.
func typeBits(t fs.FileMode) uint32 {
	switch {
	case t&fs.ModeDir != 0:
		return 0o040000
	case t&fs.ModeSymlink != 0:
		return 0o120000
	case t&fs.ModeNamedPipe != 0:
		return 0o010000
	case t&fs.ModeSocket != 0:
		return 0o140000
	case t&fs.ModeCharDevice != 0:
		return 0o020000
	case t&fs.ModeDevice != 0:
		return 0o060000
	}
	return 0o100000
}
