package hostos

import "strings"

// Localer is a host whose system names its user's locale outside the environment: Windows's user
// default locale name ("en-US").
type Localer interface {
	UserLocale() (string, error)
}

// LocaleID is the default locale ICU takes for a program on h, as its platform layer finds it
// (putil's uprv_getDefaultLocaleID). Where h's system names one (Localer), that name; else the
// first of LC_ALL, LC_MESSAGES and LANG set in h's environment, even to "", without its codeset
// (".UTF-8") and with an "@variant" modifier appended as a variant ("de_DE@euro" is "de_DE_euro",
// "@nynorsk" is "NY"); "C", "POSIX" or none of them is "en_US_POSIX". Both separators of the ID
// ('_' and '-') stay as they came.
func (h *Host) LocaleID() string {
	if l, ok := h.Proc.(Localer); ok {
		if name, err := l.UserLocale(); err == nil && name != "" {
			return name
		}
		return "en_US"
	}
	id, set := h.LookupEnv("LC_ALL")
	if !set {
		id, set = h.LookupEnv("LC_MESSAGES")
	}
	if !set {
		id, set = h.LookupEnv("LANG")
	}
	if !set || id == "C" || id == "POSIX" {
		return "en_US_POSIX"
	}
	out := id
	if i := strings.IndexAny(out, ".@"); i >= 0 {
		out = out[:i]
	}
	if out == "C" || out == "POSIX" {
		out = "en_US_POSIX"
	}
	if i := strings.LastIndexByte(id, '@'); i >= 0 {
		variant := id[i+1:]
		if variant == "nynorsk" {
			variant = "NY"
		}
		if strings.Contains(out, "_") {
			out += "_"
		} else {
			out += "__"
		}
		variant, _, _ = strings.Cut(variant, ".")
		out += variant
	}
	return out
}
