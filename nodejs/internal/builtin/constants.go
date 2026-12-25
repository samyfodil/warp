package builtin

import (
	"slices"
	"sync"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
)

// internalBinding('constants'): node's src/node_constants.cc. The os group is built here, from the
// platform's errno and signal numbers (constants_*.go); other groups (fs) are added by the packages
// that own them (RegisterConstants).

// errnoNames, signalNames and priorities are node_constants.cc's lists, in its order; a platform
// gets the names it defines.
var errnoNames = []string{
	"E2BIG", "EACCES", "EADDRINUSE", "EADDRNOTAVAIL", "EAFNOSUPPORT", "EAGAIN", "EALREADY", "EBADF",
	"EBADMSG", "EBUSY", "ECANCELED", "ECHILD", "ECONNABORTED", "ECONNREFUSED", "ECONNRESET", "EDEADLK",
	"EDESTADDRREQ", "EDOM", "EDQUOT", "EEXIST", "EFAULT", "EFBIG", "EHOSTUNREACH", "EIDRM", "EILSEQ",
	"EINPROGRESS", "EINTR", "EINVAL", "EIO", "EISCONN", "EISDIR", "ELOOP", "EMFILE", "EMLINK", "EMSGSIZE",
	"EMULTIHOP", "ENAMETOOLONG", "ENETDOWN", "ENETRESET", "ENETUNREACH", "ENFILE", "ENOBUFS", "ENODATA",
	"ENODEV", "ENOENT", "ENOEXEC", "ENOLCK", "ENOLINK", "ENOMEM", "ENOMSG", "ENOPROTOOPT", "ENOSPC",
	"ENOSR", "ENOSTR", "ENOSYS", "ENOTCONN", "ENOTDIR", "ENOTEMPTY", "ENOTSOCK", "ENOTSUP", "ENOTTY",
	"ENXIO", "EOPNOTSUPP", "EOVERFLOW", "EPERM", "EPIPE", "EPROTO", "EPROTONOSUPPORT", "EPROTOTYPE",
	"ERANGE", "EROFS", "ESPIPE", "ESRCH", "ESTALE", "ETIME", "ETIMEDOUT", "ETXTBSY", "EWOULDBLOCK", "EXDEV",
}

var signalNames = []string{
	"SIGHUP", "SIGINT", "SIGQUIT", "SIGILL", "SIGTRAP", "SIGABRT", "SIGIOT", "SIGBUS", "SIGFPE", "SIGKILL",
	"SIGUSR1", "SIGSEGV", "SIGUSR2", "SIGPIPE", "SIGALRM", "SIGTERM", "SIGCHLD", "SIGSTKFLT", "SIGCONT",
	"SIGSTOP", "SIGTSTP", "SIGBREAK", "SIGTTIN", "SIGTTOU", "SIGURG", "SIGXCPU", "SIGXFSZ", "SIGVTALRM",
	"SIGPROF", "SIGWINCH", "SIGIO", "SIGPOLL", "SIGLOST", "SIGPWR", "SIGINFO", "SIGSYS", "SIGUNUSED",
}

var priorities = []struct {
	name  string
	value int
}{
	{"PRIORITY_LOW", 19}, {"PRIORITY_BELOW_NORMAL", 10}, {"PRIORITY_NORMAL", 0},
	{"PRIORITY_ABOVE_NORMAL", -7}, {"PRIORITY_HIGH", -14}, {"PRIORITY_HIGHEST", -20},
}

type namedInt struct {
	name  string
	value int
}

// Errnos is the platform's errno constants (os.constants.errno), in node's order.
func Errnos() []namedInt {
	var out []namedInt
	for _, n := range errnoNames {
		if v, ok := errnoValue(n); ok {
			out = append(out, namedInt{n, v})
		}
	}
	return append(out, extraErrnos...)
}

// ErrnoValue is the platform's errno named name (os.constants.errno's).
func ErrnoValue(name string) (int, bool) { return errnoValue(name) }

