package runtime

import (
	"strings"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// io.open, io.open_code and io.text_encoding as Modules/_io/_iomodule.c has them; the standard
// streams as CPython's start-up makes them (create_stdio); and print() and input(), which go
// through sys.stdout and sys.stdin as CPython's builtins do.

// ioOpen is _io.open: a FileIO, buffered as buffering asks, wrapped in a TextIOWrapper for text.
func (r *Runtime) ioOpen(args []Value, kw map[string]Value) (Value, error) {
	names := []string{"file", "mode", "buffering", "encoding", "errors", "newline", "closefd", "opener"}
	if len(args) > len(names) {
		return Value{}, raise("TypeError", "open() takes at most 8 arguments (%d given)", len(args))
	}
	for k := range kw {
		if indexOf(names, k) < 0 {
			return Value{}, raise("TypeError", "'%s' is an invalid keyword argument for open()", k)
		}
	}
	file := kwOr(kw, args, 0, "file", Value{})
	if file.Kind == model.KUnbound {
		return Value{}, raise("TypeError", "open() missing required argument 'file' (pos 1)")
	}
	modeV := kwOr(kw, args, 1, "mode", Value{})
	mode := "r"
	if modeV.Kind != model.KUnbound {
		if modeV.Kind != value.KindString {
			return Value{}, raise("TypeError", "open() argument 'mode' must be str, not %s", r.typeName(modeV))
		}
		mode = r.m.ReadString(mem.Ref(modeV.Payload))
	}
	buffering := -1
	if b := kwOr(kw, args, 2, "buffering", Value{}); b.Kind != model.KUnbound {
		n, err := r.clinicInt(b)
		if err != nil {
			return Value{}, err
		}
		buffering = n
	}
	encoding := kwOr(kw, args, 3, "encoding", None)
	errs := kwOr(kw, args, 4, "errors", None)
	newline := kwOr(kw, args, 5, "newline", None)
	closefd := kwOr(kw, args, 6, "closefd", Bool(true))
	opener := kwOr(kw, args, 7, "opener", None)
	for _, c := range []struct {
		v    Value
		name string
	}{{encoding, "encoding"}, {errs, "errors"}, {newline, "newline"}} {
		if c.v.Kind != model.KNone && r.unwrap(c.v).Kind != value.KindString {
			return Value{}, raise("TypeError", "open() argument '%s' must be str or None, not %s", c.name, r.typeName(c.v))
		}
	}
	u := r.unwrap(file)
	if !isIntLike(u) && u.Kind != value.KindString && u.Kind != model.KBytes {
		if _, err := r.getAttr(r.classOf(file), "__fspath__"); err != nil {
			return Value{}, raise("TypeError", "invalid file: %s", r.repr(file))
		}
	}
	seen := map[rune]bool{}
	creating, reading, writing, appending, updating, text, binary := false, false, false, false, false, false, false
	for _, c := range mode {
		if seen[c] || !strings.ContainsRune("xrwa+tb", c) {
			return Value{}, raise("ValueError", "invalid mode: '%s'", mode)
		}
		seen[c] = true
		switch c {
		case 'x':
			creating = true
		case 'r':
			reading = true
		case 'w':
			writing = true
		case 'a':
			appending = true
		case '+':
			updating = true
		case 't':
			text = true
		case 'b':
			binary = true
		}
	}
	rawMode := ""
	switch {
	case creating:
		rawMode = "x"
	case reading:
		rawMode = "r"
	case writing:
		rawMode = "w"
	case appending:
		rawMode = "a"
	}
	if updating {
		rawMode += "+"
	}
	if text && binary {
		return Value{}, raise("ValueError", "can't have text and binary mode at once")
	}
	if b2i(creating)+b2i(reading)+b2i(writing)+b2i(appending) > 1 {
		return Value{}, raise("ValueError", "must have exactly one of create/read/write/append mode")
	}
	if !creating && !reading && !writing && !appending {
		return Value{}, raise("ValueError", "Must have exactly one of create/read/write/append mode and at most one plus")
	}
	if binary {
		for _, c := range []struct {
			v    Value
			what string
		}{{encoding, "an encoding"}, {errs, "an errors"}, {newline, "a newline"}} {
			if c.v.Kind != model.KNone {
				return Value{}, raise("ValueError", "binary mode doesn't take %s argument", c.what)
			}
		}
		if buffering == 1 {
			if err := r.warn("RuntimeWarning", "line buffering (buffering=1) isn't supported in binary mode, the default buffer size will be used"); err != nil {
				return Value{}, err
			}
		}
	}
	fileIO, err := r.ioClass("FileIO")
	if err != nil {
		return Value{}, err
	}
	rm, err := r.newStr(rawMode)
	if err != nil {
		return Value{}, err
	}
	raw, err := r.callKw(fileIO, []Value{file, rm, closefd}, []string{"opener"}, []Value{opener})
	if err != nil {
		return Value{}, err
	}
	r.hold(raw)
	result, err := func() (Value, error) {
		lineBuffering := false
		if buffering == 1 || buffering < 0 {
			tty, err := r.callMethod(raw, "isatty")
			if err != nil {
				return Value{}, err
			}
			if t, _ := r.truth(tty); t || buffering == 1 {
				buffering, lineBuffering = -1, true
			}
		}
		if buffering < 0 {
			bs, err := r.getAttr(raw, "_blksize")
			if err != nil {
				return Value{}, err
			}
			n, _ := r.int64Of(bs)
			buffering = int(n)
			if buffering <= 1 {
				buffering = ioDefaultBufferSize
			}
		}
		if buffering == 0 {
			if binary {
				return raw, nil
			}
			return Value{}, raise("ValueError", "can't have unbuffered text I/O")
		}
		cls := "BufferedReader"
		switch {
		case updating:
			cls = "BufferedRandom"
		case creating || writing || appending:
			cls = "BufferedWriter"
		}
		bc, err := r.ioClass(cls)
		if err != nil {
			return Value{}, err
		}
		buffer, err := r.call(bc, []Value{raw, Int(int64(buffering))})
		if err != nil {
			return Value{}, err
		}
		if binary {
			return buffer, nil
		}
		r.hold(buffer)
		if encoding, err = r.textEncoding(encoding, 3); err != nil {
			return Value{}, err
		}
		tw, err := r.ioClass("TextIOWrapper")
		if err != nil {
			return Value{}, err
		}
		wrapper, err := r.call(tw, []Value{buffer, encoding, errs, newline, Bool(lineBuffering)})
		if err != nil {
			return Value{}, err
		}
		mv, err := r.newStr(mode)
		if err != nil {
			return Value{}, err
		}
		return wrapper, r.setAttr(wrapper, "mode", mv)
	}()
	if err != nil {
		pe := r.fly(err)
		if _, cerr := r.callMethod(raw, "close"); cerr != nil {
			r.chainContext(cerr, err)
		}
		r.landed(pe)
		return Value{}, err
	}
	return result, nil
}

// textEncoding is io.text_encoding(encoding): "utf-8" in UTF-8 mode or "locale" for None, with
// EncodingWarning under -X warn_default_encoding.
func (r *Runtime) textEncoding(encoding Value, stacklevel int) (Value, error) {
	if encoding.Kind != model.KNone {
		return encoding, nil
	}
	if r.opts.Config.Flags.WarnDefaultEncoding != 0 {
		if err := r.warn("EncodingWarning", "'encoding' argument not specified"); err != nil {
			return Value{}, err
		}
	}
	if r.opts.Config.Flags.UTF8Mode != 0 {
		return r.newStr("utf-8")
	}
	return r.newStr("locale")
}

func init() {
	// builtins.open is io.open itself, as init_set_builtins_open makes it.
	id := modKw("_io", "open", []string{"file", "mode", "buffering", "encoding", "errors", "newline", "closefd", "opener"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) { return r.ioOpen(args, kw) })
	globalBuiltins["open"] = id
	modFn("_io", "open_code", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("open_code", args, 1, 1); err != nil {
			return Value{}, err
		}
		if r.unwrap(args[0]).Kind != value.KindString {
			return Value{}, raise("TypeError", "open_code() argument 'path' must be str, not %s", r.typeName(args[0]))
		}
		mode, err := r.newStr("rb")
		if err != nil {
			return Value{}, err
		}
		return r.ioOpen([]Value{args[0], mode}, nil)
	})
	modFn("_io", "text_encoding", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("text_encoding", args, 1, 2); err != nil {
			return Value{}, err
		}
		return r.textEncoding(args[0], 2)
	})
	defKw(0, "print", []string{"sep", "end", "file", "flush"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		sep, end := " ", "\n"
		for k, p := range map[string]*string{"sep": &sep, "end": &end} {
			switch v, ok := kw[k]; {
			case !ok || v.Kind == model.KNone:
			case v.Kind == value.KindString:
				*p = r.m.ReadString(mem.Ref(v.Payload))
			default:
				return Value{}, raise("TypeError", "%s must be None or a string, not %s", k, r.typeName(v))
			}
		}
		file, ok := kw["file"]
		if !ok || file.Kind == model.KNone {
			var err error
			if file, err = r.sysStream("stdout"); err != nil {
				return Value{}, err
			}
			if file.Kind == model.KNone {
				return None, nil
			}
		}
		parts := make([]string, len(args))
		for i, a := range args {
			s, err := r.toStr(a)
			if err != nil {
				return Value{}, err
			}
			parts[i] = s
		}
		if err := r.printTo(file, parts, sep, end); err != nil {
			return Value{}, err
		}
		if f, ok := kw["flush"]; ok {
			if t, err := r.truth(f); err != nil {
				return Value{}, err
			} else if t {
				if _, err := r.callMethod(file, "flush"); err != nil {
					return Value{}, err
				}
			}
		}
		return None, nil
	})
	def("input", 0, func(r *Runtime, args []Value) (Value, error) {
		if err := arity("input", args, 0, 1); err != nil {
			return Value{}, err
		}
		stdin, err := r.sysStreamNeeded("stdin")
		if err != nil {
			return Value{}, err
		}
		stdout, err := r.sysStreamNeeded("stdout")
		if err != nil {
			return Value{}, err
		}
		if stderr, err := r.sysStream("stderr"); err == nil && stderr.Kind != model.KNone {
			if _, err := r.callMethod(stderr, "flush"); err != nil {
				return Value{}, err
			}
		}
		prompt := None
		if len(args) == 1 {
			prompt = args[0]
		}
		if err := r.audit("builtins.input", []Value{prompt}); err != nil {
			return Value{}, err
		}
		if prompt.Kind != model.KNone {
			s, err := r.toStr(prompt)
			if err != nil {
				return Value{}, err
			}
			sv, err := r.newStr(s)
			if err != nil {
				return Value{}, err
			}
			if _, err := r.callMethod(stdout, "write", sv); err != nil {
				return Value{}, err
			}
		}
		if _, err := r.callMethod(stdout, "flush"); err != nil {
			return Value{}, err
		}
		line, err := r.callMethod(stdin, "readline")
		if err != nil {
			return Value{}, err
		}
		s, ok := r.strValue(line)
		if !ok {
			return Value{}, raise("TypeError", "object.readline() returned non-string")
		}
		if s == "" {
			return Value{}, raise("EOFError", "EOF when reading a line")
		}
		res, err := r.newStr(strings.TrimSuffix(s, "\n"))
		if err != nil {
			return Value{}, err
		}
		return res, r.audit("builtins.input/result", []Value{res})
	})
}

