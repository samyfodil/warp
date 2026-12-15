package hostos

// PathWatcher is a host that reports changes to a path as they happen, as libuv's uv_fs_event_t
// does: inotify on Linux, kqueue on macOS, ReadDirectoryChangesW on Windows.
type PathWatcher interface {
	// WatchPath watches path, a file, or a directory and its entries; with recursive, every entry
	// under the directory, where the host watches trees (not Linux, where libuv does not). Each
	// change goes to events, called from a goroutine of the watch's, until stop returns; a watch
	// that fails once started sends one event with Err set, and no more.
	WatchPath(path string, recursive bool, events func(PathEvent)) (stop func(), err error)
}

// PathEvent is a change a PathWatcher reports.
type PathEvent struct {
	// Name is the entry changed, relative to the watched directory (with the host's separator),
	// or the watched file's own name; "" when the host does not say.
	Name   string
	Rename bool // an entry appeared, went or was renamed (UV_RENAME)
	Change bool // contents or attributes changed (UV_CHANGE)
	Err    error
}