// ErrnoName is the name node gives errno n (the first in its list), or "".
func ErrnoName(n int) string {
	for _, e := range Errnos() {
		if e.value == n {
			return e.name
		}
	}
	return ""
}

// Signals is the platform's signal constants (os.constants.signals), in node's order.
func Signals() []namedInt {
	var out []namedInt
	for _, n := range signalNames {
		if v, ok := signalValue(n); ok {
			out = append(out, namedInt{n, v})
		}
	}
	return out
}

// SignalNumber is the number of the signal named name on this platform.
func SignalNumber(name string) (int, bool) { return signalValue(name) }

// SignalName is the name node gives signal number n (the first in node's list), or "".
func SignalName(n int) string {
	for _, s := range Signals() {
		if s.value == n {
			return s.name
		}
	}
	return ""
}

var (
	constMu     sync.Mutex
	constGroups = map[string]func(*js.Runtime) (js.Value, error){}
	constOrder  []string
)

// RegisterConstants adds the group name to internalBinding('constants'), built by fn per Runtime.
func RegisterConstants(name string, fn func(*js.Runtime) (js.Value, error)) {
	constMu.Lock()
	defer constMu.Unlock()
	if _, ok := constGroups[name]; !ok {
		constOrder = append(constOrder, name)
	}
	constGroups[name] = fn
}

// nodeConstRank is where node_constants.cc puts group name, whichever package registers it first.
func nodeConstRank(name string) int {
	if i := slices.Index([]string{"os", "fs", "crypto", "zlib", "trace"}, name); i >= 0 {
		return i
	}
	return 5
}

// ConstantsObject is an empty object as node_constants.cc makes each of its objects: with a null
// prototype.
func ConstantsObject(r *js.Runtime) (js.Value, error) {
	null, err := r.ToValue(nil)
	if err != nil {
		return js.Value{}, err
	}
	return r.NewObjectWithPrototype(null)
}

// DefineConstant defines o[name] = v as NODE_DEFINE_CONSTANT does: read-only and not deletable.
func DefineConstant(r *js.Runtime, o js.Value, name string, v any) error {
	val, err := r.ToValue(v)
	if err != nil {
		return err
	}
	return o.DefineDataProperty(name, val, false, true, false)
}

