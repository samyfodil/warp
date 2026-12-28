package runtime

import (
	"fmt"
	"strings"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// _warnings is Python/_warnings.c: warn and warn_explicit decide a warning's fate in Go, reaching
// the warnings module only for what it overrides (filters, onceregistry, defaultaction,
// _showwarnmsg, WarningMessage) when the program imported it.

// The interpreter's warnings state (WarningsState): the filters list, the once registry and the
// default action, which the module's filters, _onceregistry and _defaultaction are.
const (
	wsFilters = iota
	wsOnce
	wsDefault
	wsFields
)

func (r *Runtime) warningsState() error {
	if r.warnState[wsFilters].Kind != 0 {
		return nil
	}
	mark := len(r.roots)
	defer r.dropRoots(mark)
	str := func(s string) Value {
		v, _ := r.newStr(s)
		return v
	}
	filter := func(cat, action string, mod Value) (Value, error) {
		return r.newTuple([]Value{str(action), None, typeValue(typeIDs[cat]), mod, Int(0)})
	}
	var items []Value
	for _, f := range []struct {
		cat, action string
		mod         Value
	}{
		{"DeprecationWarning", "default", str("__main__")},
		{"DeprecationWarning", "ignore", None},
		{"PendingDeprecationWarning", "ignore", None},
		{"ImportWarning", "ignore", None},
		{"ResourceWarning", "ignore", None},
	} {
		t, err := filter(f.cat, f.action, f.mod)
		if err != nil {
			return err
		}
		items = append(items, t)
	}
	filters, err := r.newList(items)
	if err != nil {
		return err
	}
	once, err := r.newDict()
	if err != nil {
		return err
	}
	r.setRecordValue(&r.warnState[wsFilters], filters)
	r.setRecordValue(&r.warnState[wsOnce], once)
	r.setRecordValue(&r.warnState[wsDefault], str("default"))
	r.warnVersion = 0
	return nil
}

// warningsAttr is get_warnings_attr: the warnings module's attribute name, found false when the
// module is not loaded (or, with tryImport, cannot be imported) or lacks it.
func (r *Runtime) warningsAttr(name string, tryImport bool) (Value, bool, error) {
	var w Value
	if tryImport && r.warningsReady() {
		m, err := r.importModule("warnings")
		if err != nil {
			if r.errIs(err, "ImportError") {
				return Value{}, false, nil
			}
			return Value{}, false, err
		}
		w = m
	} else {
		m, ok := r.loaded("warnings")
		if !ok {
			return Value{}, false, nil
		}
		w = m
	}
	return r.lookupAttr(w, name)
}

// warningsOverride refreshes state field i from the warnings module's attribute name, as
// get_filter, get_once_registry and get_default_action do, checking it with ok.
func (r *Runtime) warningsOverride(i int, name string, ok func(Value) bool, msg string) (Value, error) {
	if err := r.warningsState(); err != nil {
		return Value{}, err
	}
	v, found, err := r.warningsAttr(name, false)
	if err != nil {
		return Value{}, err
	}
	if !found {
		return r.warnState[i], nil
	}
	if ok != nil && !ok(v) {
		return Value{}, raise("TypeError", "_warnings.%s must be a %s, not '%s'", name, msg, r.typeName(v))
	}
	r.setRecordValue(&r.warnState[i], v)
	return v, nil
}

// warnCheckMatched is check_matched: None matches anything, an exact str the same text, anything
// else is a regex whose match(arg) decides.
func (r *Runtime) warnCheckMatched(obj, arg Value) (bool, error) {
	switch obj.Kind {
	case model.KNone:
		return true, nil
	case value.KindString:
		a, ok := r.strValue(arg)
		if !ok {
			return false, raise("TypeError", "Can't compare str and %s", r.typeName(arg))
		}
		s, _ := r.strValue(obj)
		return s == a, nil
	}
	res, err := r.callMethod(obj, "match", arg)
	if err != nil {
		return false, err
	}
	return r.truth(res)
}

// warnFilter is get_filter: the action of the first filter that matches, with the filter, else
// the default action with None.
func (r *Runtime) warnFilter(category, text Value, lineno int, module Value) (string, Value, error) {
	filters, err := r.warningsOverride(wsFilters, "filters", nil, "")
	if err != nil {
		return "", Value{}, err
	}
	if filters.Kind != model.KList {
		return "", Value{}, raise("ValueError", "_warnings.filters must be a list")
	}
	ref := mem.Ref(filters.Payload)
	for i := 0; i < r.listLen(ref); i++ {
		item := r.listAt(ref, i)
		if item.Kind != model.KTuple || r.tupleLen(mem.Ref(item.Payload)) != 5 {
			return "", Value{}, raise("ValueError", "_warnings.filters item %d isn't a 5-tuple", i)
		}
		mark := len(r.roots)
		r.hold(item)
		action, matched, err := r.warnFilterMatch(item, category, text, lineno, module)
		r.dropRoots(mark)
		if err != nil || matched {
			return action, item, err
		}
	}
	def, err := r.warningsOverride(wsDefault, "defaultaction", func(v Value) bool { _, ok := r.strValue(v); return ok }, "string")
	if err != nil {
		return "", Value{}, err
	}
	s, _ := r.strValue(def)
	return s, None, nil
}

func (r *Runtime) warnFilterMatch(item, category, text Value, lineno int, module Value) (string, bool, error) {
	f := r.tupleItems(item)
	action, ok := r.strValue(f[0])
	if !ok {
		return "", false, raise("TypeError", "action must be a string, not '%s'", r.typeName(f[0]))
	}
	goodMsg, err := r.warnCheckMatched(f[1], text)
	if err != nil {
		return "", false, err
	}
	goodMod, err := r.warnCheckMatched(f[3], module)
	if err != nil {
		return "", false, err
	}
	sub, err := r.issubclass(category, f[2])
	if err != nil {
		return "", false, err
	}
	ln, err := r.clinicInt(f[4])
	if err != nil {
		return "", false, err
	}
	return action, goodMsg && sub && goodMod && (ln == 0 || ln == lineno), nil
}

// warnAlreadyWarned is already_warned: whether registry holds key, a registry made for an older
// filters version emptied first; with set, key goes in.
func (r *Runtime) warnAlreadyWarned(registry, key Value, set bool) (bool, error) {
	ref := mem.Ref(registry.Payload)
	ver, ok := r.dictGetStr(ref, "version")
	if !ok || ver.Kind != model.KInt || int64(ver.Payload) != r.warnVersion {
		if _, err := r.callMethod(registry, "clear"); err != nil {
			return false, err
		}
		if err := r.dictSetStr(ref, "version", Int(r.warnVersion)); err != nil {
			return false, err
		}
	} else {
		v, found, err := r.dictGet(ref, key)
		if err != nil {
			return false, err
		}
		if found {
			t, err := r.truth(v)
			if err != nil || t {
				return t, err
			}
		}
	}
	if set {
		return false, r.dictSet(ref, key, Bool(true))
	}
	return false, nil
}

// warnUpdateRegistry is update_registry: registry[(text, category)] (with a 0 after when addZero).
func (r *Runtime) warnUpdateRegistry(registry, text, category Value, addZero bool) (bool, error) {
	items := []Value{text, category}
	if addZero {
		items = append(items, Int(0))
	}
	key, err := r.newTuple(items)
	if err != nil {
		return false, err
	}
	return r.warnAlreadyWarned(registry, key, true)
}

// warnShow is show_warning, the display without the warnings module: "file:line: Category: text"
// and the source line, on sys.stderr; what fails is dropped.
func (r *Runtime) warnShow(filename Value, lineno int, text, category, sourceline Value) {
	name, err := r.getAttr(category, "__name__")
	if err != nil {
		return
	}
	stderr, err := r.sysStream("stderr")
	if err != nil || stderr.Kind == model.KNone {
		if r.opts.Err != nil {
			fmt.Fprint(r.opts.Err, "lost sys.stderr\n")
		}
		return
	}
	write := func(v Value) bool {
		if v.Kind != value.KindString {
			s, err := r.toStr(v)
			if err != nil {
				return false
			}
			if v, err = r.newStr(s); err != nil {
				return false
			}
		}
		_, err := r.callMethod(stderr, "write", v)
		return err == nil
	}
	str := func(s string) Value {
		v, _ := r.newStr(s)
		return v
	}
	for _, v := range []Value{filename, str(fmt.Sprintf(":%d: ", lineno)), name, str(": "), text, str("\n")} {
		if !write(v) {
			return
		}
	}
	if sourceline.Kind != 0 {
		// 3.12.3 writes no source line it was given: its PyUnicode_READY(sourceline) < 1 check, 0
		// for every str since 3.12, always takes the error exit.
		return
	}
	file, _ := r.strValue(filename)
	if line, ok := rawLine(r.sourceOf(file), lineno); ok {
		write(str("  " + strings.TrimLeft(line, " \t\f") + "\n"))
	}
}

// warnCallShow is call_show_warning: warnings._showwarnmsg of a WarningMessage when the module
// has it (imported for a warning with a source, which only it can trace), else show_warning.
func (r *Runtime) warnCallShow(category, text, message, filename Value, lineno int, sourceline, source Value) error {
	show, found, err := r.warningsAttr("_showwarnmsg", source.Kind != 0)
	if err != nil {
		return err
	}
	if !found {
		r.warnShow(filename, lineno, text, category, sourceline)
		return nil
	}
	mark := len(r.roots)
	defer r.dropRoots(mark)
	r.hold(show)
	if !r.isCallable(show) {
		return raise("TypeError", "warnings._showwarnmsg() must be set to a callable")
	}
	cls, found, err := r.warningsAttr("WarningMessage", false)
	if err != nil {
		return err
	}
	if !found {
		return raise("RuntimeError", "unable to get warnings.WarningMessage")
	}
	if source.Kind == 0 {
		source = None
	}
	msg, err := r.call(cls, []Value{message, category, filename, Int(int64(lineno)), None, None, source})
	if err != nil {
		return err
	}
	r.hold(msg)
	_, err = r.call(show, []Value{msg})
	return err
}

// warnExplicitCore is warn_explicit. A zero module is the one filename names, a zero registry or
// sourceline is none, a zero source no source.
func (r *Runtime) warnExplicitCore(category, message, filename Value, lineno int, module, registry, sourceline, source Value) error {
	if module.Kind == model.KNone {
		return nil
	}
	if registry.Kind != 0 && registry.Kind != model.KDict && registry.Kind != model.KNone {
		return raise("TypeError", "'registry' must be a dict or None")
	}
	mark := len(r.roots)
	defer r.dropRoots(mark)
	if module.Kind == 0 {
		name, _ := r.strValue(filename)
		switch {
		case name == "":
			name = "<unknown>"
		case strings.HasSuffix(name, ".py"):
			name = name[:len(name)-3]
		}
		m, err := r.newStr(name)
		if err != nil {
			return err
		}
		module = m
	}
	r.hold(message, module)
	isWarning, err := r.isinstance(message, typeValue(typeIDs["Warning"]))
	if err != nil {
		return err
	}
	var text Value
	if isWarning {
		s, err := r.toStr(message)
		if err != nil {
			return err
		}
		if text, err = r.newStr(s); err != nil {
			return err
		}
		category = r.classOf(message)
	} else {
		text = message
		if message, err = r.call(category, []Value{message}); err != nil {
			return err
		}
		r.hold(message)
	}
	if source.Kind == model.KNone {
		source = Value{}
	}
	key, err := r.newTuple([]Value{text, category, Int(int64(lineno))})
	if err != nil {
		return err
	}
	hasRegistry := registry.Kind == model.KDict
	if hasRegistry {
		if warned, err := r.warnAlreadyWarned(registry, key, false); err != nil || warned {
			return err
		}
	}
	action, item, err := r.warnFilter(category, text, lineno, module)
	if err != nil {
		return err
	}
	r.hold(item)
	switch action {
	case "error":
		return r.excError(message)
	case "ignore":
		return nil
	}
	if action != "always" {
		if hasRegistry {
			if err := r.dictSet(mem.Ref(registry.Payload), key, Bool(true)); err != nil {
				return err
			}
		}
		warned := false
		switch action {
		case "once":
			if !hasRegistry {
				if registry, err = r.warningsOverride(wsOnce, "onceregistry", func(v Value) bool { return v.Kind == model.KDict }, "dict"); err != nil {
					return err
				}
			}
			warned, err = r.warnUpdateRegistry(registry, text, category, false)
		case "module":
			if hasRegistry {
				warned, err = r.warnUpdateRegistry(registry, text, category, false)
			}
		case "default":
		default:
			act, _ := r.newStr(action)
			return raise("RuntimeError", "Unrecognized action (%s) in warnings.filters:\n %s", r.repr(act), r.repr(item))
		}
		if err != nil || warned {
			return err
		}
	}
	return r.warnCallShow(category, text, message, filename, lineno, sourceline, source)
}

// warnCategory is get_category: a Warning's own class, else category, UserWarning when none.
func (r *Runtime) warnCategory(message, category Value) (Value, error) {
	isWarning, err := r.isinstance(message, typeValue(typeIDs["Warning"]))
	if err != nil {
		return Value{}, err
	}
	switch {
	case isWarning:
		category = r.classOf(message)
	case category.Kind == 0 || category.Kind == model.KNone:
		category = typeValue(typeIDs["UserWarning"])
	}
	if ok, err := r.issubclass(category, typeValue(typeIDs["Warning"])); err != nil || !ok {
		return Value{}, raise("TypeError", "category must be a Warning subclass, not '%s'", r.typeName(category))
	}
	return category, nil
}

// warnContext is setup_context: the file, line, module name and registry of the frame stacklevel
// up (internal import frames and those under skip's prefixes passed over), sys's when the stack is
// not that deep.
func (r *Runtime) warnContext(stacklevel int, skip []string) (filename Value, lineno int, module, registry Value, err error) {
	internal := func(j int) bool {
		f := r.fileOf(r.frames[j].fi)
		return strings.Contains(f, "importlib") && strings.Contains(f, "_bootstrap")
	}
	skipped := func(j int) bool {
		f := r.fileOf(r.frames[j].fi)
		for _, p := range skip {
			if strings.HasPrefix(f, p) {
				return true
			}
		}
		return false
	}
	j := len(r.frames) - 1
	if stacklevel <= 0 || (j >= 0 && internal(j)) {
		for stacklevel--; stacklevel > 0 && j >= 0; stacklevel-- {
			j--
		}
	} else {
		for stacklevel--; stacklevel > 0 && j >= 0; stacklevel-- {
			for j--; j >= 0 && (internal(j) || skipped(j)); j-- {
			}
		}
	}
	globals := None
	if j < 0 {
		sys, ok := r.modules["sys"]
		if !ok {
			return Value{}, 0, Value{}, Value{}, raise("RuntimeError", "lost sys")
		}
		globals = r.moduleDictValue(sys)
		if filename, err = r.newStr("sys"); err != nil {
			return
		}
		lineno = 1
	} else {
		globals = globalsValue(r.frames[j].globals)
		if filename, err = r.newStr(r.fileOf(r.frames[j].fi)); err != nil {
			return
		}
		lineno = r.frameLine(j)
	}
	registry, ok, err := r.globalLookup(globals, "__warningregistry__")
	if err != nil {
		return
	}
	if !ok {
		if registry, err = r.newDict(); err != nil {
			return
		}
		if err = r.globalStore(globals, "__warningregistry__", registry); err != nil {
			return
		}
	}
	if module, ok, err = r.globalLookup(globals, "__name__"); err != nil {
		return
	}
	if _, isStr := r.strValue(module); !ok || (module.Kind != model.KNone && !isStr) {
		module, err = r.newStr("<string>")
	}
	return
}

// globalLookup is globals[name] of a module's globals, a dict or the main module's slots.
func (r *Runtime) globalLookup(globals Value, name string) (Value, bool, error) {
	if globals.Kind == model.KDict {
		v, ok := r.dictGetStr(mem.Ref(globals.Payload), name)
		return v, ok, nil
	}
	v, err := r.globalGet(name)
	return v, err == nil && v.Kind != 0, err
}

func (r *Runtime) globalStore(globals Value, name string, v Value) error {
	if globals.Kind == model.KDict {
		return r.dictSetStr(mem.Ref(globals.Payload), name, v)
	}
	k, err := r.newStr(name)
	if err != nil {
		return err
	}
	return r.globalsSetItem(k, v)
}

// doWarn is do_warn: message, of a category get_category settled, from the frame stacklevel up.
func (r *Runtime) doWarn(message, category Value, stacklevel int, source Value, skip []string) error {
	mark := len(r.roots)
	defer r.dropRoots(mark)
	filename, lineno, module, registry, err := r.warnContext(stacklevel, skip)
	if err != nil {
		return err
	}
	r.hold(filename, module, registry)
	return r.warnExplicitCore(category, message, filename, lineno, module, registry, Value{}, source)
}

// warnSourceLine is get_source_line: line lineno of the source module_globals' loader gives, zero
// when it gives none.
func (r *Runtime) warnSourceLine(globals Value, lineno int) (Value, error) {
	imp, ok := r.loaded("_frozen_importlib")
	if !ok {
		return Value{}, nil
	}
	ext, err := r.getAttr(imp, "_bootstrap_external")
	if err != nil {
		return Value{}, err
	}
	loader, err := r.callMethod(ext, "_bless_my_loader", globals)
	if err != nil || loader.Kind == model.KNone {
		return Value{}, err
	}
	r.hold(loader)
	name, ok := r.dictGetStr(mem.Ref(globals.Payload), "__name__")
	if !ok {
		return Value{}, nil
	}
	getSource, found, err := r.lookupAttr(loader, "get_source")
	if err != nil || !found {
		return Value{}, err
	}
	src, err := r.call(getSource, []Value{name})
	if err != nil || src.Kind == model.KNone {
		return Value{}, err
	}
	r.hold(src)
	// str's own splitlines, whatever a subclass defines (PyUnicode_Splitlines).
	text, ok := r.strValue(src)
	if !ok {
		return Value{}, raise("TypeError", "must be str, not %s", r.typeName(src))
	}
	lines, err := r.strSplitlines(text, false)
	if err != nil {
		return Value{}, err
	}
	ref := mem.Ref(lines.Payload)
	if lineno-1 < 0 || lineno-1 >= r.listLen(ref) {
		return Value{}, raise("IndexError", "list index out of range")
	}
	return r.listAt(ref, lineno-1), nil
}

func lazyInit113() {
	spec("_warnings").consts = func(r *Runtime) ([]moduleConst, error) {
		if err := r.warningsState(); err != nil {
			return nil, err
		}
		return []moduleConst{
			{"filters", r.warnState[wsFilters]},
			{"_onceregistry", r.warnState[wsOnce]},
			{"_defaultaction", r.warnState[wsDefault]},
		}, nil
	}
	modKw("_warnings", "warn", []string{"message", "category", "stacklevel", "source", "skip_file_prefixes"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		a := [4]Value{}
		copy(a[:], args)
		for i, n := range []string{"message", "category", "stacklevel", "source"} {
			if v, ok := kw[n]; ok {
				a[i] = v
			}
		}
		if a[0].Kind == 0 {
			return Value{}, raise("TypeError", "warn() missing required argument 'message' (pos 1)")
		}
		stacklevel := 1
		if a[2].Kind != 0 {
			n, err := r.clinicInt(a[2])
			if err != nil {
				return Value{}, err
			}
			stacklevel = n
		}
		var skip []string
		if p, ok := kw["skip_file_prefixes"]; ok {
			if p.Kind != model.KTuple {
				if ok, _ := r.isinstance(p, typeValue(typeIDs["tuple"])); !ok {
					return Value{}, raise("TypeError", "warn() argument 'skip_file_prefixes' must be tuple, not %s", r.typeName(p))
				}
			}
			for _, e := range r.tupleItems(p) {
				s, ok := r.strValue(e)
				if !ok {
					return Value{}, raise("TypeError", "Found non-str '%s' in skip_file_prefixes.", r.typeName(e))
				}
				skip = append(skip, s)
			}
			if len(skip) > 0 && stacklevel < 2 {
				stacklevel = 2
			}
		}
		category, err := r.warnCategory(a[0], a[1])
		if err != nil {
			return Value{}, err
		}
		return None, r.doWarn(a[0], category, stacklevel, a[3], skip)
	})
	modKw("_warnings", "warn_explicit", []string{"message", "category", "filename", "lineno", "module", "registry", "module_globals", "source"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		names := []string{"message", "category", "filename", "lineno", "module", "registry", "module_globals", "source"}
		a := [8]Value{}
		copy(a[:], args)
		for i, n := range names {
			if v, ok := kw[n]; ok {
				a[i] = v
			}
		}
		for i := 0; i < 4; i++ {
			if a[i].Kind == 0 {
				return Value{}, raise("TypeError", "warn_explicit() missing required argument '%s' (pos %d)", names[i], i+1)
			}
		}
		if _, ok := r.strValue(a[2]); !ok {
			return Value{}, raise("TypeError", "warn_explicit() argument 'filename' must be str, not %s", r.typeName(a[2]))
		}
		lineno, err := r.clinicInt(a[3])
		if err != nil {
			return Value{}, err
		}
		if a[5].Kind == 0 {
			a[5] = None
		}
		var line Value
		if g := a[6]; g.Kind != 0 && g.Kind != model.KNone {
			if g.Kind != model.KDict {
				return Value{}, raise("TypeError", "module_globals must be a dict, not '%s'", r.typeName(g))
			}
			if line, err = r.warnSourceLine(g, lineno); err != nil {
				return Value{}, err
			}
		}
		if a[7].Kind == 0 {
			a[7] = None
		}
		return None, r.warnExplicitCore(a[1], a[0], a[2], lineno, a[4], a[5], line, a[7])
	})
	modFn("_warnings", "_filters_mutated", func(r *Runtime, args []Value) (Value, error) {
		r.warnVersion++
		return None, nil
	})
}

func init() { lazyInits = append(lazyInits, lazyInit113) }
