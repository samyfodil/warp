//go:build linux || darwin

package hostos

import (
	"bytes"
	"encoding/binary"
	"os"
	"unsafe"

	"golang.org/x/sys/unix"
)

// readDirents reads f's records with getdents(2) (getdirentries over readdir on macOS).
func readDirents(f *os.File) ([]Dirent, bool, error) {
	sc, err := f.SyscallConn()
	if err != nil {
		return nil, true, err
	}
	var ds []Dirent
	var rerr error
	buf := make([]byte, 64<<10)
	err = sc.Read(func(fd uintptr) bool {
		for {
			n, err := unix.ReadDirent(int(fd), buf)
			if err == unix.EINTR {
				continue
			}
			if err != nil {
				rerr = err
				return true
			}
			if n <= 0 {
				return true
			}
			ds = parseDirents(buf[:n], ds)
		}
	})
	if err == nil {
		err = rerr
	}
	return ds, true, err
}

const (
	direntIno    = int(unsafe.Offsetof(unix.Dirent{}.Ino))
	direntReclen = int(unsafe.Offsetof(unix.Dirent{}.Reclen))
	direntType   = int(unsafe.Offsetof(unix.Dirent{}.Type))
	direntName   = int(unsafe.Offsetof(unix.Dirent{}.Name))
)

// parseDirents appends the entries of the records in b, but "." and "..", and those a deletion left
// with no inode.
func parseDirents(b []byte, ds []Dirent) []Dirent {
	for len(b) > direntName {
		rl := int(binary.NativeEndian.Uint16(b[direntReclen:]))
		if rl <= direntName || rl > len(b) {
			break
		}
		rec := b[:rl]
		b = b[rl:]
		ino := binary.NativeEndian.Uint64(rec[direntIno:])
		name := rec[direntName:]
		if i := bytes.IndexByte(name, 0); i >= 0 {
			name = name[:i]
		}
		if ino == 0 || string(name) == "." || string(name) == ".." {
			continue
		}
		ds = append(ds, Dirent{Name: string(name), Ino: ino, Type: dtBits(rec[direntType])})
	}
	return ds
}

// dtBits are the S_IFMT bits of a DT_ type, 0 for DT_UNKNOWN.
func dtBits(t uint8) uint32 {
	switch t {
	case unix.DT_DIR:
		return unix.S_IFDIR
	case unix.DT_REG:
		return unix.S_IFREG
	case unix.DT_LNK:
		return unix.S_IFLNK
	case unix.DT_FIFO:
		return unix.S_IFIFO
	case unix.DT_SOCK:
		return unix.S_IFSOCK
	case unix.DT_CHR:
		return unix.S_IFCHR
	case unix.DT_BLK:
		return unix.S_IFBLK
	}
	return 0
}
