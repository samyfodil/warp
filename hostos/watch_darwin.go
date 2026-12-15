package hostos

import (
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"

	"golang.org/x/sys/unix"
)

// macOS watches, read from the process's one kqueue by a goroutine of its own. A file is libuv's
// kqueue watch of it: a change for its attributes or its growth, a rename for anything else, named
// by its current name. A directory is what libuv's FSEvents stream reports, which a program
// without cgo cannot receive (FSEvents calls back on a thread of its own): each entry that
// appears, goes or is replaced a rename, each entry whose contents or attributes change a change,
// named relative to the directory, and with recursive the same under every directory below it. The
// directories are rescanned when kqueue says their entries changed, and each entry has a kqueue
// watch of its own.
var kq struct {
	mu    sync.Mutex
	fd    int
	nodes map[int]*kqNode // by descriptor
}

const kqFlags = unix.NOTE_DELETE | unix.NOTE_WRITE | unix.NOTE_EXTEND | unix.NOTE_ATTRIB | unix.NOTE_RENAME |
	unix.NOTE_REVOKE

type kqWatch struct {
	events    func(PathEvent)
	recursive bool
	dir       bool // the watched path is a directory
	root      *kqNode
	stopped   atomic.Bool
}

// kqNode is a watched file or directory: its path, its name relative to the watched directory,
// and for a directory its entries' inodes as last scanned and the nodes of those watched.
type kqNode struct {
	w        *kqWatch
	fd       int
	path     string
	rel      string
	isDir    bool
	entries  map[string]uint64
	children map[string]*kqNode
}

type kqDelivery struct {
	w  *kqWatch
	ev PathEvent
}

// WatchPath is uv_fs_event_start on macOS.
func (realFs) WatchPath(path string, recursive bool, events func(PathEvent)) (func(), error) {
	kq.mu.Lock()
	defer kq.mu.Unlock()
	if kq.nodes == nil {
		fd, err := unix.Kqueue()
		if err != nil {
			return nil, err
		}
		unix.CloseOnExec(fd)
		kq.fd, kq.nodes = fd, map[int]*kqNode{}
		go kqRead(fd)
	}
	var st unix.Stat_t
	if err := unix.Stat(path, &st); err != nil {
		return nil, err
	}
	w := &kqWatch{events: events, recursive: recursive, dir: st.Mode&unix.S_IFMT == unix.S_IFDIR}
	root, err := kqOpen(w, path, "", w.dir)
	if err != nil {
		return nil, err
	}
	w.root = root
	if w.dir {
		kqScan(root, nil)
	}
	return func() {
		kq.mu.Lock()
		defer kq.mu.Unlock()
		if !w.stopped.Swap(true) {
			kqClose(w.root)
		}
	}, nil
}

