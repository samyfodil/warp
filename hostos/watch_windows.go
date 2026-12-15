package hostos

import (
	"strings"
	"sync/atomic"
	"unsafe"

	"golang.org/x/sys/windows"
)

// rdcwFilter is what libuv's uv_fs_event_start asks ReadDirectoryChangesW for.
const rdcwFilter = windows.FILE_NOTIFY_CHANGE_FILE_NAME | windows.FILE_NOTIFY_CHANGE_DIR_NAME |
	windows.FILE_NOTIFY_CHANGE_ATTRIBUTES | windows.FILE_NOTIFY_CHANGE_SIZE | windows.FILE_NOTIFY_CHANGE_LAST_WRITE |
	windows.FILE_NOTIFY_CHANGE_LAST_ACCESS | windows.FILE_NOTIFY_CHANGE_CREATION | windows.FILE_NOTIFY_CHANGE_SECURITY

// rdcwBuffer is libuv's uv_directory_watcher_buffer_size.
const rdcwBuffer = 4096

// rdcw is a watch as libuv's win/fs-event.c makes one: ReadDirectoryChangesW over a directory, or
// over a file's directory with the events of other entries left out, on a goroutine of its own.
type rdcw struct {
	h, ev, quit windows.Handle
	ov          windows.Overlapped
	buf         []byte
	dir         string
	file, short string // a watched file's name and its 8.3 name; "" for a directory
	recursive   bool
	events      func(PathEvent)
	stopped     atomic.Bool
}

// WatchPath is uv_fs_event_start on Windows.
func (realFs) WatchPath(path string, recursive bool, events func(PathEvent)) (func(), error) {
	p16, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	attr, err := windows.GetFileAttributes(p16)
	if err != nil {
		return nil, err
	}
	w := &rdcw{dir: path, recursive: recursive, events: events, buf: make([]byte, rdcwBuffer)}
	if attr&windows.FILE_ATTRIBUTE_DIRECTORY == 0 {
		i := strings.LastIndexAny(path, `\/`)
		w.dir, w.file = path[:i+1], path[i+1:]
		if short := shortPath(p16); short != "" {
			w.short = short[strings.LastIndexAny(short, `\/`)+1:]
		}
	}
	d16, err := windows.UTF16PtrFromString(w.dir)
	if err != nil {
		return nil, err
	}
	if w.h, err = windows.CreateFile(d16, windows.FILE_LIST_DIRECTORY,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OVERLAPPED, 0); err != nil {
		return nil, err
	}
	if w.ev, err = windows.CreateEvent(nil, 1, 0, nil); err == nil {
		w.quit, err = windows.CreateEvent(nil, 1, 0, nil)
	}
	if err == nil {
		w.ov.HEvent = w.ev
		err = w.read()
	}
	if err != nil {
		w.release()
		return nil, err
	}
	go w.run()
	return func() {
		if !w.stopped.Swap(true) {
			windows.SetEvent(w.quit)
		}
	}, nil
}

func shortPath(p *uint16) string {
	buf := make([]uint16, windows.MAX_PATH)
	n, err := windows.GetShortPathName(p, &buf[0], uint32(len(buf)))
	if err != nil || int(n) > len(buf) {
		return ""
	}
	return windows.UTF16ToString(buf[:n])
}

func (w *rdcw) read() error {
	return windows.ReadDirectoryChanges(w.h, &w.buf[0], uint32(len(w.buf)), w.recursive, rdcwFilter, nil, &w.ov, 0)
}

func (w *rdcw) release() {
	for _, h := range []windows.Handle{w.h, w.ev, w.quit} {
		if h != 0 {
			windows.CloseHandle(h)
		}
	}
}

func (w *rdcw) send(ev PathEvent) {
	if !w.stopped.Load() {
		w.events(ev)
	}
}

func (w *rdcw) run() {
	defer w.release()
	for {
		i, err := windows.WaitForMultipleObjects([]windows.Handle{w.ev, w.quit}, false, windows.INFINITE)
		if err != nil || i != windows.WAIT_OBJECT_0 {
			var n uint32
			windows.CancelIoEx(w.h, &w.ov)
			windows.GetOverlappedResult(w.h, &w.ov, &n, true)
			return
		}
		var n uint32
		err = windows.GetOverlappedResult(w.h, &w.ov, &n, false)
		windows.ResetEvent(w.ev)
		if err != nil {
			// The watched directory deleted fails the next read with access denied (libuv #4189).
			if err == windows.ERROR_ACCESS_DENIED && w.file == "" && !isDir(w.dir) {
				w.send(PathEvent{Name: w.dir[strings.LastIndexAny(strings.TrimRight(w.dir, `\/`), `\/`)+1:], Rename: true})
			} else {
				w.send(PathEvent{Err: err})
			}
			w.stopped.Store(true)
			return
		}
		if n == 0 {
			w.send(PathEvent{Change: true}) // the buffer overflowed: something changed
		} else {
			w.parse(n)
		}
		if err := w.read(); err != nil {
			w.send(PathEvent{Err: err})
			w.stopped.Store(true)
			return
		}
	}
}

func isDir(path string) bool {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return false
	}
	attr, err := windows.GetFileAttributes(p)
	return err == nil && attr&windows.FILE_ATTRIBUTE_DIRECTORY != 0
}

// parse reports the notifications in the buffer's first n bytes.
func (w *rdcw) parse(n uint32) {
	for off := uint32(0); off < n; {
		fi := (*windows.FileNotifyInformation)(unsafe.Pointer(&w.buf[off]))
		name := windows.UTF16ToString(unsafe.Slice(&fi.FileName, fi.FileNameLength/2))
		if w.file == "" || strings.EqualFold(name, w.file) || w.short != "" && strings.EqualFold(name, w.short) {
			ev := PathEvent{Name: w.file}
			if w.file == "" {
				ev.Name = name
				if fi.Action != windows.FILE_ACTION_REMOVED && fi.Action != windows.FILE_ACTION_RENAMED_OLD_NAME {
					ev.Name = w.longName(name)
				}
			}
			switch fi.Action {
			case windows.FILE_ACTION_ADDED, windows.FILE_ACTION_REMOVED, windows.FILE_ACTION_RENAMED_OLD_NAME,
				windows.FILE_ACTION_RENAMED_NEW_NAME:
				ev.Rename = true
				w.send(ev)
			case windows.FILE_ACTION_MODIFIED:
				ev.Change = true
				w.send(ev)
			}
		}
		if fi.NextEntryOffset == 0 {
			return
		}
		off += fi.NextEntryOffset
	}
}

// longName is name, relative to the watched directory, in its long form where it still exists.
func (w *rdcw) longName(name string) string {
	dir := strings.TrimRight(w.dir, `\/`)
	p, err := windows.UTF16PtrFromString(dir + `\` + name)
	if err != nil {
		return name
	}
	buf := make([]uint16, windows.MAX_PATH)
	k, err := windows.GetLongPathName(p, &buf[0], uint32(len(buf)))
	if err != nil || int(k) > len(buf) {
		return name
	}
	long := windows.UTF16ToString(buf[:k])
	if len(long) > len(dir) && strings.EqualFold(long[:len(dir)], dir) && strings.ContainsRune(`\/`, rune(long[len(dir)])) {
		return long[len(dir)+1:]
	}
	return name
}
