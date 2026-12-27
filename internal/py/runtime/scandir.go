package runtime

import (
	"io/fs"
	"path/filepath"
	"syscall"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
)

// os.scandir's DirEntry and ScandirIterator. An entry keeps its name and path as attributes, its
// type bits from the directory read in _type, and the stat results it fetched in _stat and _lstat,
// as CPython's does, so is_dir() costs no system call when the directory said.

var hostMembers = map[string][]member{}

func (r *Runtime) posixClass(name string) (Value, error) {
	if c, ok := r.hostClasses[name]; ok {
		return c, nil
	}
	c, err := r.goClass(r.publishedName("posix"), name, typeValue(tyObject), hostMembers[name])
	if err != nil {
		return Value{}, err
	}
	if r.hostClasses == nil {
		r.hostClasses = map[string]Value{}
	}
	r.forever(c)
	r.hostClasses[name] = c
	return c, nil
}

// scandirIter is the iterator over a directory's entries, read already: the entry names, their
// type bits and inodes are kept as a list of tuples the iterator walks.
func (r *Runtime) scandirIter(prefix string, asBytes bool, ents []hostos.Dirent, dirFd int) (Value, error) {
	cls, err := r.posixClass("ScandirIterator")
	if err != nil {
		return Value{}, err
	}
	it, err := r.newInstance(cls, None)
	if err != nil {
		return Value{}, err
	}
	items := make([]Value, 0, len(ents))
	for _, e := range ents {
		name, err := r.fsName(e.Name, asBytes)
		if err != nil {
			return Value{}, err
		}
		r.hold(name)
		p := prefix
		if p != "" && p[len(p)-1] != filepath.Separator {
			p += string(filepath.Separator)
		}
		p += e.Name
		path, err := r.fsName(p, asBytes)
		if err != nil {
			return Value{}, err
		}
		r.hold(path)
		ino, err := r.newUint64(e.Ino)
		if err != nil {
			return Value{}, err
		}
		t, err := r.newTuple([]Value{name, path, Int(int64(e.Type)), ino, Int(int64(dirFd))})
		if err != nil {
			return Value{}, err
		}
		items = append(items, r.held(t))
	}
	l, err := r.newList(items)
	if err != nil {
		return Value{}, err
	}
	if err := r.setAttr(it, "_ents", l); err != nil {
		return Value{}, err
	}
	return it, r.setAttr(it, "_i", Int(0))
}

func (r *Runtime) entryStat(self Value, follow bool) (Value, error) {
	key := "_lstat"
	if follow {
		key = "_stat"
	}
	if v := r.attr(self, key); v.Kind != 0 && v.Kind != model.KNone {
		return v, nil
	}
	if follow {
		// A link only is followed; an entry the directory gave no type is lstat'ed to tell.
		link, err := r.entryTest(self, false, syscall.S_IFLNK)
		if err != nil {
			return Value{}, err
		}
		if link != Bool(true) {
			return r.entryStat(self, false)
		}
	}
	pv := r.attr(self, "path")
	p := newPathT("stat", "path", false, false)
	if err := r.convertPath(p, pv); err != nil {
		return Value{}, err
	}
	host, err := r.at(p, int(int64(r.attr(self, "_dirfd").Payload)))
	var fi fs.FileInfo
	if err == nil {
		fi, err = r.statPath(host, follow)
	}
	if err != nil {
		return Value{}, r.osErr(err, pv)
	}
	st, err := r.statResult(fi, false)
	if err != nil {
		return Value{}, err
	}
	return st, r.setAttr(self, key, st)
}

func (r *Runtime) entryType(self Value) uint32 {
	return uint32(int64(r.attr(self, "_type").Payload))
}

// entryIs answers is_dir and is_file: from the type the directory gave, following a link only
// when asked, and false where the target is gone.
func (r *Runtime) entryIs(self Value, kw map[string]Value, want uint32) (Value, error) {
	follow := true
	if f, ok := kw["follow_symlinks"]; ok {
		t, err := r.truth(f)
		if err != nil {
			return Value{}, err
		}
		follow = t
	}
	return r.entryTest(self, follow, want)
}

// entryTest is DirEntry_test_mode: whether the entry's type is want, from the type the directory
// gave unless it gave none or a link is to be followed, and false where the file is gone.
func (r *Runtime) entryTest(self Value, follow bool, want uint32) (Value, error) {
	t := r.entryType(self)
	if t == 0 || t == syscall.S_IFLNK && follow {
		st, err := r.entryStat(self, follow)
		if err != nil {
			if pe, ok := err.(*PyError); ok && pe.Type == "FileNotFoundError" {
				return Bool(false), nil
			}
			return Value{}, err
		}
		t = uint32(int64(r.tupleItems(r.unwrap(st))[0].Payload)) & syscall.S_IFMT
	}
	return Bool(t == want), nil
}