// kqOpen starts watching path, a node of w's.
func kqOpen(w *kqWatch, path, rel string, isDir bool) (*kqNode, error) {
	fd, err := unix.Open(path, unix.O_EVTONLY|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	var ev unix.Kevent_t
	unix.SetKevent(&ev, fd, unix.EVFILT_VNODE, unix.EV_ADD|unix.EV_CLEAR|unix.EV_ENABLE)
	ev.Fflags = kqFlags
	if _, err := unix.Kevent(kq.fd, []unix.Kevent_t{ev}, nil, nil); err != nil {
		unix.Close(fd)
		return nil, err
	}
	n := &kqNode{w: w, fd: fd, path: path, rel: rel, isDir: isDir}
	if isDir {
		n.entries, n.children = map[string]uint64{}, map[string]*kqNode{}
	}
	kq.nodes[fd] = n
	return n, nil
}

// kqClose stops watching n and what is under it.
func kqClose(n *kqNode) {
	for _, c := range n.children {
		kqClose(c)
	}
	delete(kq.nodes, n.fd)
	unix.Close(n.fd)
}

// kqScan reads directory n's entries again: with out nil (the first scan of a directory, the
// watch's own or one that appeared) silently, else each difference a rename into out. Its regular
// files and directories are watched, and with recursive the directories' entries too.
func kqScan(n *kqNode, out *[]kqDelivery) {
	w := n.w
	ents, err := os.ReadDir(n.path)
	if err != nil {
		ents = nil
	}
	now := make(map[string]uint64, len(ents))
	for _, e := range ents {
		var ino uint64
		if fi, err := e.Info(); err == nil {
			if st, ok := fi.Sys().(*syscall.Stat_t); ok {
				ino = st.Ino
			}
		}
		now[e.Name()] = ino
	}
	rel := func(name string) string {
		if n.rel == "" {
			return name
		}
		return n.rel + "/" + name
	}
	var gone []string
	for name, ino := range n.entries {
		if cur, ok := now[name]; !ok || cur != ino {
			gone = append(gone, name)
		}
	}
	slices.Sort(gone)
	for _, name := range gone {
		if c := n.children[name]; c != nil {
			kqClose(c)
			delete(n.children, name)
		}
		if out != nil {
			*out = append(*out, kqDelivery{w, PathEvent{Name: rel(name), Rename: true}})
		}
	}
	for _, e := range ents {
		name := e.Name()
		if ino, ok := n.entries[name]; ok && ino == now[name] {
			continue
		}
		if out != nil {
			*out = append(*out, kqDelivery{w, PathEvent{Name: rel(name), Rename: true}})
		}
		t := e.Type()
		if !t.IsRegular() && !t.IsDir() {
			continue
		}
		c, err := kqOpen(w, n.path+"/"+name, rel(name), t.IsDir())
		if err != nil {
			continue
		}
		n.children[name] = c
		if c.isDir && w.recursive {
			kqScan(c, nil)
		}
	}
	n.entries = now
}

// kqRead takes the kqueue's events as they come.
func kqRead(fd int) {
	evs := make([]unix.Kevent_t, 64)
	for {
		k, err := unix.Kevent(fd, nil, evs, nil)
		if err != nil {
			if err == unix.EINTR {
				continue
			}
			kqFail(err)
			return
		}
		var out []kqDelivery
		kq.mu.Lock()
		for _, ev := range evs[:k] {
			n := kq.nodes[int(ev.Ident)]
			if n == nil || n.w.stopped.Load() {
				continue
			}
			kqEvent(n, ev.Fflags, &out)
		}
		kq.mu.Unlock()
		for _, d := range out {
			if !d.w.stopped.Load() {
				d.w.events(d.ev)
			}
		}
	}
}

// kqEvent is what fflags on n make of it.
func kqEvent(n *kqNode, fflags uint32, out *[]kqDelivery) {
	w := n.w
	if !w.dir {
		var name string
		if p, err := (realProc{}).FdPath(n.fd); err == nil {
			name = p[strings.LastIndexByte(p, '/')+1:]
		}
		change := fflags&(unix.NOTE_ATTRIB|unix.NOTE_EXTEND) != 0
		*out = append(*out, kqDelivery{w, PathEvent{Name: name, Change: change, Rename: !change}})
		return
	}
	if n.isDir && fflags&unix.NOTE_WRITE != 0 && (n == w.root || w.recursive) {
		kqScan(n, out)
	}
	if n == w.root || fflags&(unix.NOTE_DELETE|unix.NOTE_RENAME|unix.NOTE_REVOKE) != 0 {
		return // the directory itself, or an entry going, which its directory's rescan reports
	}
	mask := uint32(unix.NOTE_EXTEND | unix.NOTE_ATTRIB)
	if !n.isDir {
		mask |= unix.NOTE_WRITE
	}
	if fflags&mask != 0 {
		*out = append(*out, kqDelivery{w, PathEvent{Name: n.rel, Change: true}})
	}
}

// kqFail ends every watch with err, the kqueue failing; the next watch makes another.
func kqFail(err error) {
	kq.mu.Lock()
	var ws []*kqWatch
	for _, n := range kq.nodes {
		if n.w.root == n {
			ws = append(ws, n.w)
		}
		unix.Close(n.fd)
	}
	unix.Close(kq.fd)
	kq.nodes = nil
	kq.mu.Unlock()
	for _, w := range ws {
		if !w.stopped.Swap(true) {
			w.events(PathEvent{Err: err})
		}
	}
}
