package runtime

import (
	"fmt"
	"strings"

	"github.com/samyfodil/warp/internal/mem"
)

// errno is Modules/errnomodule.c: each name it adds that the platform's C library defines, in its
// order (errno_tables.go, from gen/pyerrno), with errorcode the reverse map, a later name of a
// number replacing an earlier one as PyDict_SetItem does.

func lazyInit18() {
	spec("errno").consts = func(r *Runtime) ([]moduleConst, error) {
		code, err := r.newDict()
		if err != nil {
			return nil, err
		}
		var out []moduleConst
		for _, e := range r.errnos().names {
			out = append(out, moduleConst{e.name, Int(e.no)})
			s, err := r.newStr(e.name)
			if err != nil {
				return nil, err
			}
			if err := r.dictSet(mem.Ref(code.Payload), Int(e.no), s); err != nil {
				return nil, err
			}
		}
		return append(out, moduleConst{"errorcode", code}), nil
	}
}

type errnoName struct {
	name string
	no   int64
}

// errnoTable is a platform's errno names and strerror texts; unknown words a number the C library
// does not, with a %d for the number where it shows it.
type errnoTable struct {
	names   []errnoName
	text    map[int64]string
	unknown string

	byName map[string]int64
	class  map[int64]string
}

// errnos is the table of this run's platform.
func (r *Runtime) errnos() *errnoTable {
	if t, ok := errnoTables[r.platform()]; ok {
		return t
	}
	return &errnoTable{}
}

// errnoValue is the platform's number for the errno name, false where its C library has none.
func (r *Runtime) errnoValue(name string) (int64, bool) {
	no, ok := r.errnos().byName[name]
	return no, ok
}

// strerror is the platform's C library's message for an errno.
func (r *Runtime) strerror(no int64) string {
	t := r.errnos()
	if s, ok := t.text[no]; ok {
		return s
	}
	if strings.Contains(t.unknown, "%d") {
		return fmt.Sprintf(t.unknown, no)
	}
	return t.unknown
}

// errnoClasses is the OSError subclass each errno names (exceptions.c's ADD_ERRNO), by name: a
// platform's numbers decide which of them coincide.
var errnoClasses = []struct{ errno, class string }{
	{"EAGAIN", "BlockingIOError"}, {"EALREADY", "BlockingIOError"}, {"EINPROGRESS", "BlockingIOError"},
	{"EWOULDBLOCK", "BlockingIOError"}, {"EPIPE", "BrokenPipeError"}, {"ESHUTDOWN", "BrokenPipeError"},
	{"ECHILD", "ChildProcessError"}, {"ECONNABORTED", "ConnectionAbortedError"},
	{"ECONNREFUSED", "ConnectionRefusedError"}, {"ECONNRESET", "ConnectionResetError"},
	{"EEXIST", "FileExistsError"}, {"ENOENT", "FileNotFoundError"}, {"EISDIR", "IsADirectoryError"},
	{"ENOTDIR", "NotADirectoryError"}, {"EINTR", "InterruptedError"}, {"EACCES", "PermissionError"},
	{"EPERM", "PermissionError"}, {"ENOTCAPABLE", "PermissionError"}, {"ESRCH", "ProcessLookupError"},
	{"ETIMEDOUT", "TimeoutError"},
}

func lazyInit19() {
	for _, t := range errnoTables {
		t.byName = map[string]int64{}
		for _, e := range t.names {
			t.byName[e.name] = e.no
		}
		t.class = map[int64]string{}
		for _, c := range errnoClasses {
			if no, ok := t.byName[c.errno]; ok {
				t.class[no] = c.class
			}
		}
	}
}

func init() { lazyInits = append(lazyInits, lazyInit18, lazyInit19) }