// sysStream is sys.<name>, None when sys has none.
func (r *Runtime) sysStream(name string) (Value, error) {
	sys, ok := r.modules["sys"]
	if !ok {
		return None, nil
	}
	v, ok := r.dictGetStr(r.moduleDict(sys), name)
	if !ok {
		return None, nil
	}
	return v, nil
}

// sysStreamNeeded is sys.<name> where a builtin needs it: RuntimeError "lost sys.stdout" when it is
// gone or None.
func (r *Runtime) sysStreamNeeded(name string) (Value, error) {
	v, err := r.sysStream(name)
	if err != nil {
		return Value{}, err
	}
	if v.Kind == model.KNone {
		return Value{}, raise("RuntimeError", "lost sys.%s", name)
	}
	return v, nil
}

// initStdio makes sys.stdin, sys.stdout and sys.stderr (and their __std*__ copies) over descriptors
// 0, 1 and 2, as create_stdio does: a FileIO named <stdin>, a buffer (none for writing under -u),
// and a UTF-8 TextIOWrapper with newline "\n", stdout line-buffered on a terminal, stderr always,
// stderr's errors backslashreplace.
func (r *Runtime) initStdio() error {
	sys, err := r.importModule("sys")
	if err != nil {
		return err
	}
	for fd, name := range []string{"stdin", "stdout", "stderr"} {
		s, err := r.makeStdio(fd, name)
		if err != nil {
			return err
		}
		r.hold(s)
		for _, n := range []string{name, "__" + name + "__"} {
			if err := r.dictSetStr(r.moduleDict(sys), n, s); err != nil {
				return err
			}
		}
	}
	return nil
}

