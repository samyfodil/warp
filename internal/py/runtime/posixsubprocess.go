package runtime

import (
	"fmt"
	"io"
	"os"
	"strings"
	"syscall"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// _posixsubprocess is Modules/_posixsubprocess.c at v3.12.3 over hostos.Spawner (docs/56 §7.84).
// The child is always a fork immediately followed by an exec: Go cannot run code between the two,
// so preexec_fn is refused, and the steps child_exec takes before execv are the spawn's attributes.

// failedSpawnBase is above any pid a kernel hands out (Linux's pid_max is at most 2^22, macOS's
// 99999): the pids of children whose exec failed, which the host reaped already.
const failedSpawnBase = 1 << 30

// failedSpawnStatus is the wait status child_exec leaves after it reports an error: _exit(255).
const failedSpawnStatus = 255 << 8

func lazyInit70() {
	spec("_posixsubprocess").present = func(r *Runtime) bool { return r.platform() != "windows" }
	modFn("_posixsubprocess", "fork_exec", func(r *Runtime, args []Value) (Value, error) {
		if len(args) != 23 {
			return Value{}, checkPositional("fork_exec", len(args), 23, 23)
		}
		return r.forkExec(args)
	})
}

// clinicPid is the pid_t converter, PyLong_AsPid (a C int).
func (r *Runtime) clinicPid(v Value) (int, error) {
	if !isIntLike(r.unwrap(v)) {
		if _, ok := r.special(v, "__index__"); !ok {
			return 0, raise("TypeError", "'%s' object cannot be interpreted as an integer", r.typeName(v))
		}
	}
	return r.clinicInt(v)
}

// reapFailedSpawn answers a wait for a child whose exec failed: pid itself, or -1 for any child.
func (r *Runtime) reapFailedSpawn(pid int) (int, int, bool) {
	for p := range r.failedSpawns {
		if pid == -1 || pid == p {
			delete(r.failedSpawns, p)
			return p, failedSpawnStatus, true
		}
	}
	return 0, 0, false
}

// fsConverter is PyUnicode_FSConverter: a path as the host's bytes.
func (r *Runtime) fsConverter(v Value) (string, error) {
	p := r.unwrap(v)
	if p.Kind != value.KindString && p.Kind != model.KBytes {
		f, ok := r.specialAny(v, "__fspath__")
		if !ok {
			return "", raise("TypeError", "expected str, bytes or os.PathLike object, not %s", r.typeName(v))
		}
		res, err := r.callSpecial(f, v)
		if err != nil {
			return "", err
		}
		if p = r.unwrap(res); p.Kind != value.KindString && p.Kind != model.KBytes {
			return "", raise("TypeError", "expected %s.__fspath__() to return str or bytes, not %s", r.typeName(v), r.typeName(res))
		}
	}
	var s string
	if p.Kind == value.KindString {
		var err error
		if s, err = r.fsEncode(r.m.ReadString(mem.Ref(p.Payload))); err != nil {
			return "", err
		}
	} else {
		s = r.bytesOf(p)
	}
	if strings.IndexByte(s, 0) >= 0 {
		return "", raise("ValueError", "embedded null byte")
	}
	return s, nil
}

// bytesToCharpArray is _PySequence_BytesToCharpArray: a sequence of bytes, none with a NUL.
func (r *Runtime) bytesToCharpArray(v Value) ([]string, error) {
	n, err := r.length(v)
	if err != nil {
		return nil, err
	}
	out := make([]string, n)
	for i := range out {
		item, err := r.getItem(v, Int(int64(i)))
		if err != nil {
			return nil, err
		}
		u := r.unwrap(item)
		if u.Kind != model.KBytes {
			return nil, raise("TypeError", "expected bytes, %s found", r.typeName(item))
		}
		s := r.bytesOf(u)
		if strings.IndexByte(s, 0) >= 0 {
			return nil, raise("ValueError", "embedded null byte")
		}
		out[i] = s
	}
	return out, nil
}

// idConverter is _Py_Uid_Converter and _Py_Gid_Converter: an id, -1 for none ((uid_t)-1, which
// 4294967295 is too). A long that the 32-bit id truncates counts as below the minimum, as CPython's
// check has it; only a value past LONG_MAX is above the maximum.
func (r *Runtime) idConverter(v Value, kind string) (int, error) {
	if !r.indexable(v) {
		return 0, raise("TypeError", "%s should be integer, not %s", kind, r.typeName(v))
	}
	iv, err := r.toIndex(v)
	if err != nil {
		return 0, err
	}
	n := r.bigOf(iv)
	switch {
	case !n.IsInt64() && n.Sign() > 0:
		return 0, raise("OverflowError", "%s is greater than maximum", kind)
	case !n.IsInt64(), n.Int64() < -1, n.Int64() > 0xffffffff:
		return 0, raise("OverflowError", "%s is less than minimum", kind)
	case n.Int64() == -1, n.Int64() == 0xffffffff:
		return -1, nil
	}
	return int(n.Int64()), nil
}

// forkExec is subprocess_fork_exec.
func (r *Runtime) forkExec(args []Value) (Value, error) {
	intArg := func(i int) (int, error) { return r.clinicInt(args[i]) }
	closeFds, err := r.truth(args[2])
	if err != nil {
		return Value{}, err
	}
	if args[3].Kind != model.KTuple {
		return Value{}, raise("TypeError", "fork_exec() argument 4 must be tuple, not %s", r.typeName(args[3]))
	}
	fdArgs := make([]int, 8)
	for k := range fdArgs {
		if fdArgs[k], err = intArg(6 + k); err != nil {
			return Value{}, err
		}
	}
	// The parent's ends (p2cwrite, c2pread, errread, errpipe_read) are no descriptors of the child,
	// which gets exactly the files childFiles lists.
	p2cread, c2pwrite, errwrite, errpipeWrite := fdArgs[0], fdArgs[3], fdArgs[5], fdArgs[7]
	if _, err := r.truth(args[14]); err != nil {
		return Value{}, err
	}
	callSetsid, err := r.truth(args[15])
	if err != nil {
		return Value{}, err
	}
	pgid, err := r.clinicPid(args[16])
	if err != nil {
		return Value{}, err
	}
	childUmask, err := intArg(20)
	if err != nil {
		return Value{}, err
	}
	if _, err := r.truth(args[22]); err != nil {
		return Value{}, err
	}
	if args[21].Kind != model.KNone {
		return Value{}, raise("RuntimeError", "preexec_fn not supported: the child of a Go process cannot run Python before exec")
	}
	if closeFds && errpipeWrite < 3 {
		return Value{}, raise("ValueError", "errpipe_write must be >= 3")
	}
	keep := r.tupleItems(args[3])
	prev := -1
	for _, k := range keep {
		if k.Kind != model.KInt && k.Kind != model.KBool && k.Kind != value.KindBigInt {
			return Value{}, raise("ValueError", "bad value(s) in fds_to_keep")
		}
		n := r.bigOf(k)
		if n.Sign() < 0 || !n.IsInt64() || n.Int64() <= int64(prev) || n.Int64() > 1<<31-1 {
			return Value{}, raise("ValueError", "bad value(s) in fds_to_keep")
		}
		prev = int(n.Int64())
	}
	execs, err := r.bytesToCharpArray(args[1])
	if err != nil {
		return Value{}, err
	}
	var argv []string
	if args[0].Kind != model.KNone {
		u := r.unwrap(args[0])
		// PySequence_Fast(process_args, "argv must be a tuple").
		if u.Kind != model.KList && u.Kind != model.KTuple {
			if _, err := r.getIter(args[0]); err != nil {
				if r.errIs(err, "TypeError") {
					return Value{}, raise("TypeError", "argv must be a tuple")
				}
				return Value{}, err
			}
		}
		items, err := r.items(args[0])
		if err != nil {
			return Value{}, err
		}
		for _, a := range items {
			s, err := r.fsConverter(a)
			if err != nil {
				return Value{}, err
			}
			argv = append(argv, s)
		}
	}
	var env []string
	hasEnv := args[5].Kind != model.KNone
	if hasEnv {
		if env, err = r.bytesToCharpArray(args[5]); err != nil {
			return Value{}, err
		}
	} else {
		env = r.hostOS().Env.Environ()
	}
	// Without a working directory of the program's own the child starts in the host's (Dir "").
	dir, werr := r.cwdPath()
	if werr != nil {
		dir = ""
	}
	cwdGiven := args[4].Kind != model.KNone
	if cwdGiven {
		cwd, err := r.fsConverter(args[4])
		if err != nil {
			return Value{}, err
		}
		dir = r.resolve(cwd)
	}
	attr := &hostos.SpawnAttr{Dir: dir, Setsid: callSetsid, Pgid: pgid, Setpgid: pgid >= 0, Uid: -1, Gid: -1, Umask: childUmask}
	if args[18].Kind != model.KNone {
		if args[18].Kind != model.KList {
			return Value{}, raise("TypeError", "setgroups argument must be a list")
		}
		groups := r.listVals(mem.Ref(args[18].Payload))
		if len(groups) > 65536 {
			return Value{}, raise("ValueError", "too many extra_groups")
		}
		attr.SetGroups = true
		for _, g := range groups {
			if g.Kind != model.KInt && g.Kind != model.KBool && g.Kind != value.KindBigInt {
				return Value{}, raise("TypeError", "extra_groups must be integers")
			}
			id, err := r.idConverter(g, "gid")
			if err != nil {
				return Value{}, raise("ValueError", "invalid group id")
			}
			attr.Groups = append(attr.Groups, uint32(id))
		}
	}
	if args[17].Kind != model.KNone {
		if attr.Gid, err = r.idConverter(args[17], "gid"); err != nil {
			return Value{}, err
		}
	}
	if args[19].Kind != model.KNone {
		if attr.Uid, err = r.idConverter(args[19], "uid"); err != nil {
			return Value{}, err
		}
	}
	keepSet := map[int]bool{}
	for _, k := range keep {
		keepSet[int(int64(k.Payload))] = true
	}
	sp, ok := r.hostOS().Proc.(hostos.Spawner)
	if !ok {
		return Value{}, r.osErr(syscall.ENOSYS)
	}
	files, pumps, err := r.childFiles(closeFds, keepSet, errpipeWrite, [3]int{p2cread, c2pwrite, errwrite})
	if err != nil {
		return Value{}, err
	}
	defer func() {
		for _, f := range pumps {
			f.Close()
		}
	}()
	attr.Files = files

	// child_exec's own failures before execv: a directory it cannot enter, an id it may not take.
	errMsg := ""
	saved := syscall.Errno(0)
	if cwdGiven {
		if fi, err := r.hostOS().FS.Stat(r.resolve(dir)); err != nil {
			saved, errMsg = hostos.Errno(err), "noexec:chdir"
		} else if !fi.IsDir() {
			saved, errMsg = syscall.ENOTDIR, "noexec:chdir"
		}
	}
	pid := 0
	if saved == 0 {
		last := syscall.Errno(0)
		for _, exe := range execs {
			p, err := sp.Spawn(exe, argv, env, attr)
			if err == nil {
				pid = p
				break
			}
			no := hostos.Errno(err)
			last = no
			if no == syscall.EPERM && (attr.Uid != -1 || attr.Gid != -1 || attr.SetGroups) {
				saved, errMsg = no, "noexec"
				break
			}
			if no != syscall.ENOENT && no != syscall.ENOTDIR && saved == 0 {
				saved = no
			}
		}
		if pid == 0 && saved == 0 {
			saved = last
		}
	}
	if pid != 0 {
		return Int(int64(pid)), nil
	}
	if d, ok := r.fdTable()[errpipeWrite]; ok {
		msg := "OSError:" + fmt.Sprintf("%x", int(saved)) + ":" + errMsg
		if saved == 0 {
			msg = "SubprocessError:0:" + errMsg
		}
		r.fdWriter(d).Write([]byte(msg))
	}
	if r.failedSpawns == nil {
		r.failedSpawns = map[int]bool{}
	}
	pid = failedSpawnBase + len(r.failedSpawns)
	for r.failedSpawns[pid] {
		pid++
	}
	r.failedSpawns[pid] = true
	return Int(int64(pid)), nil
}

// childFiles is the child's descriptor table: stdin, stdout and stderr redirected or the program's,
// then the descriptors it keeps (all inheritable ones without close_fds), each by its host file.
// A program stream that is no host file (an embedder's reader or writer) reaches the child through
// a pipe the runtime pumps; the returned files are the child's ends, closed once it has them.
func (r *Runtime) childFiles(closeFds bool, keep map[int]bool, errpipeWrite int, std [3]int) ([]uintptr, []hostos.File, error) {
	t := r.fdTable()
	top := 2
	for fd, d := range t {
		if fd > top && (keep[fd] || !closeFds && d.inheritable) && fd != errpipeWrite {
			top = fd
		}
	}
	files := make([]uintptr, top+1)
	for i := range files {
		files[i] = hostos.NoFile
	}
	var pumps []hostos.File
	// hostDesc is the host descriptor of a file the host made for the child.
	hostDesc := func(f hostos.File) (uintptr, error) {
		if d, ok := f.(hostos.Fder); ok {
			return d.Fd(), nil
		}
		f.Close()
		return 0, syscall.ENOSYS
	}
	hostFd := func(d *pyFD) (uintptr, bool) {
		if d.f != nil {
			if f, ok := d.f.(hostos.Fder); ok {
				return f.Fd(), true
			}
			return 0, false
		}
		if f, ok := r.stdStream(d.std).(*os.File); ok {
			return f.Fd(), true
		}
		return 0, false
	}
	for i := 0; i < 3; i++ {
		src := std[i]
		if src == -1 {
			src = i
		}
		d, ok := t[src]
		if !ok {
			continue
		}
		if fd, ok := hostFd(d); ok {
			files[i] = fd
			continue
		}
		// The program's own stream, which only the runtime reads or writes. Input the program may
		// still want is not handed over: the child reads end of file. Output is pumped into the
		// stream until every writer of the pipe is gone; the run waits for it to drain.
		if i == 0 {
			null, err := r.hostOS().FS.Open(os.DevNull)
			if err != nil {
				return nil, nil, r.osErr(err)
			}
			if files[i], err = hostDesc(null); err != nil {
				return nil, nil, r.osErr(err)
			}
			pumps = append(pumps, null)
			continue
		}
		rd, wr, err := r.hostPipe(0)
		if err != nil {
			return nil, nil, r.osErr(err)
		}
		if files[i], err = hostDesc(wr); err != nil {
			rd.Close()
			return nil, nil, r.osErr(err)
		}
		pumps = append(pumps, wr)
		r.pumps.Add(1)
		go func(dst io.Writer) {
			defer r.pumps.Done()
			io.Copy(dst, rd)
			rd.Close()
		}(r.fdWriter(d))
	}
	for fd := 3; fd <= top; fd++ {
		d, ok := t[fd]
		if !ok || fd == errpipeWrite || !(keep[fd] || !closeFds && d.inheritable) {
			continue
		}
		if h, ok := hostFd(d); ok {
			files[fd] = h
		}
	}
	return files, pumps, nil
}

func init() { lazyInits = append(lazyInits, lazyInit70) }
