package hostos

import (
	"bytes"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"unsafe"

	"golang.org/x/sys/unix"
)

// inotifyMask is what libuv's uv_fs_event_start asks inotify for.
const inotifyMask = unix.IN_ATTRIB | unix.IN_CREATE | unix.IN_MODIFY | unix.IN_DELETE | unix.IN_DELETE_SELF |
	unix.IN_MOVE_SELF | unix.IN_MOVED_FROM | unix.IN_MOVED_TO

// inotify is the process's inotify instance, as libuv keeps one per loop, read by a goroutine of
// its own: the watches by descriptor, each the path first watched and the watches of that file.
var inotify struct {
	mu      sync.Mutex
	f       *os.File // read through Go's poller; fd is its descriptor (f.Fd would make it blocking)
	fd      int
	watches map[int32]*inotifyWatch
}

type inotifyWatch struct {
	path string
	subs []*inotifySub
}

type inotifySub struct {
	events  func(PathEvent)
	stopped atomic.Bool
}

// WatchPath is uv_fs_event_start on Linux: an inotify watch of path, shared with the other watches
// of the same file; recursive is ignored, as libuv ignores it.
func (realFs) WatchPath(path string, recursive bool, events func(PathEvent)) (func(), error) {
	inotify.mu.Lock()
	defer inotify.mu.Unlock()
	if inotify.f == nil {
		fd, err := unix.InotifyInit1(unix.IN_NONBLOCK | unix.IN_CLOEXEC)
		if err != nil {
			return nil, err
		}
		inotify.f, inotify.fd = os.NewFile(uintptr(fd), "inotify"), fd
		inotify.watches = map[int32]*inotifyWatch{}
		go inotifyRead(inotify.f)
	}
	n, err := unix.InotifyAddWatch(inotify.fd, path, inotifyMask)
	if err != nil {
		return nil, err
	}
	wd := int32(n)
	w := inotify.watches[wd]
	if w == nil {
		w = &inotifyWatch{path: path}
		inotify.watches[wd] = w
	}
	s := &inotifySub{events: events}
	w.subs = append(w.subs, s)
	return func() { inotifyStop(wd, s) }, nil
}

// inotifyStop ends a watch; the file's last ends the inotify watch.
func inotifyStop(wd int32, s *inotifySub) {
	inotify.mu.Lock()
	defer inotify.mu.Unlock()
	if s.stopped.Swap(true) {
		return
	}
	w := inotify.watches[wd]
	if w == nil {
		return
	}
	w.subs = slices.DeleteFunc(w.subs, func(x *inotifySub) bool { return x == s })
	if len(w.subs) == 0 {
		delete(inotify.watches, wd)
		unix.InotifyRmWatch(inotify.fd, uint32(wd))
	}
}

// inotifyRead is uv__inotify_read: each event a change (attributes or contents) or a rename
// (anything else), named by the entry inotify names, else by the watched path's last element.
func inotifyRead(f *os.File) {
	buf := make([]byte, 16<<10)
	for {
		n, err := f.Read(buf)
		if err != nil {
			inotifyFail(f, err)
			return
		}
		for off := 0; off+unix.SizeofInotifyEvent <= n; {
			e := (*unix.InotifyEvent)(unsafe.Pointer(&buf[off]))
			raw := buf[off+unix.SizeofInotifyEvent : off+unix.SizeofInotifyEvent+int(e.Len)]
			off += unix.SizeofInotifyEvent + int(e.Len)
			ev := PathEvent{
				Change: e.Mask&(unix.IN_ATTRIB|unix.IN_MODIFY) != 0,
				Rename: e.Mask&^uint32(unix.IN_ATTRIB|unix.IN_MODIFY) != 0,
			}
			inotify.mu.Lock()
			w := inotify.watches[e.Wd]
			var subs []*inotifySub
			if w != nil {
				subs = slices.Clone(w.subs)
				if e.Len == 0 {
					ev.Name = w.path[strings.LastIndexByte(w.path, '/')+1:]
				}
			}
			inotify.mu.Unlock()
			if e.Len > 0 {
				if i := bytes.IndexByte(raw, 0); i >= 0 {
					raw = raw[:i]
				}
				ev.Name = string(raw)
			}
			for _, s := range subs {
				if !s.stopped.Load() {
					s.events(ev)
				}
			}
		}
	}
}

// inotifyFail ends every watch with err, the instance's read failing; the next watch makes another.
func inotifyFail(f *os.File, err error) {
	inotify.mu.Lock()
	var subs []*inotifySub
	if inotify.f == f {
		for _, w := range inotify.watches {
			subs = append(subs, w.subs...)
		}
		inotify.f, inotify.watches = nil, nil
		f.Close()
	}
	inotify.mu.Unlock()
	for _, s := range subs {
		if !s.stopped.Swap(true) {
			s.events(PathEvent{Err: err})
		}
	}
}