func lazyInit81() {
	add := func(cls, name string, id int) { hostMembers[cls] = append(hostMembers[cls], member{name, id}) }
	followKw := func(name string, fn func(r *Runtime, self Value, kw map[string]Value) (Value, error)) int {
		return methodKw(name, func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
			if len(args) != 1 {
				return Value{}, raise("TypeError", "DirEntry.%s() takes no positional arguments", name)
			}
			kw := map[string]Value{}
			for i, k := range kwn {
				if k != "follow_symlinks" {
					return Value{}, raise("TypeError", "DirEntry.%s() got an unexpected keyword argument '%s'", name, k)
				}
				kw[k] = kwv[i]
			}
			return fn(r, args[0], kw)
		})
	}
	add("DirEntry", "is_dir", followKw("is_dir", func(r *Runtime, self Value, kw map[string]Value) (Value, error) {
		return r.entryIs(self, kw, syscall.S_IFDIR)
	}))
	add("DirEntry", "is_file", followKw("is_file", func(r *Runtime, self Value, kw map[string]Value) (Value, error) {
		return r.entryIs(self, kw, syscall.S_IFREG)
	}))
	add("DirEntry", "stat", followKw("stat", func(r *Runtime, self Value, kw map[string]Value) (Value, error) {
		follow := true
		if f, ok := kw["follow_symlinks"]; ok {
			t, err := r.truth(f)
			if err != nil {
				return Value{}, err
			}
			follow = t
		}
		return r.entryStat(self, follow)
	}))
	add("DirEntry", "is_symlink", methodFn("is_symlink", func(r *Runtime, args []Value) (Value, error) {
		if t := r.entryType(args[0]); t != 0 {
			return Bool(t == syscall.S_IFLNK), nil
		}
		return r.entryTest(args[0], false, syscall.S_IFLNK)
	}))
	add("DirEntry", "is_junction", methodFn("is_junction", func(r *Runtime, args []Value) (Value, error) {
		return Bool(false), nil
	}))
	add("DirEntry", "inode", methodFn("inode", func(r *Runtime, args []Value) (Value, error) {
		return r.attr(args[0], "_ino"), nil
	}))
	add("DirEntry", "__fspath__", methodFn("__fspath__", func(r *Runtime, args []Value) (Value, error) {
		return r.attr(args[0], "path"), nil
	}))
	add("DirEntry", "__repr__", methodFn("__repr__", func(r *Runtime, args []Value) (Value, error) {
		return r.newStr("<DirEntry " + r.repr(r.attr(args[0], "name")) + ">")
	}))
	next := func(r *Runtime, args []Value) (Value, error) {
		self := args[0]
		l, i := r.attr(self, "_ents"), int(int64(r.attr(self, "_i").Payload))
		if l.Kind != model.KList || i >= r.listLen(mem.Ref(l.Payload)) {
			return Value{}, raise("StopIteration", "")
		}
		t := r.tupleItems(r.listAt(mem.Ref(l.Payload), i))
		if err := r.setAttr(self, "_i", Int(int64(i+1))); err != nil {
			return Value{}, err
		}
		cls, err := r.posixClass("DirEntry")
		if err != nil {
			return Value{}, err
		}
		e, err := r.newInstance(cls, None)
		if err != nil {
			return Value{}, err
		}
		for k, name := range []string{"name", "path", "_type", "_ino", "_dirfd"} {
			if err := r.setAttr(e, name, t[k]); err != nil {
				return Value{}, err
			}
		}
		return e, nil
	}
	closeIt := func(r *Runtime, args []Value) (Value, error) {
		return None, r.setAttr(args[0], "_ents", None)
	}
	add("ScandirIterator", "__next__", methodFn("__next__", next))
	add("ScandirIterator", "__iter__", methodFn("__iter__", func(r *Runtime, args []Value) (Value, error) { return args[0], nil }))
	add("ScandirIterator", "__enter__", methodFn("__enter__", func(r *Runtime, args []Value) (Value, error) { return args[0], nil }))
	add("ScandirIterator", "close", methodFn("close", closeIt))
	add("ScandirIterator", "__exit__", methodFn("__exit__", closeIt))
}

func init() { lazyInits = append(lazyInits, lazyInit81) }
