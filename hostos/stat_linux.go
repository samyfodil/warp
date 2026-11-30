package hostos

import (
	"syscall"
	"time"
)

func fromStat(st *syscall.Stat_t) StatSys {
	return StatSys{Mode: uint32(st.Mode), Dev: uint64(st.Dev), Ino: st.Ino, Nlink: uint64(st.Nlink), Uid: uint64(st.Uid), Gid: uint64(st.Gid),
		Rdev: uint64(st.Rdev), Blksize: int64(st.Blksize), Blocks: st.Blocks,
		Atime: time.Unix(int64(st.Atim.Sec), int64(st.Atim.Nsec)), Ctime: time.Unix(int64(st.Ctim.Sec), int64(st.Ctim.Nsec))}
}
