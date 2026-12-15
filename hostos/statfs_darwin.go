package hostos

import "golang.org/x/sys/unix"

// statfs is Apple's statvfs over statfs(2): the optimal transfer size as the block size, the
// fundamental block as the fragment, read-only and nosuid as the flags.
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
	var flag uint64
	if st.Flags&unix.MNT_RDONLY != 0 {
		flag |= 1
	}
	if st.Flags&unix.MNT_NOSUID != 0 {
		flag |= 2
	}
	return FSStat{Bsize: uint64(st.Iosize), Frsize: uint64(st.Bsize), Blocks: st.Blocks, Bfree: st.Bfree,
		Bavail: st.Bavail, Files: st.Files, Ffree: st.Ffree, Favail: st.Ffree, Flag: flag, Namemax: 255,
		Fsid: uint64(uint32(st.Fsid.Val[0])), Type: uint64(st.Type)}
}
