package hostos

import "io/fs"

// UVOpener is a file system that opens a file as libuv's uv_fs_open does where that differs from
// OpenFile: on Windows (fs__open, src/win/fs.c) a handle that shares reading, writing and deleting,
// opened with FILE_FLAG_BACKUP_SEMANTICS so a directory opens for writing too, a new file read-only
// when perm after the C runtime's umask lacks write, and ERROR_FILE_EXISTS under O_CREAT without
// O_EXCL, a directory, failing EISDIR.
type UVOpener interface {
	OpenUV(name string, flag int, perm fs.FileMode) (File, error)
}

// OpenUV opens name on fsys as libuv does: by fsys's UVOpener, else by OpenFile, which is libuv's
// open on unix.
func OpenUV(fsys Fs, name string, flag int, perm fs.FileMode) (File, error) {
	if o, ok := fsys.(UVOpener); ok {
		return o.OpenUV(name, flag, perm)
	}
	return fsys.OpenFile(name, flag, perm)
}
