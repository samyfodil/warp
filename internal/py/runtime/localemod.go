package runtime

import (
	"slices"
	"strconv"
	"strings"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// _locale is docs/56 §7.72: Modules/_localemodule.c on a host whose locales are C (POSIX) and
// C.UTF-8, as a minimal glibc system has them; any other name is "unsupported locale setting".
// The categories are per runtime. At start-up LC_CTYPE is what CPython's start-up leaves: the
// environment's locale when the host has it, else C.UTF-8 by PEP 538's coercion (C when LC_ALL is
// set). glibc's names, composite LC_ALL query and C locale data answer setlocale, localeconv and
// nl_langinfo; CPython's locale.py runs over it.

// The categories in glibc's order; the last six exist only in a composite LC_ALL name.
var localeCats = []string{"LC_CTYPE", "LC_NUMERIC", "LC_TIME", "LC_COLLATE", "LC_MONETARY", "LC_MESSAGES",
	"LC_PAPER", "LC_NAME", "LC_ADDRESS", "LC_TELEPHONE", "LC_MEASUREMENT", "LC_IDENTIFICATION"}

// platformLocaleCats are each platform's category constants, LC_ALL included: macOS and Windows
// number them differently from glibc.
var platformLocaleCats = map[string]map[string]int{
	"linux":   {"LC_CTYPE": 0, "LC_NUMERIC": 1, "LC_TIME": 2, "LC_COLLATE": 3, "LC_MONETARY": 4, "LC_MESSAGES": 5, "LC_ALL": 6},
	"darwin":  {"LC_ALL": 0, "LC_COLLATE": 1, "LC_CTYPE": 2, "LC_MONETARY": 3, "LC_NUMERIC": 4, "LC_TIME": 5, "LC_MESSAGES": 6},
	"windows": {"LC_ALL": 0, "LC_COLLATE": 1, "LC_CTYPE": 2, "LC_MONETARY": 3, "LC_NUMERIC": 4, "LC_TIME": 5},
}

func (r *Runtime) localeCatIDs() map[string]int { return platformLocaleCats[r.platform()] }

// localeName is a locale name the host has, as glibc reports it once set: POSIX is C.
func localeName(n string) (string, bool) {
	switch n {
	case "C", "POSIX":
		return "C", true
	case "C.UTF-8", "C.utf8", "C.UTF8", "C.utf-8":
		return n, true
	}
	return "", false
}

func isUTF8Locale(n string) bool { return n != "C" }

// localeState is the runtime's categories, made at first use.
func (r *Runtime) localeState() []string {
	if r.locales == nil {
		r.locales = make([]string, len(localeCats))
		for i := range r.locales {
			r.locales[i] = "C"
		}
		env := map[string]string{}
		for _, kv := range r.hostOS().Env.Environ() {
			if k, v, ok := strings.Cut(kv, "="); ok {
				env[k] = v
			}
		}
		if all := env["LC_ALL"]; all != "" {
			if n, ok := localeName(all); ok {
				r.locales[0] = n
			}
		} else {
			want := env["LC_CTYPE"]
			if want == "" {
				want = env["LANG"]
			}
			r.locales[0] = "C.UTF-8"
			if n, ok := localeName(want); ok && n != "C" {
				r.locales[0] = n
			}
		}
	}
	return r.locales
}

// localeFromEnv is the locale "" selects for category cat: LC_ALL, then the category's variable,
// then LANG, then C.
func (r *Runtime) localeFromEnv(cat string) string {
	env := map[string]string{}
	for _, kv := range r.hostOS().Env.Environ() {
		if k, v, ok := strings.Cut(kv, "="); ok {
			env[k] = v
		}
	}
	for _, k := range []string{"LC_ALL", cat, "LANG"} {
		if v := env[k]; v != "" {
			return v
		}
	}
	return "C"
}

// localeQuery is setlocale(cat, NULL): LC_ALL's name is composite when the categories differ.
func (r *Runtime) localeQuery(cat int) string {
	st := r.localeState()
	if cat >= 0 {
		return st[cat]
	}
	same := true
	for _, n := range st {
		same = same && n == st[0]
	}
	if same {
		return st[0]
	}
	parts := make([]string, len(st))
	for i, n := range st {
		parts[i] = localeCats[i] + "=" + n
	}
	return strings.Join(parts, ";")
}

// localeCat is the index in localeCats of a category constant, -1 for LC_ALL; false for no
// category.
func (r *Runtime) localeCat(id int64) (int, bool) {
	for name, v := range r.localeCatIDs() {
		if int64(v) == id {
			if name == "LC_ALL" {
				return -1, true
			}
			return indexOf(localeCats, name), true
		}
	}
	return 0, false
}

func (r *Runtime) localeError(msg string) error {
	exc, err := r.call(r.hostClasses["_locale.Error"], []Value{r.mustStr(msg)})
	if err != nil {
		return err
	}
	return r.excError(exc)
}

func (r *Runtime) mustStr(s string) Value {
	v, err := r.newStr(s)
	if err != nil {
		panic(err)
	}
	r.hold(v)
	return v
}

// The C locale's nl_langinfo items, by glibc's constants.
var langinfoC = map[int64]string{
	65536: ".", 65537: "", 131072: "Sun", 131073: "Mon", 131074: "Tue", 131075: "Wed", 131076: "Thu", 131077: "Fri", 131078: "Sat",
	131079: "Sunday", 131080: "Monday", 131081: "Tuesday", 131082: "Wednesday", 131083: "Thursday", 131084: "Friday", 131085: "Saturday",
	131086: "Jan", 131087: "Feb", 131088: "Mar", 131089: "Apr", 131090: "May", 131091: "Jun", 131092: "Jul", 131093: "Aug",
	131094: "Sep", 131095: "Oct", 131096: "Nov", 131097: "Dec", 131098: "January", 131099: "February", 131100: "March",
	131101: "April", 131102: "May", 131103: "June", 131104: "July", 131105: "August", 131106: "September", 131107: "October",
	131108: "November", 131109: "December", 131110: "AM", 131111: "PM", 131112: "%a %b %e %H:%M:%S %Y", 131113: "%m/%d/%y",
	131114: "%H:%M:%S", 131115: "%I:%M:%S %p", 131116: "", 131118: "", 131119: "", 131120: "", 131121: "",
	131180: "%a %b %e %H:%M:%S %Z %Y", 262159: "-", 327680: "^[yY]", 327681: "^[nN]",
}

var langinfoNames = map[string]int64{"RADIXCHAR": 65536, "THOUSEP": 65537, "CODESET": 14, "AM_STR": 131110, "PM_STR": 131111,
	"D_T_FMT": 131112, "D_FMT": 131113, "T_FMT": 131114, "T_FMT_AMPM": 131115, "ERA": 131116, "ERA_D_FMT": 131118,
	"ALT_DIGITS": 131119, "ERA_D_T_FMT": 131120, "ERA_T_FMT": 131121, "_DATE_FMT": 131180, "CRNCYSTR": 262159,
	"YESEXPR": 327680, "NOEXPR": 327681}

func lazyInit35() {
	for i, d := range []string{"DAY_1", "DAY_2", "DAY_3", "DAY_4", "DAY_5", "DAY_6", "DAY_7"} {
		langinfoNames[d] = int64(131079 + i)
		langinfoNames["AB"+d] = int64(131072 + i)
	}
	for i := 1; i <= 12; i++ {
		n := "MON_" + strconv.Itoa(i)
		langinfoNames[n] = int64(131097 + i)
		langinfoNames["AB"+n] = int64(131085 + i)
	}
	modFn("_locale", "setlocale", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("setlocale", args, 1, 2); err != nil {
			return Value{}, err
		}
		c, err := r.clinicInt(args[0])
		if err != nil {
			return Value{}, err
		}
		cat, ok := r.localeCat(int64(c))
		query := len(args) == 1 || args[1].Kind == model.KNone
		if !ok {
			if query {
				return Value{}, r.localeError("locale query failed")
			}
			return Value{}, r.localeError("unsupported locale setting")
		}
		st := r.localeState()
		if query {
			return r.newStr(r.localeQuery(cat))
		}
		want, ok := r.strValue(args[1])
		if !ok {
			return Value{}, raise("TypeError", "setlocale() argument 2 must be str or None, not %s", r.typeName(args[1]))
		}
		set := func(i int, name string) error {
			if name == "" {
				name = r.localeFromEnv(localeCats[i])
			}
			n, ok := localeName(name)
			if !ok {
				return r.localeError("unsupported locale setting")
			}
			st[i] = n
			return nil
		}
		if cat >= 0 {
			if err := set(cat, want); err != nil {
				return Value{}, err
			}
		} else {
			// A composite name, as the LC_ALL query gives it, names every category (glibc's
			// setlocale); a plain one sets them all.
			names := make([]string, len(st))
			if strings.Contains(want, ";") {
				for _, kv := range strings.Split(want, ";") {
					k, v, _ := strings.Cut(kv, "=")
					i := slices.Index(localeCats, k)
					if i < 0 || v == "" {
						return Value{}, r.localeError("unsupported locale setting")
					}
					names[i] = v
				}
				if slices.Contains(names, "") {
					return Value{}, r.localeError("unsupported locale setting")
				}
			} else {
				for i := range names {
					names[i] = want
				}
			}
			fresh := append([]string(nil), st...)
			for i := range st {
				if err := set(i, names[i]); err != nil {
					copy(st, fresh)
					return Value{}, err
				}
			}
		}
		return r.newStr(r.localeQuery(cat))
	})
	modFn("_locale", "localeconv", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("localeconv", args, 0, 0); err != nil {
			return Value{}, err
		}
		d, err := r.newDict()
		if err != nil {
			return Value{}, err
		}
		r.hold(d)
		empty, err := r.newList(nil)
		if err != nil {
			return Value{}, err
		}
		r.hold(empty)
		empty2, err := r.newList(nil)
		if err != nil {
			return Value{}, err
		}
		r.hold(empty2)
		for _, kv := range []struct {
			k string
			v Value
		}{{"int_curr_symbol", r.mustStr("")}, {"currency_symbol", r.mustStr("")}, {"mon_decimal_point", r.mustStr("")},
			{"mon_thousands_sep", r.mustStr("")}, {"mon_grouping", empty}, {"positive_sign", r.mustStr("")}, {"negative_sign", r.mustStr("")},
			{"int_frac_digits", Int(127)}, {"frac_digits", Int(127)}, {"p_cs_precedes", Int(127)}, {"p_sep_by_space", Int(127)},
			{"n_cs_precedes", Int(127)}, {"n_sep_by_space", Int(127)}, {"p_sign_posn", Int(127)}, {"n_sign_posn", Int(127)},
			{"decimal_point", r.mustStr(".")}, {"thousands_sep", r.mustStr("")}, {"grouping", empty2}} {
			if err := r.dictSetStr(mem.Ref(d.Payload), kv.k, kv.v); err != nil {
				return Value{}, err
			}
		}
		return d, nil
	})
	modFn("_locale", "nl_langinfo", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("nl_langinfo", args, 1, 1); err != nil {
			return Value{}, err
		}
		k, err := r.clinicInt(args[0])
		if err != nil {
			return Value{}, err
		}
		key := int64(k)
		if key == 14 {
			if isUTF8Locale(r.localeState()[0]) {
				return r.newStr("UTF-8")
			}
			return r.newStr("ANSI_X3.4-1968")
		}
		s, ok := langinfoC[key]
		if !ok {
			return Value{}, raise("ValueError", "unsupported langinfo constant")
		}
		return r.newStr(s)
	})
	modFn("_locale", "getencoding", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("getencoding", args, 0, 0); err != nil {
			return Value{}, err
		}
		if isUTF8Locale(r.localeState()[0]) {
			return r.newStr("UTF-8")
		}
		return r.newStr("ANSI_X3.4-1968")
	})
	// strArg is a str argument; pos 0 is a function's only one, which its message does not number.
	strArg := func(r *Runtime, fn string, v Value, pos int) (string, error) {
		text, ok := r.strValue(v)
		if !ok {
			if pos == 0 {
				return "", raise("TypeError", "%s() argument must be str, not %s", fn, r.typeName(v))
			}
			return "", raise("TypeError", "%s() argument %d must be str, not %s", fn, pos, r.typeName(v))
		}
		return text, nil
	}
	// The C locale collates by code point (wcscmp), and strxfrm is the identity.
	modFn("_locale", "strcoll", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("strcoll", args, 2, 2); err != nil {
			return Value{}, err
		}
		a, err := strArg(r, "strcoll", args[0], 1)
		if err != nil {
			return Value{}, err
		}
		b, err := strArg(r, "strcoll", args[1], 2)
		if err != nil {
			return Value{}, err
		}
		return Int(int64(strings.Compare(a, b))), nil
	})
	modFn("_locale", "strxfrm", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("strxfrm", args, 1, 1); err != nil {
			return Value{}, err
		}
		if _, err := strArg(r, "strxfrm", args[0], 0); err != nil {
			return Value{}, err
		}
		return args[0], nil
	})
	// gettext's message catalogs: the host has none, so each message is its own translation.
	// gettext(msg), dgettext(domain or None, msg), dcgettext(domain or None, msg, category).
	msgFn := func(name string, n int) {
		modFn("_locale", name, func(r *Runtime, args []Value) (Value, error) {
			if err := arity(name, args, n, n); err != nil {
				return Value{}, err
			}
			msg := args[0]
			if n > 1 {
				if d := args[0]; r.unwrap(d).Kind != value.KindString && d.Kind != model.KNone {
					return Value{}, raise("TypeError", "%s() argument 1 must be str or None, not %s", name, r.typeName(d))
				}
				msg = args[1]
			}
			if r.unwrap(msg).Kind != value.KindString {
				if n == 1 {
					return Value{}, raise("TypeError", "%s() argument must be str, not %s", name, r.typeName(msg))
				}
				return Value{}, raise("TypeError", "%s() argument 2 must be str, not %s", name, r.typeName(msg))
			}
			if n == 3 {
				if _, err := r.clinicInt(args[2]); err != nil {
					return Value{}, err
				}
			}
			return msg, nil
		})
	}
	msgFn("gettext", 1)
	msgFn("dgettext", 2)
	msgFn("dcgettext", 3)
	for _, n := range []string{"nl_langinfo", "gettext", "dgettext", "dcgettext", "textdomain", "bindtextdomain", "bind_textdomain_codeset"} {
		notOn("_locale", n, "windows")
	}
	onlyOn("_locale", "_getdefaultlocale", "windows")
	// _getdefaultlocale is the user's default locale as its ISO 639 language and ISO 3166 country
	// ("en_US"), else its language identifier ("0x0409"), else None, with the ANSI code page.
	modFn("_locale", "_getdefaultlocale", func(r *Runtime, args []Value) (Value, error) {
		if len(args) != 0 {
			return Value{}, raise("TypeError", "_locale._getdefaultlocale() takes no arguments (%d given)", len(args))
		}
		const isoLanguage, isoCountry, defaultLanguage = 0x59, 0x5a, 0x9
		enc, err := r.newStr("cp" + strconv.FormatUint(uint64(r.codePages().ACP()), 10))
		if err != nil {
			return Value{}, err
		}
		loc := None
		if li, ok := hostCap[hostos.WinLocales](r); ok {
			name := ""
			if lang, err := li.UserLocaleInfo(isoLanguage); err == nil {
				if country, err := li.UserLocaleInfo(isoCountry); err == nil {
					name = lang + "_" + country
				}
			}
			if name == "" {
				if id, err := li.UserLocaleInfo(defaultLanguage); err == nil {
					name = "0x" + id
				}
			}
			if name != "" {
				if loc, err = r.newStr(name); err != nil {
					return Value{}, err
				}
			}
		}
		return r.newTuple([]Value{r.held(loc), r.held(enc)})
	})
	modFn("_locale", "textdomain", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("textdomain", args, 1, 1); err != nil {
			return Value{}, err
		}
		if args[0].Kind != model.KNone {
			text, ok := r.strValue(args[0])
			if !ok {
				return Value{}, raise("TypeError", "textdomain() argument must be str or None, not %s", r.typeName(args[0]))
			}
			r.textDomain = text
		}
		if r.textDomain == "" {
			return r.newStr("messages")
		}
		return r.newStr(r.textDomain)
	})
	modFn("_locale", "bindtextdomain", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("bindtextdomain", args, 2, 2); err != nil {
			return Value{}, err
		}
		if r.unwrap(args[0]).Kind != value.KindString {
			return Value{}, raise("TypeError", "bindtextdomain() argument 1 must be str, not %s", r.typeName(args[0]))
		}
		if args[1].Kind == model.KNone {
			return r.newStr("/usr/share/locale")
		}
		return args[1], nil
	})
	modFn("_locale", "bind_textdomain_codeset", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("bind_textdomain_codeset", args, 2, 2); err != nil {
			return Value{}, err
		}
		return args[1], nil
	})
	spec("_locale").consts = func(r *Runtime) ([]moduleConst, error) {
		bases, err := r.newTuple([]Value{typeValue(typeIDs["Exception"])})
		if err != nil {
			return nil, err
		}
		errCls, err := r.goClassBases("locale", "Error", bases, nil)
		if err != nil {
			return nil, err
		}
		r.hold(errCls)
		if r.hostClasses == nil {
			r.hostClasses = map[string]Value{}
		}
		r.forever(errCls)
		r.hostClasses["_locale.Error"] = errCls
		consts := []moduleConst{{"Error", errCls}, {"CHAR_MAX", Int(127)}}
		for name, v := range r.localeCatIDs() {
			consts = append(consts, moduleConst{name, Int(int64(v))})
		}
		if r.platform() != "windows" {
			for name, v := range langinfoNames {
				consts = append(consts, moduleConst{name, Int(v)})
			}
		}
		return consts, nil
	}
}

func init() { lazyInits = append(lazyInits, lazyInit35) }
