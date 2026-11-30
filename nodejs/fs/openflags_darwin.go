package fs

import "syscall"

const uvFSOFilemap = 0

// openFlags are the open flags node defines on macOS after O_CREAT, O_EXCL and UV_FS_O_FILEMAP.
var openFlags = []fsConstant{{"O_NOCTTY", syscall.O_NOCTTY}, {"O_TRUNC", syscall.O_TRUNC}, {"O_APPEND", syscall.O_APPEND},
	{"O_DIRECTORY", syscall.O_DIRECTORY}, {"O_NOFOLLOW", syscall.O_NOFOLLOW}, {"O_SYNC", syscall.O_SYNC},
	{"O_DSYNC", syscall.O_DSYNC}, {"O_SYMLINK", syscall.O_SYMLINK}, {"O_NONBLOCK", syscall.O_NONBLOCK}}