func (r *Runtime) makeStdio(fd int, name string) (Value, error) {
	write := fd != 0
	fileIO, err := r.ioClass("FileIO")
	if err != nil {
		return Value{}, err
	}
	mode := "rb"
	if write {
		mode = "wb"
	}
	mv, err := r.newStr(mode)
	if err != nil {
		return Value{}, err
	}
	raw, err := r.call(fileIO, []Value{Int(int64(fd)), mv, Bool(false)})
	if err != nil {
		return Value{}, err
	}
	r.hold(raw)
	nm, err := r.newStr("<" + name + ">")
	if err != nil {
		return Value{}, err
	}
	if err := r.setAttr(raw, "name", nm); err != nil {
		return Value{}, err
	}
	buffered := !r.opts.Config.Unbuffered
	buffer := raw
	if !write || buffered {
		cls := "BufferedReader"
		if write {
			cls = "BufferedWriter"
		}
		bc, err := r.ioClass(cls)
		if err != nil {
			return Value{}, err
		}
		if buffer, err = r.call(bc, []Value{raw, Int(ioDefaultBufferSize)}); err != nil {
			return Value{}, err
		}
		r.hold(buffer)
	}
	tty := false
	if d, ok := r.fdTable()[fd]; ok {
		tty, _, _ = r.terminal(d)
	}
	lineBuffering := buffered && (tty || fd == 2)
	// config_get_stdio_errors: surrogateescape in UTF-8 mode, and always on Windows; stderr's is
	// backslashreplace.
	errs := "strict"
	switch {
	case fd == 2:
		errs = "backslashreplace"
	case r.opts.Config.Flags.UTF8Mode != 0 || r.platform() == "windows":
		errs = "surrogateescape"
	}
	enc, err := r.newStr("utf-8")
	if err != nil {
		return Value{}, err
	}
	ev, err := r.newStr(errs)
	if err != nil {
		return Value{}, err
	}
	// create_stdio: on Windows the streams translate newlines (universal newlines in, \r\n out).
	nl := None
	if r.platform() != "windows" {
		if nl, err = r.newStr("\n"); err != nil {
			return Value{}, err
		}
	}
	tw, err := r.ioClass("TextIOWrapper")
	if err != nil {
		return Value{}, err
	}
	stream, err := r.callKw(tw, []Value{buffer, enc, ev, nl, Bool(lineBuffering)}, []string{"write_through"}, []Value{Bool(!buffered)})
	if err != nil {
		return Value{}, err
	}
	smode := "r"
	if write {
		smode = "w"
	}
	sm, err := r.newStr(smode)
	if err != nil {
		return Value{}, err
	}
	return stream, r.setAttr(stream, "mode", sm)
}

// flushStdio flushes sys.stdout and sys.stderr at the end of a run, as flush_std_files does, what
// fails reported as unraisable.
func (r *Runtime) flushStdio() {
	for _, name := range []string{"stdout", "stderr"} {
		s, err := r.sysStream(name)
		if err != nil || s.Kind == model.KNone {
			continue
		}
		if closed, err := r.getAttr(s, "closed"); err == nil {
			if t, _ := r.truth(closed); t {
				continue
			}
		}
		if _, err := r.callMethod(s, "flush"); err != nil {
			r.unraisable(s, err)
		}
	}
}