func object(r *js.Runtime, kv []namedInt) (js.Value, error) {
	o, err := ConstantsObject(r)
	if err != nil {
		return js.Value{}, err
	}
	for _, e := range kv {
		if err := DefineConstant(r, o, e.name, e.value); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

func osConstants(r *js.Runtime) (js.Value, error) {
	o, err := ConstantsObject(r)
	if err != nil {
		return js.Value{}, err
	}
	if err := DefineConstant(r, o, "UV_UDP_REUSEADDR", 4); err != nil {
		return js.Value{}, err
	}
	pri := make([]namedInt, len(priorities))
	for i, p := range priorities {
		pri[i] = namedInt{p.name, p.value}
	}
	for _, g := range []struct {
		name string
		kv   []namedInt
	}{{"dlopen", dlopenConstants}, {"errno", Errnos()}, {"signals", Signals()}, {"priority", pri}} {
		group, err := object(r, g.kv)
		if err != nil {
			return js.Value{}, err
		}
		if err := o.Set(g.name, group); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

// UVErrno is libuv's number for the code name (UV_ENOENT is -ENOENT on unix, -4058 on Windows),
// and whether libuv has that code.
func UVErrno(name string) (int, bool) {
	for _, e := range uvErrors {
		if e.name == name {
			if v, ok := errnoValue(name); ok && uvUsesErrno {
				return -v, true
			}
			return e.fallback, true
		}
	}
	return 0, false
}

// UVMessage is uv_strerror's text for the code name.
func UVMessage(name string) string {
	for _, e := range uvErrors {
		if e.name == name {
			return e.msg
		}
	}
	return "unknown error"
}

func init() {
	RegisterConstants("os", osConstants)
	RegisterConstants("crypto", cryptoConstants)
	RegisterBinding("constants", func(r *js.Runtime) (js.Value, error) {
		o, err := ConstantsObject(r)
		if err != nil {
			return js.Value{}, err
		}
		constMu.Lock()
		order := slices.SortedStableFunc(slices.Values(constOrder), func(a, b string) int {
			return nodeConstRank(a) - nodeConstRank(b)
		})
		constMu.Unlock()
		for _, name := range order {
			group, err := constGroups[name](r)
			if err != nil {
				return js.Value{}, err
			}
			if err := o.Set(name, group); err != nil {
				return js.Value{}, err
			}
		}
		return o, nil
	})
	// internalBinding('uv'): libuv's error codes. errname(n) and getErrorMap() (n -> [name,
	// message]), and UV_<code> for each.
	RegisterBinding("uv", func(r *js.Runtime) (js.Value, error) {
		o, err := r.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		err = goutil.SetFunc(r, o, "errname", func(call js.FunctionCall) (js.Value, error) {
			n, err := call.Argument(0).ToInteger()
			if err != nil {
				return js.Value{}, err
			}
			for _, e := range uvErrors {
				if v, _ := UVErrno(e.name); v == int(n) {
					return r.ToValue(e.name)
				}
			}
			return r.ToValue("Unknown system error " + call.Argument(0).String())
		})
		if err != nil {
			return js.Value{}, err
		}
		for _, e := range uvErrors {
			n, _ := UVErrno(e.name)
			if err := o.Set("UV_"+e.name, n); err != nil {
				return js.Value{}, err
			}
		}
		err = goutil.SetFunc(r, o, "getErrorMap", func(call js.FunctionCall) (js.Value, error) {
			mapCtor, err := r.Get("Map")
			if err != nil {
				return js.Value{}, err
			}
			m, err := r.New(mapCtor)
			if err != nil {
				return js.Value{}, err
			}
			set, err := m.Get("set")
			if err != nil {
				return js.Value{}, err
			}
			for _, e := range uvErrors {
				n, _ := UVErrno(e.name)
				key, err := r.ToValue(n)
				if err != nil {
					return js.Value{}, err
				}
				entry, err := r.ToValue([]string{e.name, e.msg})
				if err != nil {
					return js.Value{}, err
				}
				if _, err := r.Call(set, m, key, entry); err != nil {
					return js.Value{}, err
				}
			}
			return m, nil
		})
		if err != nil {
			return js.Value{}, err
		}
		err = goutil.SetFunc(r, o, "getErrorMessage", func(call js.FunctionCall) (js.Value, error) {
			n, err := call.Argument(0).ToInteger()
			if err != nil {
				return js.Value{}, err
			}
			for _, e := range uvErrors {
				if v, _ := UVErrno(e.name); v == int(n) {
					return r.ToValue(e.msg)
				}
			}
			return r.ToValue("Unknown system error " + call.Argument(0).String())
		})
		return o, err
	})
}

// requireConstants is node's lib/constants.js: os's dlopen, errno, priority and signal constants,
// then fs's and crypto's, copied in that order onto exports, which is then frozen.
func requireConstants(r *js.Runtime, module js.Value) error {
	c, err := Binding(r, "constants")
	if err != nil {
		return err
	}
	exports, err := module.Get("exports")
	if err != nil {
		return err
	}
	os, err := c.Get("os")
	if err != nil {
		return err
	}
	var sources []js.Value
	for _, g := range []struct {
		from js.Value
		name string
	}{{os, "dlopen"}, {os, "errno"}, {os, "priority"}, {os, "signals"}, {c, "fs"}, {c, "crypto"}} {
		src, err := g.from.Get(g.name)
		if err != nil {
			return err
		}
		sources = append(sources, src)
	}
	for _, src := range sources {
		keys, err := src.Keys()
		if err != nil {
			return err
		}
		for _, k := range keys {
			v, err := src.Get(k)
			if err != nil {
				return err
			}
			if err := exports.Set(k, v); err != nil {
				return err
			}
		}
	}
	return exports.SetIntegrityLevel(true)
}
