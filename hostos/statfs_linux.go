package hostos

import "golang.org/x/sys/unix"

// statfs is glibc's statvfs over statfs(2): the mount flags without ST_VALID, and the two fsid
// words as one.
func statfs(name string) (FSStat, error) {
	var st unix.Statfs_t
	if err := unix.Statfs(name, &st); err != nil {
		return FSStat{}, err
	}
	return fsStat(&st), nil
}

// FstatFS is fstatvfs(3), the same over fstatfs(2).
func (realProc) FstatFS(fd int) (FSStat, error) {
	var st unix.Statfs_t
	if err := unix.Fstatfs(fd, &st); err != nil {
		return FSStat{}, err
	}
	return fsStat(&st), nil
}

func fsStat(st *unix.Statfs_t) FSStat {
	const stValid = 0x20
	flag := uint64(st.Flags)
	if flag&stValid != 0 {
		flag ^= stValid
	}
	return FSStat{Bsize: uint64(st.Bsize), Frsize: uint64(st.Frsize), Blocks: st.Blocks, Bfree: st.Bfree,
		Bavail: st.Bavail, Files: st.Files, Ffree: st.Ffree, Favail: st.Ffree, Flag: flag, Namemax: uint64(st.Namelen),
		Fsid: uint64(uint32(st.Fsid.Val[0])) | uint64(uint32(st.Fsid.Val[1]))<<32, Type: uint64(st.Type)}
}
